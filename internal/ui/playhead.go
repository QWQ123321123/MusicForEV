package ui

import (
	"math"
	"time"

	"musicforev/internal/domain"
)

// smoothPlayhead provides monotonic 60fps local playhead interpolation anchored to backend
// PlaybackSnapshot position ticks so word-by-word lyrics and progress visuals advance smoothly
// without 100–200ms staircase jumps or backward phase snaps.
type smoothPlayhead struct {
	initialized   bool
	trackKey      domain.TrackKey
	reportedPosMS int64
	reportedAt    time.Time
	lastFrameAt   time.Time
	displayPosMS  float64
}

// Sample returns the smoothly interpolated playback position in milliseconds for frame timestamp now.
// When paused, idle, switching tracks, seeking, or in reduced-motion mode, it snaps immediately to pb.PositionMS.
func (p *smoothPlayhead) Sample(now time.Time, pb domain.PlaybackSnapshot, reduced bool) int64 {
	if pb.Current == nil {
		p.initialized = false
		p.trackKey = ""
		p.reportedPosMS = pb.PositionMS
		p.displayPosMS = float64(pb.PositionMS)
		p.reportedAt = now
		p.lastFrameAt = now
		return pb.PositionMS
	}

	trackKey := pb.Current.Key
	if !p.initialized || p.trackKey != trackKey {
		p.initialized = true
		p.trackKey = trackKey
		p.reportedPosMS = pb.PositionMS
		p.reportedAt = now
		p.lastFrameAt = now
		p.displayPosMS = float64(pb.PositionMS)
		return pb.PositionMS
	}

	if reduced || pb.Status != domain.PlaybackPlaying {
		p.reportedPosMS = pb.PositionMS
		p.reportedAt = now
		p.lastFrameAt = now
		p.displayPosMS = float64(pb.PositionMS)
		return pb.PositionMS
	}

	speed := pb.Speed
	if speed <= 0 {
		speed = 1.0
	}

	// Update engine anchor whenever a fresh position tick arrives.
	if pb.PositionMS != p.reportedPosMS {
		diff := float64(pb.PositionMS) - p.displayPosMS
		p.reportedPosMS = pb.PositionMS
		p.reportedAt = now
		// Snap immediately on explicit seek, A-B loop wrap, or large discontinuity.
		if diff < -180.0 || diff > 650.0 {
			p.displayPosMS = float64(pb.PositionMS)
			p.lastFrameAt = now
			return pb.PositionMS
		}
	}

	dt := 0.0
	if !p.lastFrameAt.IsZero() && now.After(p.lastFrameAt) {
		dt = now.Sub(p.lastFrameAt).Seconds()
		if dt > 0.1 {
			dt = 0.1
		}
	}
	p.lastFrameAt = now

	sinceAnchorMS := 0.0
	if !p.reportedAt.IsZero() && now.After(p.reportedAt) {
		sinceAnchorMS = now.Sub(p.reportedAt).Seconds() * 1000.0 * speed
	}
	// Cap extrapolation so lyrics pause gently instead of running away if a remote stream stalls.
	maxExtrapMS := max(320.0, 320.0*speed)
	if sinceAnchorMS > maxExtrapMS {
		sinceAnchorMS = maxExtrapMS
	}
	targetMS := float64(p.reportedPosMS) + sinceAnchorMS
	if pb.DurationMS > 0 && targetMS > float64(pb.DurationMS) {
		targetMS = float64(pb.DurationMS)
	}

	if dt > 0 {
		errMS := targetMS - p.displayPosMS
		var rate float64
		switch {
		case errMS >= 0:
			// Gently accelerate up to +35% to close small lag without visible jumps.
			rate = 1.0 + clampRange(errMS/260.0, 0, 0.35)
		case errMS > -140.0:
			// Never jump backwards on minor tick jitter; gently slow down until phase-locked.
			rate = clampRange(1.0+errMS/180.0, 0.25, 1.0)
		default:
			// Hold steady if noticeably ahead of the latest anchor.
			rate = 0
		}
		step := dt * 1000.0 * speed * rate
		if sinceAnchorMS >= maxExtrapMS-1.0 && p.displayPosMS+step > targetMS {
			p.displayPosMS = targetMS
		} else {
			p.displayPosMS += step
		}
	}

	if p.displayPosMS < 0 {
		p.displayPosMS = 0
	}
	if pb.DurationMS > 0 && p.displayPosMS > float64(pb.DurationMS) {
		p.displayPosMS = float64(pb.DurationMS)
	}
	return int64(math.Round(p.displayPosMS))
}
