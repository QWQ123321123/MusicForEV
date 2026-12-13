package plugin

import (
	"net/http"
	"testing"
)

func TestCoverHTTPClientIsSharedPerInstance(t *testing.T) {
	inst := &Instance{guard: NewNetGuard(nil, false, nil)}
	first := inst.CoverHTTPClient()
	if first == nil {
		t.Fatal("CoverHTTPClient returned nil")
	}
	if second := inst.CoverHTTPClient(); second != first {
		t.Fatal("artwork requests must reuse one HTTP client per plugin")
	}
	tr, ok := first.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("cover transport = %T, want *http.Transport", first.Transport)
	}
	// A search page fetches many covers from one CDN host at once; without
	// extra idle slots most connections are closed and re-handshaked.
	if tr.MaxIdleConnsPerHost < 8 {
		t.Fatalf("MaxIdleConnsPerHost = %d, want >= 8", tr.MaxIdleConnsPerHost)
	}
}
