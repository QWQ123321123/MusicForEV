package source

import (
	"context"
	"fmt"
	"io"
	"sync"

	"musicforev/internal/domain"
)

// StreamHandle binds an open seekable audio stream to its owner-managed Closer and optional buffering metric.
type StreamHandle struct {
	Reader        io.ReadSeeker
	Closer        io.Closer
	BufferedRatio func() float64
	FormatHint    string
	ContentSize   int64
}

// Close releases the underlying audio file or cache stream handle.
func (h *StreamHandle) Close() error {
	if h == nil || h.Closer == nil {
		return nil
	}
	return h.Closer.Close()
}

// StreamProvider resolves a domain.Track belonging to its ID into a playable seekable stream.
type StreamProvider interface {
	ID() string
	OpenStream(ctx context.Context, track domain.Track) (*StreamHandle, error)
}

// Registry maps source identifiers to their registered StreamProvider implementations.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]StreamProvider
}

// NewRegistry returns an empty provider registry.
func NewRegistry() *Registry {
	return &Registry{
		providers: map[string]StreamProvider{},
	}
}

// Register binds provider under its stable ID, replacing any prior registration with the same ID.
func (r *Registry) Register(provider StreamProvider) {
	if provider == nil || provider.ID() == "" {
		return
	}
	r.mu.Lock()
	r.providers[provider.ID()] = provider
	r.mu.Unlock()
}

// OpenStream locates the provider for track.SourceID and opens a playable stream.
func (r *Registry) OpenStream(ctx context.Context, track domain.Track) (*StreamHandle, error) {
	r.mu.RLock()
	provider := r.providers[track.SourceID]
	r.mu.RUnlock()
	if provider == nil {
		return nil, fmt.Errorf("未找到音源插件 %q", track.SourceID)
	}
	return provider.OpenStream(ctx, track)
}
