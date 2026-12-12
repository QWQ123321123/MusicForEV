// Package updater serves MyGo's signed update manifests and archives through
// GitHub Releases, falling back to public GitHub mirrors when the direct
// connection is unavailable (for example on mainland China networks).
//
// Signatures are still verified by mygo.Updater: mirrors only transport the
// same bytes, they cannot forge an installable update.
package updater

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// Repo is the GitHub repository that publishes MusicForEV releases.
	Repo = "QWQ123321123/MusicForEV"
	// maxManifestBytes is the limit MyGo's UpdateSource contract sets.
	maxManifestBytes = 1 << 20
)

// DefaultMirrors are GitHub release proxies tried in order after a direct
// connection fails. They only forward public release assets.
var DefaultMirrors = []string{
	"https://ghfast.top",
	"https://gh-proxy.com",
	"https://ghproxy.net",
}

// ErrManifestTooLarge reports a manifest beyond the 1 MiB contract.
var ErrManifestTooLarge = errors.New("updater: update manifest is too large")

// Options configures Source. Zero values select the production defaults.
type Options struct {
	Repo            string
	Target          string
	Mirrors         []string
	GitHubBase      string
	APIBase         string
	Client          *http.Client
	ManifestTimeout time.Duration
}

// Source implements mygo.UpdateSource over GitHub Releases plus mirrors.
type Source struct {
	repo    string
	target  string
	mirrors []string
	base    string
	apiBase string
	client  *http.Client
	// rangeClient is an HTTP/1.1 client for ranged asset downloads. Go's
	// default HTTP/2 multiplexes every range request onto one connection,
	// and GitHub throttles that connection to a few tens of KiB/s.
	rangeClient *http.Client
	timeout     time.Duration
	// preferM is set after a direct attempt failed, so later assets try
	// mirrors first instead of waiting on the same broken route.
	preferM atomic.Bool
}

// NewSource builds a source for the given options.
func NewSource(opts Options) *Source {
	repo := strings.TrimSpace(opts.Repo)
	if repo == "" {
		repo = Repo
	}
	target := strings.TrimSpace(opts.Target)
	if target == "" {
		target = runtime.GOOS + "-" + runtime.GOARCH
	}
	base := strings.TrimRight(strings.TrimSpace(opts.GitHubBase), "/")
	if base == "" {
		base = "https://github.com"
	}
	client := opts.Client
	if client == nil {
		client = defaultClient()
	}
	timeout := opts.ManifestTimeout
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	mirrors := opts.Mirrors
	if mirrors == nil {
		mirrors = DefaultMirrors
	}
	clean := make([]string, 0, len(mirrors))
	for _, m := range mirrors {
		if m = strings.TrimRight(strings.TrimSpace(m), "/"); m != "" {
			clean = append(clean, m)
		}
	}
	apiBase := strings.TrimRight(strings.TrimSpace(opts.APIBase), "/")
	if apiBase == "" && base == "https://github.com" {
		apiBase = "https://api.github.com"
	}
	return &Source{
		repo:        repo,
		target:      target,
		mirrors:     clean,
		base:        base,
		apiBase:     apiBase,
		client:      client,
		rangeClient: h1Client(client),
		timeout:     timeout,
	}
}

// h1Client returns a client that gives every concurrent request its own
// connection. HTTP/2 multiplexes range requests onto a single throttled
// connection, which made parallel downloads slower than expected.
func h1Client(base *http.Client) *http.Client {
	tr := base.Transport
	if tr == nil {
		tr = http.DefaultTransport
	}
	plain, ok := tr.(*http.Transport)
	if !ok {
		return base
	}
	clone := plain.Clone()
	clone.ForceAttemptHTTP2 = false
	clone.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	clone.HTTP2 = nil
	// Clone may inherit an "h2,http/1.1" ALPN list from a transport that
	// already negotiated HTTP/2; offering h2 without the protocol handler
	// makes the CDN close the connection.
	if clone.TLSClientConfig != nil {
		clone.TLSClientConfig.NextProtos = []string{"http/1.1"}
	} else {
		clone.TLSClientConfig = &tls.Config{NextProtos: []string{"http/1.1"}}
	}
	clone.MaxIdleConnsPerHost = parallelWorkers
	// The shared client bounds header latency for the tiny manifest; a
	// range request on a throttled CDN can legitimately take longer.
	clone.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{
		Transport:     clone,
		CheckRedirect: base.CheckRedirect,
		Jar:           base.Jar,
		Timeout:       base.Timeout,
	}
}

// Manifest returns the signed manifest of the running platform from the
// latest stable GitHub release. Prereleases are not offered: MusicForEV
// publishes stable releases only.
func (s *Source) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	raw := s.base + "/" + s.repo + "/releases/latest/download/" + url.PathEscape("update-"+s.target+".json")
	body, err := s.fetch(ctx, raw, s.timeout, true)
	if err != nil {
		return nil, fmt.Errorf("updater: fetch %s manifest: %w", s.target, err)
	}
	return &limitBody{rc: body, remaining: maxManifestBytes}, nil
}

