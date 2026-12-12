package audiodevice

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTrackerDistinguishesManualSwitchFromLoss(t *testing.T) {
	var tracker Tracker
	if lost := tracker.Observe(Snapshot{DefaultID: "bt", ActiveIDs: []string{"bt", "speakers"}}); lost != "" {
		t.Fatalf("first observation reported a loss: %q", lost)
	}
	if lost := tracker.Observe(Snapshot{DefaultID: "speakers", ActiveIDs: []string{"bt", "speakers"}}); lost != "" {
		t.Fatalf("manual switch to an active device reported a loss: %q", lost)
	}
	// The user already moved playback to speakers; disconnecting the old
	// headphones afterwards must not pause.
	if lost := tracker.Observe(Snapshot{DefaultID: "speakers", ActiveIDs: []string{"speakers"}}); lost != "" {
		t.Fatalf("removing a device that is no longer the default reported a loss: %q", lost)
	}
	if lost := tracker.Observe(Snapshot{ActiveIDs: nil}); lost != "speakers" {
		t.Fatalf("device loss reported %q, want speakers", lost)
	}
}

func TestTrackerReportsHeadphoneDisconnect(t *testing.T) {
	var tracker Tracker
	tracker.Observe(Snapshot{DefaultID: "bt", ActiveIDs: []string{"bt", "speakers"}})
	if lost := tracker.Observe(Snapshot{DefaultID: "speakers", ActiveIDs: []string{"speakers"}}); lost != "bt" {
		t.Fatalf("Bluetooth loss reported %q, want bt", lost)
	}
}

func TestTrackerIgnoresTrailingAbsence(t *testing.T) {
	var tracker Tracker
	tracker.Observe(Snapshot{DefaultID: "bt", ActiveIDs: []string{"bt"}})
	if lost := tracker.Observe(Snapshot{ActiveIDs: nil}); lost != "bt" {
		t.Fatalf("loss reported %q, want bt", lost)
	}
	if lost := tracker.Observe(Snapshot{ActiveIDs: nil}); lost != "" {
		t.Fatalf("absence without a default repeated the loss: %q", lost)
	}
}

func TestWatchStopsOnUnsupportedPlatform(t *testing.T) {
	called := 0
	Watch(context.Background(), Options{
		Probe: func() (Snapshot, error) { return Snapshot{}, ErrUnsupported },
		OnError: func(err error) {
			called++
			if !errors.Is(err, ErrUnsupported) {
				t.Fatalf("unexpected error: %v", err)
			}
		},
	})
	if called != 1 {
		t.Fatalf("unsupported callback ran %d times, want 1", called)
	}
}

func TestWatchReportsLostDeviceOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	observations := []Snapshot{
		{DefaultID: "bt", ActiveIDs: []string{"bt", "speakers"}},
		{DefaultID: "speakers", ActiveIDs: []string{"speakers"}},
	}
	var (
		idx  int
		lost []string
	)
	Watch(ctx, Options{
		Interval: time.Millisecond,
		Probe: func() (Snapshot, error) {
			if idx >= len(observations) {
				return Snapshot{DefaultID: "speakers", ActiveIDs: []string{"speakers"}}, nil
			}
			s := observations[idx]
			idx++
			return s, nil
		},
		OnDeviceLost: func(id string) {
			lost = append(lost, id)
			cancel()
		},
	})
	if len(lost) != 1 || lost[0] != "bt" {
		t.Fatalf("lost callbacks = %v, want [bt]", lost)
	}
}
