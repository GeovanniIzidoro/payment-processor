package infra

import (
	"math"
	"testing"
)

func TestHashingEmbedderIsDeterministicAndNormalized(t *testing.T) {
	embedder := NewHashingEmbedder()
	first := embedder.Embed("PAYMENT gateway")
	second := embedder.Embed("payment gateway")

	if len(first) != EmbeddingDim {
		t.Fatalf("embedding length = %d, want %d", len(first), EmbeddingDim)
	}

	var magnitude float64
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("embedding differs at index %d: %v != %v", i, first[i], second[i])
		}
		magnitude += first[i] * first[i]
	}
	if math.Abs(math.Sqrt(magnitude)-1) > 1e-12 {
		t.Fatalf("embedding magnitude = %v, want 1", math.Sqrt(magnitude))
	}
}

func TestHashingEmbedderReturnsZeroVectorForTextWithoutTrigrams(t *testing.T) {
	embedding := NewHashingEmbedder().Embed("a bb")

	for i, value := range embedding {
		if value != 0 {
			t.Fatalf("embedding[%d] = %v, want 0", i, value)
		}
	}
}