// Open returns an update file named by the manifest. The URL must belong to
// this repository's GitHub releases; mirrors only rewrite its host prefix.
// Multi-megabyte assets are fetched with several concurrent Range requests
// when the fastest route supports them, because GitHub throttles a single
// connection hard on some networks; anything else streams sequentially.
func (s *Source) Open(ctx context.Context, raw string) (io.ReadCloser, error) {
	prefix := s.base + "/" + s.repo + "/"
	if !strings.HasPrefix(raw, prefix) {
		return nil, fmt.Errorf("updater: refusing an update file outside %s: %s", s.repo, raw)
	}
	if body, ok := s.openParallel(ctx, raw); ok {
		return body, nil
	}
	return s.fetch(ctx, raw, 0, false)
}

// fetch tries the direct URL and then each mirror, returning the first 200
// response. timeout > 0 bounds the time to headers for short requests; asset
// downloads rely on the caller's context and the transport header timeout.
func (s *Source) fetch(ctx context.Context, raw string, timeout time.Duration, rememberFailure bool) (io.ReadCloser, error) {
	attempts := make([]string, 0, len(s.mirrors)+1)
	if s.preferM.Load() {
		for _, m := range s.mirrors {
			attempts = append(attempts, mirrorURL(m, raw))
		}
		attempts = append(attempts, raw)
	} else {
		attempts = append(attempts, raw)
		for _, m := range s.mirrors {
			attempts = append(attempts, mirrorURL(m, raw))
		}
	}

	var errs []error
	directFailed := false
	for _, attempt := range attempts {
		body, err := s.get(ctx, attempt, timeout)
		if err == nil {
			if rememberFailure && directFailed {
				s.preferM.Store(true)
			}
			return body, nil
		}
		if attempt == raw {
			directFailed = true
		}
		errs = append(errs, fmt.Errorf("%s: %w", redactURL(attempt), err))
	}
	if directFailed && rememberFailure && len(s.mirrors) > 0 {
		s.preferM.Store(true)
	}
	return nil, errors.Join(errs...)
}

func (s *Source) get(ctx context.Context, raw string, timeout time.Duration) (io.ReadCloser, error) {
	reqCtx, cancel := context.WithCancel(ctx)
	if timeout > 0 {
		var cancelTimeout context.CancelFunc
		reqCtx, cancelTimeout = context.WithTimeout(ctx, timeout)
		prev := cancel
		cancel = func() {
			cancelTimeout()
			prev()
		}
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, raw, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("User-Agent", "MusicForEV-updater")
	resp, err := s.client.Do(req)
	if err != nil {
		cancel()
		return nil, redactError(err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("%s", resp.Status)
	}
	return &body{rc: resp.Body, cancel: cancel}, nil
}

type body struct {
	rc     io.ReadCloser
	cancel context.CancelFunc
}

func (b *body) Read(p []byte) (int, error) { return b.rc.Read(p) }

func (b *body) Close() error {
	err := b.rc.Close()
	b.cancel()
	return err
}

// limitBody enforces the manifest size limit without hiding the underlying
// body's Close.
type limitBody struct {
	rc        io.ReadCloser
	remaining int64
}

func (b *limitBody) Read(p []byte) (int, error) {
	if b.remaining <= 0 {
		return 0, ErrManifestTooLarge
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.rc.Read(p)
	b.remaining -= int64(n)
	return n, err
}

func (b *limitBody) Close() error { return b.rc.Close() }

func mirrorURL(mirror, raw string) string {
	return strings.TrimRight(mirror, "/") + "/" + raw
}

// redactURL keeps error messages readable without echoing query strings.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

// redactError removes signed query parameters (asset tokens) from HTTP
// errors before they reach logs or the update card.
func redactError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return &url.Error{Op: urlErr.Op, URL: redactURL(urlErr.URL), Err: urlErr.Err}
	}
	return err
}

func defaultClient() *http.Client {
	tr, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return &http.Client{CheckRedirect: httpsOnly}
	}
	clone := tr.Clone()
	clone.ResponseHeaderTimeout = 12 * time.Second
	clone.TLSHandshakeTimeout = 8 * time.Second
	clone.DialContext = (&net.Dialer{Timeout: 6 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	return &http.Client{Transport: clone, CheckRedirect: httpsOnly}
}

func httpsOnly(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("updater: stopped after 10 redirects")
	}
	if req.URL.Scheme != "https" && !(req.URL.Scheme == "http" && isLoopback(req.URL.Hostname())) {
		return errors.New("updater: refusing a redirect that is not HTTPS")
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
