package plugin

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"musicforev/internal/domain"
)

const maxHTTPRedirects = 5

var (
	// ErrDomainNotAllowed indicates a plugin attempted to reach a host absent from permissions.network.
	ErrDomainNotAllowed = errors.New("目标域名未在插件 permissions.network 白名单中")
	// ErrLocalNetworkDenied indicates a plugin attempted to reach loopback, link-local, or private network space without permission/grant.
	ErrLocalNetworkDenied = errors.New("已拦截本机/局域网访问（需插件声明 localNetwork 并由用户在界面显式授权）")
	// ErrInvalidURL indicates a malformed, non-HTTP(S), or credential-bearing request URL.
	ErrInvalidURL = errors.New("无效的 HTTP/HTTPS 请求地址")

	cgnatPrefix     = netip.MustParsePrefix("100.64.0.0/10")
	benchmarkPrefix = netip.MustParsePrefix("198.18.0.0/15")
	ietfProtoPrefix = netip.MustParsePrefix("192.0.0.0/24")

	bearerRedactRe = regexp.MustCompile(`(?i)\b(Bearer|Basic|Token)\s+[A-Za-z0-9._~+/=-]+`)
	headerRedactRe = regexp.MustCompile(`(?i)\b(Authorization|Cookie|Set-Cookie|X-Api-Key)\s*:\s*[^\r\n;]+`)
	urlQueryRe     = regexp.MustCompile(`https?://[^\s"'<>]+`)
)

// RedactURL strips userinfo and replaces non-empty query strings so tokens or signed URLs never leak to logs or notices.
func RedactURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "<invalid-url>"
	}
	u.User = nil
	if u.RawQuery != "" {
		u.RawQuery = "redacted"
	}
	u.Fragment = ""
	return u.String()
}

// RedactText scrubs embedded bearer tokens, sensitive headers, and URL query strings before logging.
func RedactText(s string) string {
	out := urlQueryRe.ReplaceAllStringFunc(s, func(match string) string {
		if !strings.ContainsRune(match, '?') && !strings.ContainsRune(match, '@') {
			return match
		}
		return RedactURL(match)
	})
	out = headerRedactRe.ReplaceAllString(out, `$1: [REDACTED]`)
	out = bearerRedactRe.ReplaceAllString(out, `$1 [REDACTED]`)
	return out
}

// NormalizeLocalGrant parses a user-entered local host (or origin such as "http://127.0.0.1:4533") into canonical lowercase form.
func NormalizeLocalGrant(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("授权地址不能为空")
	}
	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
			return "", fmt.Errorf("无效的本机/局域网地址 %q，请填写 host 或 host:port", raw)
		}
		if u.Scheme != "http" && u.Scheme != "https" {
			return "", fmt.Errorf("仅支持 http/https 主机授权，收到 %q", u.Scheme)
		}
		trimmed = u.Host
	}
	if strings.ContainsAny(trimmed, " \t\r\n/@?#\\*") {
		return "", fmt.Errorf("授权地址 %q 不能包含通配符、路径或凭据", raw)
	}
	if host, port, err := net.SplitHostPort(trimmed); err == nil {
		h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
		if h == "" || port == "" {
			return "", fmt.Errorf("无效的主机端口 %q", raw)
		}
		return net.JoinHostPort(h, port), nil
	}
	h := strings.TrimPrefix(strings.TrimSuffix(trimmed, "]"), "[")
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if h == "" {
		return "", fmt.Errorf("无效的主机名 %q", raw)
	}
	return h, nil
}

// NetGuard enforces per-plugin domain allowlists, DNS-rebinding-resistant SSRF blocking,
// explicit local-network host grants, and per-hop HTTP redirect re-validation.
type NetGuard struct {
	allowlist      []string
	allowAllPublic bool
	allowLocal     bool
	mu             sync.RWMutex
	localGrants    []string
	resolveIPsFn   func(ctx context.Context, host string) ([]netip.Addr, error)
}

// NewNetGuard builds a NetGuard bound to a validated manifest's network permissions and initial user local grants.
func NewNetGuard(allowlist []string, allowLocal bool, grants []string) *NetGuard {
	g := &NetGuard{
		allowlist:    slices.Clone(allowlist),
		allowLocal:   allowLocal,
		resolveIPsFn: defaultLookupIPs,
	}
	g.SetLocalGrants(grants)
	return g
}

