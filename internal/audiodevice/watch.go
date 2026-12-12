// Package audiodevice reports when the system's active audio output device
// disappears, so playback can pause instead of silently switching to another
// speaker (for example when Bluetooth headphones disconnect).
package audiodevice

import (
	"context"
	"errors"
	"slices"
	"time"
)

// ErrUnsupported reports that output device discovery is unavailable on this platform.
var ErrUnsupported = errors.New("audiodevice: output device discovery is not supported on this platform")

// Snapshot is one observation of the render endpoints.
type Snapshot struct {
	// DefaultID is the endpoint ID of the current default output, empty when none exists.
	DefaultID string
	// ActiveIDs are the endpoint IDs of all active render devices.
	ActiveIDs []string
}

// Tracker detects a default output that vanished between two observations.
// A manual switch to another device that is still active does not count as a
// loss, so only unplugging or disconnecting the previous output pauses music.
type Tracker struct {
	prev *Snapshot
}

// Observe records next and returns the endpoint ID of the previous default
// output when it is no longer active.
func (t *Tracker) Observe(next Snapshot) (lost string) {
	prev := t.prev
	t.prev = &Snapshot{DefaultID: next.DefaultID, ActiveIDs: slices.Clone(next.ActiveIDs)}
	if prev == nil || prev.DefaultID == "" {
		return ""
	}
	if slices.Contains(next.ActiveIDs, prev.DefaultID) {
		return ""
	}
	return prev.DefaultID
}

// Probe reads the current set of active render endpoints.
type Probe func() (Snapshot, error)

// Options configures Watch.
type Options struct {
	// Interval between probes. Defaults to 2 seconds.
	Interval time.Duration
	// Probe defaults to the platform implementation.
	Probe Probe
	// OnDeviceLost is called from the watching goroutine when the previous
	// default output is gone. Callers that touch UI state must forward it to
	// the window thread.
	OnDeviceLost func(deviceID string)
	// OnError reports a probe failure, deduplicated until a probe succeeds.
	OnError func(error)
}

// Watch polls device state until ctx is canceled. Unsupported platforms report
// ErrUnsupported once and return immediately.
func Watch(ctx context.Context, opts Options) {
	interval := opts.Interval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	probe := opts.Probe
	if probe == nil {
		probe = probeDefault
	}
	var (
		tracker Tracker
		lastErr string
	)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		snapshot, err := probe()
		switch {
		case errors.Is(err, ErrUnsupported):
			if opts.OnError != nil {
				opts.OnError(err)
			}
			return
		case err != nil:
			if opts.OnError != nil && err.Error() != lastErr {
				opts.OnError(err)
			}
			lastErr = err.Error()
		default:
			lastErr = ""
			if lost := tracker.Observe(snapshot); lost != "" && opts.OnDeviceLost != nil {
				opts.OnDeviceLost(lost)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
