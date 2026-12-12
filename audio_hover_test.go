package main

import (
	"testing"

	"musicforev/internal/domain"
	"musicforev/internal/source"
)

func TestHoverPrepareArmsAndCancelsTrackStream(t *testing.T) {
	h := &audioHost{registry: source.NewRegistry()}
	remote := domain.Track{Key: "plug:1", SourceID: "plug", ItemID: "1", Title: "Night Rain"}
	h.HandlePlaybackAction(domain.Action{Kind: domain.ActionPrepareTrack, Track: &remote})

	h.hoverMu.Lock()
	first := h.hoverPrep
	h.hoverMu.Unlock()
	if first == nil || first.key != remote.Key {
		t.Fatalf("hover prepare not armed: %+v", first)
	}

	// Resting on the same row must keep a single delayed task.
	h.HandlePlaybackAction(domain.Action{Kind: domain.ActionPrepareTrack, Track: &remote})
	h.hoverMu.Lock()
	same := h.hoverPrep
	h.hoverMu.Unlock()
	if same != first {
		t.Fatal("same-row hover must not re-arm the prepare")
	}

	h.HandlePlaybackAction(domain.Action{Kind: domain.ActionCancelTrackPrepare})
	h.hoverMu.Lock()
	cleared := h.hoverPrep
	h.hoverMu.Unlock()
	if cleared != nil {
		t.Fatal("cancel action must clear the pending prepare")
	}

	local := domain.Track{Key: "local:1", SourceID: source.LocalSourceID, ItemID: "1", Title: "Morning Sun"}
	h.HandlePlaybackAction(domain.Action{Kind: domain.ActionPrepareTrack, Track: &local})
	h.hoverMu.Lock()
	localPrep := h.hoverPrep
	h.hoverMu.Unlock()
	if localPrep != nil {
		t.Fatal("local tracks must not arm a stream prepare")
	}
}
