package app

import (
	"encoding/json"
	"testing"

	"musicforev/internal/domain"
)

func TestMiniPlayerModePersistence(t *testing.T) {
	s := domain.DefaultSettings()
	if s.MiniPlayerMode != domain.MiniPlayerOff {
		t.Fatal("unexpected default window")
	}
	s.MiniPlayerMode = "invalid"
	if fixed, warnings := s.Normalize(); fixed.MiniPlayerMode != domain.MiniPlayerOff || len(warnings) == 0 {
		t.Fatal("invalid mode accepted")
	}
	repo := &stubRepo{}
	ctrl := New(Options{Settings: domain.DefaultSettings(), Repo: repo})
	calls := 0
	ctrl.SetHooks(Hooks{OnOverlaySync: func() { calls++; _ = ctrl.OverlaySnapshot() }})
	for _, v := range []string{"auto", "auto", "bad", "pinned"} {
		ctrl.Dispatch(domain.Action{Kind: domain.ActionSetMiniPlayerMode, StringValue: v})
	}
	ctrl.Close()
	if calls != 2 || len(repo.saved) == 0 {
		t.Fatalf("sync calls=%d saved=%d", calls, len(repo.saved))
	}
	data, err := json.Marshal(repo.saved[len(repo.saved)-1])
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Mode string `json:"mini_player_mode"`
	}
	if err := json.Unmarshal(data, &saved); err != nil || saved.Mode != "pinned" {
		t.Fatalf("saved mode: %q %v", saved.Mode, err)
	}
}

func TestOverlaySnapshotIsolation(t *testing.T) {
	ctrl := New(Options{Settings: domain.DefaultSettings()})
	defer ctrl.Close()
	tr := domain.Track{Key: "local:a", Title: "A"}
	doc := &domain.LyricDocument{Lines: []domain.LyricLine{{Text: "first"}}}
	ctrl.SetPlayback(domain.PlaybackSnapshot{Current: &tr, Queue: []domain.Track{tr}, NextTrack: &tr})
	ctrl.SetLyrics(doc, false)
	before := ctrl.OverlaySnapshot()
	tr.Title = "B"
	doc.Lines[0].Text = "second"
	ctrl.SetPlayback(domain.PlaybackSnapshot{Current: &tr})
	ctrl.SetLyrics(doc, false)
	if before.Playback.Queue != nil || before.Playback.NextTrack != nil || before.Playback.Current.Title != "A" || before.CurrentLyrics.Lines[0].Text != "first" {
		t.Fatal("overlay retained an unnecessary queue or mutated an earlier frame")
	}
	if now := ctrl.OverlaySnapshot(); now.Playback.Current.Title != "B" || now.CurrentLyrics.Lines[0].Text != "second" {
		t.Fatal("new frame not published")
	}
}

func BenchmarkDesktopSnapshots(b *testing.B) {
	ctrl := New(Options{Settings: domain.DefaultSettings()})
	defer ctrl.Close()
	ctrl.SetLyrics(&domain.LyricDocument{Lines: make([]domain.LyricLine, 300)}, false)
	for _, tc := range []struct {
		name string
		read func() domain.Snapshot
	}{{"FullView", ctrl.ViewSnapshot}, {"Overlay", ctrl.OverlaySnapshot}} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = tc.read()
			}
		})
	}
}

func TestPlaybackViewSharesOnlyImmutableInput(t *testing.T) {
	ctrl := New(Options{Settings: domain.DefaultSettings()})
	defer ctrl.Close()
	pb := domain.PlaybackSnapshot{Queue: []domain.Track{{Key: "local:a"}}}
	ctrl.SetPlaybackView(pb)
	if &ctrl.ViewSnapshot().Playback.Queue[0] != &pb.Queue[0] {
		t.Fatal("engine queue was copied")
	}
	ctrl.Snapshot().Playback.Queue[0].Key = "changed"
	if pb.Queue[0].Key != "local:a" {
		t.Fatal("public snapshot shared queue")
	}
	ctrl.SetPlayback(pb)
	pb.Queue[0].Key = "edited"
	if ctrl.ViewSnapshot().Playback.Queue[0].Key != "local:a" {
		t.Fatal("mutable input was shared")
	}
}