// SetAllowAllPublic enables access to public internet hosts (used when an upstream plugin declares network: ["*"]),
// while still enforcing strict loopback/private/link-local SSRF blocking unless explicitly granted.
func (g *NetGuard) SetAllowAllPublic(on bool) {
	g.mu.Lock()
	g.allowAllPublic = on
	g.mu.Unlock()
}

func (g *NetGuard) allowAllPublicSnapshot() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.allowAllPublic
}

func defaultLookupIPs(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// SetLocalGrants atomically replaces the user-authorized本机/局域网 hosts for this plugin.
func (g *NetGuard) SetLocalGrants(grants []string) {
	clean := make([]string, 0, len(grants))
	seen := make(map[string]bool, len(grants))
	for _, raw := range grants {
		norm, err := NormalizeLocalGrant(raw)
		if err != nil || seen[norm] {
			continue
		}
		seen[norm] = true
		clean = append(clean, norm)
	}
	g.mu.Lock()
	g.localGrants = clean
	g.mu.Unlock()
}

func (g *NetGuard) grantsSnapshot() []string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return slices.Clone(g.localGrants)
}

// ValidateURL checks scheme, absence of userinfo, local-network grant rules, and domain allowlist membership.
func (g *NetGuard) ValidateURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, ErrInvalidURL
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: 仅允许 http/https", ErrInvalidURL)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: 禁止在 URL 中嵌入用户名或密码", ErrInvalidURL)
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return nil, ErrInvalidURL
	}
	port := effectivePort(scheme, u.Port())
	grants := g.grantsSnapshot()

	if isLocalHostLiteral(host) {
		if g.allowLocal && matchesLocalGrant(host, port, grants) {
			return u, nil
		}
		return nil, fmt.Errorf("%w (%s)", ErrLocalNetworkDenied, RedactURL(rawURL))
	}
	if g.allowAllPublicSnapshot() || matchesAllowlist(host, g.allowlist) {
		return u, nil
	}
	// Allow user-approved LAN hostnames (e.g., nas.local) only when the manifest explicitly opts into localNetwork.
	if g.allowLocal && matchesLocalGrant(host, port, grants) {
		return u, nil
	}
	return nil, fmt.Errorf("%w (%s)", ErrDomainNotAllowed, host)
}

// NewHTTPClient returns an http.Client with proxy bypass disabled, per-IP dial enforcement, and per-hop redirect validation.
func (g *NetGuard) NewHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout:   min(timeout, 10*time.Second),
		KeepAlive: 30 * time.Second,
	}
	if timeout <= 0 {
		dialer.Timeout = 10 * time.Second
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           g.safeDialContext(dialer),
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxHTTPRedirects {
				return fmt.Errorf("HTTP 重定向次数超过上限（%d 次）", maxHTTPRedirects)
			}
			if _, err := g.ValidateURL(req.URL.String()); err != nil {
				return err
			}
			if len(via) > 0 && !strings.EqualFold(via[len(via)-1].URL.Host, req.URL.Host) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
			}
			return nil
		},
	}
}

// NewStreamingHTTPClient returns a client tuned for large sequential media ranges: more
// keep-alive sockets per CDN host, larger read buffers, and no content compression (audio
// is already compressed and Range requests must map to raw bytes).
func (g *NetGuard) NewStreamingHTTPClient() *http.Client {
	client := g.NewHTTPClient(0)
	if tr, ok := client.Transport.(*http.Transport); ok {
		tr.MaxIdleConnsPerHost = 8
		tr.MaxConnsPerHost = 8
		tr.DisableCompression = true
		tr.ReadBufferSize = 64 * 1024
		tr.WriteBufferSize = 32 * 1024
	}
	return client
}

