package store

import (
	"context"
	"testing"

	"musicforev/internal/domain"
)

func TestMarketSourcesAndPluginOriginsRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	s1 := domain.MarketSource{ID: "src-a", URL: "https://a.example.org/index.json", Name: "Source A", Enabled: true, SortOrder: 0}
	s2 := domain.MarketSource{ID: "src-b", URL: domain.BuiltinDemoMarketURL, Name: "Demo", Enabled: true, SortOrder: 1}
	if err := s.UpsertMarketSource(ctx, s1); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertMarketSource(ctx, s2); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateMarketSourceFetchStatus(ctx, "src-a", "Renamed A", "https://a.example.org", `"etag-1"`, "Mon", 1234, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.ReorderMarketSources(ctx, []string{"src-b", "src-a"}); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListMarketSources(ctx)
	if err != nil || len(list) != 2 || list[0].ID != "src-b" || !list[0].Builtin || list[1].Name != "Renamed A" || list[1].ETag != `"etag-1"` {
		t.Fatalf("unexpected sources list: %+v err=%v", list, err)
	}

	origin := domain.PluginOrigin{PluginID: "mock-catalog", SourceID: "src-b", SourceName: "Demo", Version: "1.0.0", SHA256: "abc", Signed: true, InstalledAt: 99}
	if err := s.SavePluginOrigin(ctx, origin); err != nil {
		t.Fatal(err)
	}
	origins, err := s.ListPluginOrigins(ctx)
	if err != nil || !origins["mock-catalog"].Signed || origins["mock-catalog"].Version != "1.0.0" {
		t.Fatalf("unexpected origins: %+v err=%v", origins, err)
	}
	if err := s.DeletePluginState(ctx, "mock-catalog"); err != nil {
		t.Fatal(err)
	}
	origins, err = s.ListPluginOrigins(ctx)
	if err != nil || len(origins) != 0 {
		t.Fatalf("expected plugin origin removed on DeletePluginState, got %+v err=%v", origins, err)
	}
	if err := s.DeleteMarketSource(ctx, "src-a"); err != nil {
		t.Fatal(err)
	}
	if list, err = s.ListMarketSources(ctx); err != nil || len(list) != 1 {
		t.Fatalf("expected 1 remaining source, got %+v err=%v", list, err)
	}
}
