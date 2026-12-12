package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// probeBytes is how much of a route a speed probe reads before the route
	// is considered usable. A route slower than ~8 KiB/s fails the probe,
	// which is what makes the updater skip throttled proxies.
	probeBytes   = 64 << 10
	probeTimeout = 8 * time.Second
	// apiTimeout bounds the two GitHub API calls that locate the asset.
	apiTimeout = 6 * time.Second
	// parallelWorkers is the number of concurrent Range downloads. GitHub
	// throttles each connection on some networks; throughput scales with
	// the number of connections until the ISP cap.
	parallelWorkers = 16
	// maxBufferedChunks caps how many downloaded chunks wait in memory.
	maxBufferedChunks = 32
	minChunkBytes     = 128 << 10
	maxChunkBytes     = 512 << 10
	minParallelSize   = 1 << 20
	chunkAttempts     = 3
	// chunkTimeout bounds one range request so a stalled connection cannot
	// hang the install forever. Chunks are at most a few MiB.
	chunkTimeout = 4 * time.Minute
)

// openParallel probes the available routes for the asset and, when one
// supports ranged requests and is not throttled, returns a reader that
// downloads it with several concurrent Range requests.
func (s *Source) openParallel(ctx context.Context, raw string) (io.ReadCloser, bool) {
	route, size, ok := s.fastRangeRoute(ctx, raw)
	if !ok || size < minParallelSize {
		return nil, false
	}
	// Small chunks keep the first bytes flowing to the installer quickly
	// and let a retry cost little on a throttled route.
	chunk := (size + 127) / 128
	if chunk < minChunkBytes {
		chunk = minChunkBytes
	}
	if chunk > maxChunkBytes {
		chunk = maxChunkBytes
	}
	count := int((size + chunk - 1) / chunk)
	body := &parallelBody{
		client: s.rangeClient,
		url:    route,
		size:   size,
		chunk:  chunk,
		slots:  make([]chan []byte, count),
		budget: make(chan struct{}, maxBufferedChunks),
		errCh:  make(chan error, 1),
	}
	body.ctx, body.cancel = context.WithCancel(ctx)
	for i := range body.slots {
		body.slots[i] = make(chan []byte, 1)
	}
	go body.run()
	return body, true
}

// fastRangeRoute probes the direct asset URL, the mirrors and, when the
// GitHub API is reachable, the signed CDN URL the API redirects to. It
// returns the fastest route that served a 64 KiB range within probeTimeout.
func (s *Source) fastRangeRoute(ctx context.Context, raw string) (string, int64, bool) {
	type apiResult struct {
		url string
		err error
	}
	var apiCh chan apiResult
	if s.apiBase != "" {
		apiCh = make(chan apiResult, 1)
		go func() {
			u, err := s.apiAssetURL(ctx, raw)
			apiCh <- apiResult{url: u, err: err}
		}()
	}

	candidates := s.assetCandidates(raw)
	type probeResult struct{ probe rangeProbe }
	resCh := make(chan rangeProbe, len(candidates))
	for _, u := range candidates {
		u := u
		go func() { resCh <- s.probeRange(ctx, u) }()
	}

	probes := make([]rangeProbe, 0, len(candidates)+1)
	for range candidates {
		probes = append(probes, <-resCh)
	}
	if apiCh != nil {
		if out := <-apiCh; out.err == nil && out.url != "" {
			probes = append(probes, s.probeRange(ctx, out.url))
		}
	}

	var best rangeProbe
	found := false
	for _, p := range probes {
		if !p.ok {
			continue
		}
		if !found || p.took < best.took {
			best = p
			found = true
		}
	}
	if !found {
		return "", 0, false
	}
	return best.url, best.size, true
}

// assetCandidates lists the routes to try for an asset, honouring the
// mirror-first preference learned from the manifest request. The CDN URL
// resolved through the API is probed separately.
func (s *Source) assetCandidates(raw string) []string {
	out := make([]string, 0, len(s.mirrors)+1)
	add := func(u string) {
		for _, e := range out {
			if e == u {
				return
			}
		}
		out = append(out, u)
	}
	if !s.preferM.Load() {
		add(raw)
	}
	for _, m := range s.mirrors {
		add(mirrorURL(m, raw))
	}
	if s.preferM.Load() {
		add(raw)
	}
	return out
}