func (g *NetGuard) safeDialContext(dialer *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		rawHost, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, ErrInvalidURL
		}
		host := strings.ToLower(strings.TrimSuffix(rawHost, "."))
		grants := g.grantsSnapshot()
		localGranted := g.allowLocal && matchesLocalGrant(host, port, grants)
		allowlisted := g.allowAllPublicSnapshot() || matchesAllowlist(host, g.allowlist)

		var candidates []netip.Addr
		if parsed, parseErr := netip.ParseAddr(host); parseErr == nil {
			candidates = []netip.Addr{parsed.Unmap()}
		} else {
			if !allowlisted && !localGranted {
				return nil, fmt.Errorf("%w (%s)", ErrDomainNotAllowed, host)
			}
			ips, lookupErr := g.resolveIPsFn(ctx, host)
			if lookupErr != nil {
				return nil, fmt.Errorf("解析主机 %s 失败：%w", host, lookupErr)
			}
			for _, ip := range ips {
				candidates = append(candidates, ip.Unmap())
			}
		}
		if len(candidates) == 0 {
			return nil, fmt.Errorf("主机 %s 未返回可用 IP 地址", host)
		}

		// Reject if any resolved address falls inside blocked local/private ranges without explicit grant (DNS rebinding protection).
		for _, ip := range candidates {
			if isBlockedLocalIP(ip) {
				if !localGranted {
					return nil, fmt.Errorf("%w (%s)", ErrLocalNetworkDenied, host)
				}
			} else if !allowlisted && !localGranted {
				return nil, fmt.Errorf("%w (%s)", ErrDomainNotAllowed, host)
			}
		}

		var lastErr error
		for _, ip := range candidates {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		return nil, lastErr
	}
}

func isLocalHostLiteral(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return isBlockedLocalIP(ip)
	}
	return false
}

func isBlockedLocalIP(raw netip.Addr) bool {
	ip := raw.Unmap()
	if !ip.IsValid() {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	if cgnatPrefix.Contains(ip) || benchmarkPrefix.Contains(ip) || ietfProtoPrefix.Contains(ip) {
		return true
	}
	return false
}

func matchesAllowlist(host string, patterns []string) bool {
	for _, pat := range patterns {
		if strings.HasPrefix(pat, "*.") {
			suffix := strings.TrimPrefix(pat, "*.")
			if strings.HasSuffix(host, "."+suffix) && len(host) > len(suffix)+1 {
				return true
			}
			continue
		}
		if host == pat {
			return true
		}
	}
	return false
}

func matchesLocalGrant(host, port string, grants []string) bool {
	hostPort := net.JoinHostPort(host, port)
	for _, g := range grants {
		if strings.EqualFold(g, host) || strings.EqualFold(g, hostPort) {
			return true
		}
	}
	return false
}

// effectivePort returns the explicit URL port or standard HTTP/HTTPS default.
func effectivePort(scheme, port string) string {
	if port != "" {
		return port
	}
	if scheme == "https" {
		return "443"
	}
	return "80"
}

// ValidatePublicHTTPSURL enforces strict https-only URLs without embedded credentials or local/private literal hosts.
func ValidatePublicHTTPSURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, ErrInvalidURL
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, fmt.Errorf("%w: 仅允许 https 协议", ErrInvalidURL)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: 禁止在 URL 中嵌入用户名或密码", ErrInvalidURL)
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return nil, ErrInvalidURL
	}
	if isLocalHostLiteral(host) {
		return nil, fmt.Errorf("%w (%s)", ErrLocalNetworkDenied, RedactURL(rawURL))
	}
	return u, nil
}

// NewPublicHTTPSClient builds an http.Client for host-initiated marketplace fetches: HTTPS-only, proxy disabled,
// every resolved dial IP checked against SSRF ranges (DNS-rebinding resistant), and every redirect hop re-validated.
func NewPublicHTTPSClient(timeout time.Duration) *http.Client {
	return newPublicHTTPSClientWithLookup(timeout, defaultLookupIPs)
}

func newPublicHTTPSClientWithLookup(timeout time.Duration, lookup func(context.Context, string) ([]netip.Addr, error)) *http.Client {
	dialTimeout := 10 * time.Second
	if timeout > 0 && timeout < dialTimeout {
		dialTimeout = timeout
	}
	dialer := &net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 nil,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			rawHost, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, ErrInvalidURL
			}
			host := strings.ToLower(strings.TrimSuffix(rawHost, "."))
			var candidates []netip.Addr
			if parsed, parseErr := netip.ParseAddr(host); parseErr == nil {
				candidates = []netip.Addr{parsed.Unmap()}
			} else {
				ips, lerr := lookup(ctx, host)
				if lerr != nil {
					return nil, fmt.Errorf("解析主机 %s 失败：%w", host, lerr)
				}
				for _, ip := range ips {
					candidates = append(candidates, ip.Unmap())
				}
			}
			if len(candidates) == 0 {
				return nil, fmt.Errorf("主机 %s 未返回可用 IP 地址", host)
			}
			for _, ip := range candidates {
				if isBlockedLocalIP(ip) {
					return nil, fmt.Errorf("%w (%s)", ErrLocalNetworkDenied, host)
				}
			}
			var lastErr error
			for _, ip := range candidates {
				conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if derr == nil {
					return conn, nil
				}
				lastErr = derr
			}
			return nil, lastErr
		},
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxHTTPRedirects {
				return fmt.Errorf("HTTP 重定向次数超过上限（%d 次）", maxHTTPRedirects)
			}
			if _, err := ValidatePublicHTTPSURL(req.URL.String()); err != nil {
				return err
			}
			if len(via) > 0 && !strings.EqualFold(via[len(via)-1].URL.Host, req.URL.Host) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
			}
			return nil
		},
	}
}

