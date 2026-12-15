// Package infra implements the fraud ports: model loading, embeddings, semantic cache and IP geolocation.
package infra

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
)

// EmbeddingDim matches the vector(256) column in the fraud_patterns migration.
const EmbeddingDim = 256

// HashingEmbedder creates deterministic feature-hashing embeddings from token
// n-grams. It is not a neural model; it keeps the pipeline offline behind the
// same interface, so switching to an ONNX or API embedder only changes a constructor.
type HashingEmbedder struct{}

func NewHashingEmbedder() *HashingEmbedder {
	return &HashingEmbedder{}
}

func (e *HashingEmbedder) Embed(text string) []float64 {
	vector := make([]float64, EmbeddingDim)
	for _, token := range strings.Fields(strings.ToLower(text)) {
		for _, gram := range ngrams(token, 3) {
			hash := sha256.Sum256([]byte(gram))
			index := binary.BigEndian.Uint32(hash[:4]) % uint32(EmbeddingDim)
			sign := 1.0
			if hash[4]%2 != 0 {
				sign = -1.0
			}
			vector[index] += sign
		}
	}

	normalize(vector)
	return vector
}

func (e *HashingEmbedder) DefineEmbedder(g *genkit.Genkit) ai.Embedder {
	return genkit.DefineEmbedderAction(g, "hashing", &ai.EmbedderOptions{Dimensions: EmbeddingDim},
		func(_ context.Context, req *ai.EmbedRequest, _ any) (*ai.EmbedResponse, error) {
			if req == nil {
				return nil, fmt.Errorf("hashing embedder: nil request")
			}

			response := &ai.EmbedResponse{
				Embeddings: make([]*ai.Embedding, 0, len(req.Input)),
			}
			for _, doc := range req.Input {
				embedding := &ai.Embedding{
					Embedding: toFloat32(e.Embed(docText(doc))),
				}
				if doc != nil {
					embedding.Metadata = doc.Metadata
				}
				response.Embeddings = append(response.Embeddings, embedding)
			}

			return response, nil
		})
}

func docText(doc *ai.Document) string {
	if doc == nil {
		return ""
	}

	var text strings.Builder
	for _, part := range doc.Content {
		if part != nil {
			text.WriteString(part.Text)
		}
	}
	return text.String()
}

func toFloat32(vector []float64) []float32 {
	converted := make([]float32, len(vector))
	for i, value := range vector {
		converted[i] = float32(value)
	}
	return converted
}

func ngrams(token string, n int) []string {
	runes := []rune(token)
	if n <= 0 || len(runes) < n {
		return nil
	}

	result := make([]string, 0, len(runes)-n+1)
	for i := 0; i <= len(runes)-n; i++ {
		result = append(result, string(runes[i:i+n]))
	}
	return result
}

func normalize(vector []float64) {
	var sumSquares float64
	for _, value := range vector {
		sumSquares += value * value
	}
	if sumSquares == 0 {
		return
	}

	magnitude := math.Sqrt(sumSquares)
	for i := range vector {
		vector[i] /= magnitude
	}
}

func Cosine(a, b []float64) (float64, error) {
	if len(a) != len(b) {
		return 0, fmt.Errorf("Cosine: dimension mismatch %d vs %d", len(a), len(b))
	}

	var dot, na, nb float64
	for i, x := range a {
		dot += x * b[i]
		na += x * x
		nb += b[i] * b[i]
	}

	if na == 0 || nb == 0 {
		return 0, nil
	}

	return dot / (math.Sqrt(na) * math.Sqrt(nb)), nil
}
