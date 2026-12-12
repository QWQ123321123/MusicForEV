package source

import (
	"context"

	"musicforev/internal/domain"
)

type qualityContextKey struct{}

// WithQuality asks the stream provider for a specific online quality tier.
func WithQuality(ctx context.Context, quality domain.StreamQuality) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if !quality.Valid() {
		return ctx
	}
	return context.WithValue(ctx, qualityContextKey{}, quality)
}

// QualityFromContext returns the requested quality tier, or an empty value when
// the provider should fall back to its own configured preference.
func QualityFromContext(ctx context.Context) domain.StreamQuality {
	if ctx == nil {
		return ""
	}
	q, _ := ctx.Value(qualityContextKey{}).(domain.StreamQuality)
	if !q.Valid() {
		return ""
	}
	return q
}
