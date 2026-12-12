package domain

// UpdateInfo describes a newer release offered by the signed update feed.
type UpdateInfo struct {
	Version string
	Notes   string
	Date    string
}

// Clone returns a deep copy so snapshots cannot alias mutable update state.
func (u UpdateInfo) Clone() UpdateInfo {
	return u
}

// UpdateState is the immutable projection of the in-app update flow.
type UpdateState struct {
	CurrentVersion string
	// Checked reports that a check ran to completion (up to date or failed).
	Checked bool
	// Checking reports that a manifest request is in flight.
	Checking bool
	// Available is the newer release, nil when up to date or not checked.
	Available *UpdateInfo
	// Downloading reports that the signed archive or delta is being fetched
	// and installed in place.
	Downloading bool
	Downloaded  int64
	Total       int64
	// Installed reports that the new version is staged and a relaunch applies it.
	Installed bool
	Error     string
}

// Clone returns a deep copy of the update state.
func (u UpdateState) Clone() UpdateState {
	out := u
	if u.Available != nil {
		v := *u.Available
		out.Available = &v
	}
	return out
}

// Progress returns the download fraction in [0, 1], or -1 when unknown.
func (u UpdateState) Progress() float64 {
	if u.Total <= 0 {
		return -1
	}
	p := float64(u.Downloaded) / float64(u.Total)
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}
