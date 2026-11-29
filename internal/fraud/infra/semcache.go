package infra

import (
	"sync"
	"time"

	"github.com/huncoding/payment-processor-course/internal/fraude/domain"
)

// SemanticCache remembers recently scored attempts by their embeddings. A
// similar ambiguous attempt can reuse its cached verdict without another model call.
type SemanticCache struct {
	mu        sync.RWMutex
	entries   []semEntry
	maxSize   int
	ttl       time.Duration
	threshold float64
	now       func() time.Time
}

type semEntry struct {
	vector    []float64
	verdict   domain.Verdict
	expiresAt time.Time
}

func (c *SemanticCache) Lookup(vector []float64, threshold float64) (domain.Verdict, float64, bool) {
	c.mu.RLock()
	now := c.now()
	expired := false
	var bestVerdict domain.Verdict
	var bestSimilarity float64
	found := false

	for _, entry := range c.entries {
		if now.After(entry.expiresAt) {
			expired = true
			continue
		}

		similarity, err := Cosine(vector, entry.vector)
		if err != nil {
			continue
		}
		if !found || similarity > bestSimilarity {
			bestVerdict = entry.verdict
			bestSimilarity = similarity
			found = true
		}
	}
	c.mu.RUnlock()

	if expired {
		c.mu.Lock()
		entries := c.entries[:0]
		for _, entry := range c.entries {
			if !now.After(entry.expiresAt) {
				entries = append(entries, entry)
			}
		}
		c.entries = entries
		c.mu.Unlock()
	}

	if found && bestSimilarity >= threshold {
		return bestVerdict, bestSimilarity, true
	}
	return "", bestSimilarity, false
}

func (c *SemanticCache) Store(vector []float64, verdict domain.Verdict) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry := semEntry{vector: vector, verdict: verdict, expiresAt: c.now().Add(c.ttl)}
	if len(c.entries) >= c.maxSize {
		c.entries = c.entries[1:]
	}
	c.entries = append(c.entries, entry)
}

func (c *SemanticCache) Len() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.entries)
}
