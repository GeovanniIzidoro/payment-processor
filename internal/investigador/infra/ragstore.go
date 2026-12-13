package infra

import (
	"context"
	"fmt"
	"strings"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	"github.com/firebase/genkit/go/plugins/postgresql"

	"github.com/jackc/pgx/v5"
)

type PgVectorStore struct {
	g         *genkit.Genkit
	counter   patternCounter
	docs      docIndexer
	retriever ai.Retriever
}

type patternCounter interface {
	Count(context.Context) (int, error)
}

type pgPatternCounter struct {
	queryRow func(context.Context, string, ...any) pgx.Row
}

func (c pgPatternCounter) Count(ctx context.Context) (int, error) {
	var count int
	if err := c.queryRow(ctx, `SELECT count(*) FROM fraud_patterns`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

type docIndexer interface {
	Index(context.Context, []*ai.Document) error
}

// NewPgVectorStore defines the retriever against the existing
// fraud_patterns table. pg must already be initialized (its Init runs
// as part of genkit.Init) against the same pool the rest of the
// service uses.
func NewPgVectorStore(ctx context.Context, g *genkit.Genkit, pg *postgresql.Postgres, embedder ai.Embedder) (*PgVectorStore, error) {
	return newPgVectorStore(ctx, g, pg, embedder, postgresql.DefineRetriever)
}

type retrieverDefiner func(context.Context, *genkit.Genkit, *postgresql.Postgres, *postgresql.Config) (*postgresql.DocStore, ai.Retriever, error)

func newPgVectorStore(ctx context.Context, g *genkit.Genkit, pg *postgresql.Postgres, embedder ai.Embedder, define retrieverDefiner) (*PgVectorStore, error) {
	if pg == nil || pg.Engine == nil {
		return nil, fmt.Errorf("define retriever: postgres plugin is not initialized")
	}
	cfg := &postgresql.Config{
		TableName:          "fraud_patterns",
		ContentColumn:      "summary",
		MetadataColumns:    []string{"resolution"},
		MetadataJSONColumn: "metadata",
		Embedder:           embedder,
	}
	docs, retriever, err := define(ctx, g, pg, cfg)
	if err != nil {
		return nil, fmt.Errorf("define retriever: %w", err)
	}
	return &PgVectorStore{
		g: g,
		counter: pgPatternCounter{queryRow: func(ctx context.Context, query string, args ...any) pgx.Row {
			return pg.Engine.Pool.QueryRow(ctx, query, args...)
		}},
		docs:      docs,
		retriever: retriever,
	}, nil
}

func (s *PgVectorStore) Add(ctx context.Context, summary, resolution string) error {
	doc := ai.DocumentFromText(summary, map[string]any{"resolution": resolution})
	if err := s.docs.Index(ctx, []*ai.Document{doc}); err != nil {
		return fmt.Errorf("index document: %w", err)
	}
	return nil
}

func (s *PgVectorStore) Search(ctx context.Context, query string, limit int) ([]Pattern, error) {
	resp, err := genkit.Retrieve(ctx, s.g,
		ai.WithRetriever(s.retriever),
		ai.WithTextDocs(query),
		ai.WithConfig(&postgresql.RetrieverOptions{K: limit}))
	if err != nil {
		return nil, fmt.Errorf("search patterns: %w", err)
	}

	return patternsFromDocuments(resp.Documents), nil
}

func patternsFromDocuments(documents []*ai.Document) []Pattern {
	out := make([]Pattern, len(documents))
	for i, doc := range documents {
		resolution, _ := doc.Metadata["resolution"].(string)
		var summary strings.Builder
		for _, part := range doc.Content {
			summary.WriteString(part.Text)
		}
		out[i] = Pattern{Summary: summary.String(), Resolution: resolution}
	}
	return out
}

func (s *PgVectorStore) SeedIfEmpty(ctx context.Context) error {
	return seedPatternsIfEmpty(ctx, s.counter.Count, s.Add)
}

func seedPatternsIfEmpty(ctx context.Context, countRows func(context.Context) (int, error), add func(context.Context, string, string) error) error {
	count, err := countRows(ctx)
	if err != nil {
		return fmt.Errorf("count patterns: %w", err)
	}
	if count > 0 {
		return nil
	}

	seeds := []struct{ summary, resolution string }{
		{
			"gambling merchant high amount night foreign country new card",
			"denied after confirming card holder never traveled, card reissued",
		},
		{
			"electronics merchant medium amount foreign ip first purchase",
			"approved after phone confirmation with the account holder",
		},
		{
			"gift cards merchant repeated small amounts same card burst",
			"denied, classic card testing pattern before a large purchase",
		},
		{
			"money transfer high amount new beneficiary daytime local ip",
			"escalated to human analyst, documentation requested",
		},
		{
			"crypto merchant medium amount velocity spike foreign country",
			"denied, account taken over via phishing, credentials rotated",
		},
	}
	for _, seed := range seeds {
		if err := add(ctx, seed.summary, seed.resolution); err != nil {
			return err
		}
	}
	return nil
}
