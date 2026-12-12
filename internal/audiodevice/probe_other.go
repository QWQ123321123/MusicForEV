//go:build !windows

package audiodevice

func probeDefault() (Snapshot, error) { return Snapshot{}, ErrUnsupported }
