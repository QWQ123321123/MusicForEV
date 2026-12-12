package source

import (
	"context"
	"testing"

	"musicforev/internal/domain"
)

func TestQualityContextRoundTrip(t *testing.T) {
	ctx := WithQuality(context.Background(), domain.StreamQualityLossless)
	if got := QualityFromContext(ctx); got != domain.StreamQualityLossless {
		t.Fatalf("QualityFromContext = %q", got)
	}
	if got := QualityFromContext(WithQuality(context.Background(), "invalid")); got != "" {
		t.Fatalf("invalid quality should be dropped, got %q", got)
	}
	if got := QualityFromContext(nil); got != "" {
		t.Fatalf("nil context quality = %q", got)
	}
}
