package infra

import (
	"testing"
	"time"

	"github.com/huncoding/payment-processor-course/internal/fraude/domain"
)

func TestSemanticCacheLookupReturnsBestMatch(t *testing.T) {
	now := time.Unix(100, 0)
	cache := &SemanticCache{
		entries: []semEntry{
			{vector: []float64{0.8, 0.6}, verdict: domain.VerdictDeny, expiresAt: now.Add(time.Minute)},
			{vector: []float64{1, 0}, verdict: domain.VerdictApprove, expiresAt: now.Add(time.Minute)},
		},
		now: func() time.Time { return now },
	}

	verdict, similarity, ok := cache.Lookup([]float64{1, 0}, 0.7)
	if !ok || verdict != domain.VerdictApprove || similarity != 1 {
		t.Fatalf("Lookup() = (%q, %v, %v), want (%q, 1, true)",
			verdict, similarity, ok, domain.VerdictApprove)
	}
}

func TestSemanticCacheLookupMissReturnsBestAndRemovesExpired(t *testing.T) {
	now := time.Unix(100, 0)
	cache := &SemanticCache{
		entries: []semEntry{
			{vector: []float64{1, 0}, verdict: domain.VerdictDeny, expiresAt: now.Add(-time.Nanosecond)},
			{vector: []float64{0.6, 0.8}, verdict: domain.VerdictApprove, expiresAt: now},
		},
		now: func() time.Time { return now },
	}

	verdict, similarity, ok := cache.Lookup([]float64{1, 0}, 0.7)
	if ok || verdict != "" || similarity < 0.599999 || similarity > 0.600001 {
		t.Fatalf("Lookup() = (%q, %v, %v), want (empty, 0.6, false)",
			verdict, similarity, ok)
	}
	if len(cache.entries) != 1 || cache.entries[0].verdict != domain.VerdictApprove {
		t.Fatalf("entries after lookup = %v, want only the unexpired entry", cache.entries)
	}
}