// ValidateNetworkPattern exposes plugin.json v1 host pattern normalization/validation for marketplace indexes.
func ValidateNetworkPattern(raw string) (string, error) {
	return normalizeNetworkPattern(raw)
}

func patternCoveredBy(pat string, declared []string) bool {
	p := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(pat), "."))
	if p == "" {
		return true
	}
	for _, d := range declared {
		dn := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(d), "."))
		if p == dn {
			return true
		}
		if strings.HasPrefix(dn, "*.") {
			suffix := strings.TrimPrefix(dn, "*.")
			if strings.HasPrefix(p, "*.") {
				pSuffix := strings.TrimPrefix(p, "*.")
				if pSuffix == suffix || strings.HasSuffix(pSuffix, "."+suffix) {
					return true
				}
			} else if matchesAllowlist(p, []string{dn}) {
				return true
			}
		}
	}
	return false
}

// CheckPermissionsWithinDeclared ensures actual plugin.json permissions do not exceed what a marketplace index advertised.
func CheckPermissionsWithinDeclared(declared, actual domain.PluginPermissions) error {
	var excess []string
	for _, pat := range actual.Network {
		if !patternCoveredBy(pat, declared.Network) {
			excess = append(excess, "网络域名 "+pat)
		}
	}
	if actual.AllowAllPublic && !declared.AllowAllPublic {
		excess = append(excess, "allowAllPublic（任意公网域名访问）")
	}
	if actual.LocalNetwork && !declared.LocalNetwork {
		excess = append(excess, "localNetwork（本机/局域网访问）")
	}
	if actual.Secrets && !declared.Secrets {
		excess = append(excess, "secrets（系统密钥环凭据）")
	}
	for _, proc := range actual.Process {
		if !slices.Contains(declared.Process, proc) {
			excess = append(excess, "process:"+proc)
		}
	}
	if len(actual.RequestHeaders) > len(declared.RequestHeaders) {
		excess = append(excess, "requestHeaders（自定义请求头注入）")
	}
	if len(excess) > 0 {
		return fmt.Errorf("插件包真实权限超出市场索引声明，已拒绝安装：%s", strings.Join(excess, "、"))
	}
	return nil
}

// ComparePermissionEscalations returns human-readable descriptions of any new permissions added between oldPerm and nextPerm.
func ComparePermissionEscalations(oldPerm, nextPerm domain.PluginPermissions) []string {
	var out []string
	for _, pat := range nextPerm.Network {
		if !patternCoveredBy(pat, oldPerm.Network) {
			out = append(out, "新增网络白名单域名："+pat)
		}
	}
	if nextPerm.AllowAllPublic && !oldPerm.AllowAllPublic {
		out = append(out, "新增任意公网域名访问权限（network: *）")
	}
	if nextPerm.LocalNetwork && !oldPerm.LocalNetwork {
		out = append(out, "新增本机 / 局域网访问声明（localNetwork）")
	}
	if nextPerm.Secrets && !oldPerm.Secrets {
		out = append(out, "新增系统密钥环机密存储权限（secrets）")
	}
	for _, proc := range nextPerm.Process {
		if !slices.Contains(oldPerm.Process, proc) {
			out = append(out, "新增外部程序执行声明（process）："+proc)
		}
	}
	if len(nextPerm.RequestHeaders) > len(oldPerm.RequestHeaders) {
		out = append(out, "新增音频/封面自动附加请求头规则（requestHeaders）")
	}
	return out
}