// apiAssetURL resolves the signed CDN URL of a release asset through the
// public GitHub API. github.com itself is often throttled or blocked on the
// same networks where api.github.com still works.
func (s *Source) apiAssetURL(ctx context.Context, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	prefix := "/" + s.repo + "/releases/download/"
	if !strings.HasPrefix(u.Path, prefix) {
		return "", errors.New("updater: not a release asset URL")
	}
	tag, name, ok := strings.Cut(strings.TrimPrefix(u.Path, prefix), "/")
	if !ok || tag == "" || name == "" {
		return "", errors.New("updater: release asset URL has no tag or name")
	}
	if unescaped, err := url.PathUnescape(name); err == nil {
		name = unescaped
	}

	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()

	var release struct {
		Assets []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"assets"`
	}
	releaseURL := s.apiBase + "/repos/" + s.repo + "/releases/tags/" + url.PathEscape(tag)
	if err := s.getJSON(ctx, releaseURL, &release); err != nil {
		return "", err
	}
	var id int64
	for _, asset := range release.Assets {
		if asset.Name == name {
			id = asset.ID
			break
		}
	}
	if id == 0 {
		return "", fmt.Errorf("updater: release asset %q not found", name)
	}

	assetURL := s.apiBase + "/repos/" + s.repo + "/releases/assets/" + strconv.FormatInt(id, 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", "MusicForEV-updater")
	noRedirect := &http.Client{
		Transport: s.client.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := noRedirect.Do(req)
	if err != nil {
		return "", redactError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound && resp.StatusCode != http.StatusTemporaryRedirect && resp.StatusCode != http.StatusSeeOther {
		return "", fmt.Errorf("updater: asset endpoint: %s", resp.Status)
	}
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		return "", err
	}
	if !assetRedirectOK(loc, s.apiBase) {
		return "", errors.New("updater: asset redirect is not a GitHub download")
	}
	return loc.String(), nil
}

// assetRedirectOK accepts the signed GitHub asset CDN and, for tests whose
// API base is loopback, a loopback server. Anything else is refused so a
// redirect cannot point the updater at an arbitrary host.
func assetRedirectOK(u *url.URL, apiBase string) bool {
	if u == nil {
		return false
	}
	if u.Scheme == "https" {
		host := strings.ToLower(u.Hostname())
		return host == "githubusercontent.com" || strings.HasSuffix(host, ".githubusercontent.com")
	}
	if u.Scheme != "http" || !isLoopback(u.Hostname()) {
		return false
	}
	base, err := url.Parse(apiBase)
	return err == nil && isLoopback(base.Hostname())
}

func (s *Source) getJSON(ctx context.Context, raw string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "MusicForEV-updater")
	resp, err := s.client.Do(req)
	if err != nil {
		return redactError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s", resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, maxManifestBytes)).Decode(out)
}

type rangeProbe struct {
	url  string
	size int64
	ok   bool
	took time.Duration
	err  error
}

// probeRange measures how fast a route serves the first 64 KiB of the
// asset. A route that ignores Range and sends the whole file is not
// parallelisable and fails the probe.
func (s *Source) probeRange(ctx context.Context, raw string) rangeProbe {
	probe := rangeProbe{url: raw}
	start := time.Now()
	reqCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, raw, nil)
	if err != nil {
		probe.err = err
		return probe
	}
	req.Header.Set("User-Agent", "MusicForEV-updater")
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", probeBytes-1))
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := s.rangeClient.Do(req)
	if err != nil {
		probe.err = redactError(err)
		return probe
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		probe.err = fmt.Errorf("%s", resp.Status)
		return probe
	}
	size, err := parseContentRange(resp.Header.Get("Content-Range"))
	if err != nil {
		probe.err = err
		return probe
	}
	want := int64(probeBytes)
	if size > 0 && size < want {
		want = size
	}
	if _, err := io.ReadFull(resp.Body, make([]byte, want)); err != nil {
		probe.err = err
		return probe
	}
	probe.size = size
	probe.ok = true
	probe.took = time.Since(start)
	return probe
}

// parseContentRange reads "bytes 0-65535/17629981" and returns the total.
func parseContentRange(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "bytes ") {
		return 0, fmt.Errorf("updater: no Content-Range in probe")
	}
	spec := strings.TrimPrefix(value, "bytes ")
	rng, total, ok := strings.Cut(spec, "/")
	if !ok || total == "*" {
		return 0, errors.New("updater: probe did not report the asset size")
	}
	first, _, ok := strings.Cut(rng, "-")
	if !ok || strings.TrimSpace(first) != "0" {
		return 0, errors.New("updater: probe did not start at byte 0")
	}
	size, err := strconv.ParseInt(strings.TrimSpace(total), 10, 64)
	if err != nil || size <= 0 {
		return 0, errors.New("updater: probe reported an invalid asset size")
	}
	return size, nil
}

// parallelBody streams the asset in order while workers fetch chunks
// concurrently. The bytes it returns are the same ones a sequential GET
// would return; MyGo still verifies the size and Ed25519 signature.
type parallelBody struct {
	ctx     context.Context
	cancel  context.CancelFunc
	client  *http.Client
	url     string
	size    int64
	chunk   int64
	slots   []chan []byte
	budget  chan struct{}
	errCh   chan error
	errOnce sync.Once
	next    int
	cur     []byte
}

func (b *parallelBody) run() {
	jobs := make(chan int)
	workers := parallelWorkers
	if workers > len(b.slots) {
		workers = len(b.slots)
	}
	for i := 0; i < workers; i++ {
		go func() {
			for idx := range jobs {
				select {
				case b.budget <- struct{}{}:
				case <-b.ctx.Done():
					return
				}
				data, err := b.fetchChunk(idx)
				if err != nil {
					b.fail(err)
					return
				}
				select {
				case b.slots[idx] <- data:
				case <-b.ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for idx := range b.slots {
			select {
			case jobs <- idx:
			case <-b.ctx.Done():
				return
			}
		}
	}()
}

func (b *parallelBody) fail(err error) {
	b.errOnce.Do(func() {
		select {
		case b.errCh <- err:
		default:
		}
		b.cancel()
	})
}

func (b *parallelBody) Read(p []byte) (int, error) {
	for len(b.cur) == 0 {
		if b.next >= len(b.slots) {
			return 0, io.EOF
		}
		select {
		case data := <-b.slots[b.next]:
			<-b.budget
			b.cur = data
			b.next++
		case <-b.ctx.Done():
			select {
			case err := <-b.errCh:
				return 0, err
			default:
				return 0, b.ctx.Err()
			}
		}
	}
	n := copy(p, b.cur)
	b.cur = b.cur[n:]
	return n, nil
}

func (b *parallelBody) Close() error {
	b.cancel()
	return nil
}

func (b *parallelBody) fetchChunk(idx int) ([]byte, error) {
	start := int64(idx) * b.chunk
	end := start + b.chunk - 1
	if end >= b.size {
		end = b.size - 1
	}
	var lastErr error
	for attempt := 0; attempt < chunkAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-time.After(time.Duration(attempt) * 400 * time.Millisecond):
			case <-b.ctx.Done():
				return nil, b.ctx.Err()
			}
		}
		data, err := b.fetchRange(start, end)
		if err == nil {
			return data, nil
		}
		if b.ctx.Err() != nil {
			return nil, b.ctx.Err()
		}
		lastErr = err
	}
	return nil, fmt.Errorf("updater: asset bytes %d-%d: %w", start, end, lastErr)
}

func (b *parallelBody) fetchRange(start, end int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(b.ctx, chunkTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MusicForEV-updater")
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, redactError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		return nil, fmt.Errorf("%s", resp.Status)
	}
	want := end - start + 1
	data, err := io.ReadAll(io.LimitReader(resp.Body, want+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != want {
		return nil, fmt.Errorf("range %d-%d returned %d bytes, want %d", start, end, len(data), want)
	}
	return data, nil
}
