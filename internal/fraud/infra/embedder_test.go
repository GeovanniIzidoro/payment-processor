package infra

import (
	"context"
	"math"
	"testing"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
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

func TestCosine(t *testing.T) {
	tests := []struct {
		name    string
		a       []float64
		b       []float64
		want    float64
		wantErr bool
	}{
		{name: "identical vectors", a: []float64{1, 0}, b: []float64{1, 0}, want: 1},
		{name: "orthogonal vectors", a: []float64{1, 0}, b: []float64{0, 1}, want: 0},
		{name: "zero vector", a: []float64{0, 0}, b: []float64{1, 0}, want: 0},
		{name: "dimension mismatch", a: []float64{1, 0}, b: []float64{1}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Cosine(tt.a, tt.b)
			if tt.wantErr {
				if err == nil {
					t.Fatal("Cosine() error = nil, want dimension mismatch")
				}
				return
			}
			if err != nil {
				t.Fatalf("Cosine() error = %v", err)
			}
			if math.Abs(got-tt.want) > 1e-12 {
				t.Errorf("Cosine() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestHashingEmbedderDefineEmbedder(t *testing.T) {
	ctx := context.Background()
	g := genkit.Init(ctx)
	embedder := NewHashingEmbedder().DefineEmbedder(g)

	resp, err := embedder.Embed(ctx, &ai.EmbedRequest{
		Input: []*ai.Document{
			{
				Content:  []*ai.Part{ai.NewTextPart("payment fraud")},
				Metadata: map[string]any{"id": "doc-1"},
			},
			{Content: []*ai.Part{ai.NewTextPart("a bb")}},
		},
	})
	if err != nil {
		t.Fatalf("Embed() error = %v", err)
	}
	if len(resp.Embeddings) != 2 {
		t.Fatalf("embeddings len = %d, want 2", len(resp.Embeddings))
	}
	if len(resp.Embeddings[0].Embedding) != EmbeddingDim || resp.Embeddings[0].Metadata["id"] != "doc-1" {
		t.Fatalf("first embedding = len:%d meta:%#v", len(resp.Embeddings[0].Embedding), resp.Embeddings[0].Metadata)
	}
	if len(resp.Embeddings[1].Embedding) != EmbeddingDim {
		t.Fatalf("nil document embedding len = %d, want %d", len(resp.Embeddings[1].Embedding), EmbeddingDim)
	}
	for i, value := range resp.Embeddings[1].Embedding {
		if value != 0 {
			t.Fatalf("empty-text embedding[%d] = %v, want 0", i, value)
		}
	}
	if got := docText(nil); got != "" {
		t.Errorf("docText(nil) = %q, want empty string", got)
	}
}
