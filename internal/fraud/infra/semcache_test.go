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

func TestSemanticCacheStoreEvictsOldestAndSkipsDimensionMismatch(t *testing.T) {
	now := time.Unix(200, 0)
	cache := &SemanticCache{
		maxSize: 2,
		ttl:     time.Minute,
		now:     func() time.Time { return now },
	}

	cache.Store([]float64{1}, domain.VerdictDeny)
	cache.Store([]float64{1, 0}, domain.VerdictApprove)
	cache.Store([]float64{0, 1}, domain.VerdictManualReview)

	if cache.Len() != 2 {
		t.Fatalf("Len() = %d, want 2", cache.Len())
	}

	// Store a mismatched vector to ensure Lookup skips Cosine errors safely.
	cache.Store([]float64{1}, domain.VerdictDeny)
	verdict, _, ok := cache.Lookup([]float64{0, 1}, 0.9)
	if !ok || verdict != domain.VerdictManualReview {
		t.Fatalf("Lookup() = (%q, %v), want (%q, true)", verdict, ok, domain.VerdictManualReview)
	}
}
