package infra

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	"github.com/firebase/genkit/go/plugins/postgresql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type docIndexerStub struct {
	docs []*ai.Document
	err  error
}

type patternCounterStub struct {
	count int
	err   error
	calls int
}

type countRowStub struct {
	count int
	err   error
}

func (r countRowStub) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	if len(dest) != 1 {
		return errors.New("unexpected scan target")
	}
	p, ok := dest[0].(*int)
	if !ok {
		return errors.New("scan target is not *int")
	}
	*p = r.count
	return nil
}

func TestPGPatternCounter(t *testing.T) {
	for _, tc := range []struct {
		name    string
		row     countRowStub
		want    int
		wantErr bool
	}{
		{name: "returns row count", row: countRowStub{count: 7}, want: 7},
		{name: "returns query error", row: countRowStub{err: errors.New("query failed")}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			counter := pgPatternCounter{queryRow: func(context.Context, string, ...any) pgx.Row { return tc.row }}
			got, err := counter.Count(context.Background())
			if tc.wantErr {
				if err == nil {
					t.Fatal("Count() error = nil")
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("Count() = %d, %v; want %d,nil", got, err, tc.want)
			}
		})
	}
}

func TestNewPgVectorStoreValidationAndConfiguration(t *testing.T) {
	t.Run("rejects uninitialized postgres plugin", func(t *testing.T) {
		_, err := NewPgVectorStore(t.Context(), genkit.Init(t.Context()), nil, nil)
		if err == nil || !strings.Contains(err.Error(), "postgres plugin is not initialized") {
			t.Fatalf("NewPgVectorStore() error = %v", err)
		}
	})
	t.Run("defines retriever with expected schema", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		g := genkit.Init(ctx)
		pool, poolErr := pgxpool.New(ctx, "postgres://postgres:postgres@127.0.0.1:1/payments?connect_timeout=1")
		if poolErr != nil {
			t.Fatalf("create lazy pgx pool: %v", poolErr)
		}
		defer pool.Close()
		pg := &postgresql.Postgres{Engine: &postgresql.PostgresEngine{Pool: pool}}
		var gotConfig *postgresql.Config
		store, err := newPgVectorStore(ctx, g, pg, nil, func(_ context.Context, gotG *genkit.Genkit, gotPG *postgresql.Postgres, cfg *postgresql.Config) (*postgresql.DocStore, ai.Retriever, error) {
			if gotG != g || gotPG != pg {
				t.Error("definer received unexpected Genkit or Postgres instance")
			}
			gotConfig = cfg
			ret := genkit.DefineRetrieverAction(g, "test/constructor", nil, func(context.Context, *ai.RetrieverRequest, any) (*ai.RetrieverResponse, error) {
				return &ai.RetrieverResponse{}, nil
			})
			return &postgresql.DocStore{}, ret, nil
		})
		if err != nil {
			t.Fatalf("newPgVectorStore() error = %v", err)
		}
		if gotConfig == nil || gotConfig.TableName != "fraud_patterns" || gotConfig.ContentColumn != "summary" || gotConfig.MetadataJSONColumn != "metadata" || len(gotConfig.MetadataColumns) != 1 || gotConfig.MetadataColumns[0] != "resolution" {
			t.Fatalf("retriever config = %#v", gotConfig)
		}
		if store == nil || store.g != g || store.docs == nil || store.retriever == nil || store.counter == nil {
			t.Fatalf("constructed store = %#v", store)
		}
		if _, err := store.counter.Count(ctx); err == nil {
			t.Fatal("Count() error = nil for unavailable PostgreSQL test endpoint")
		}
	})
	t.Run("wraps retriever definition failure", func(t *testing.T) {
		wantErr := errors.New("table validation failed")
		pg := &postgresql.Postgres{Engine: &postgresql.PostgresEngine{}}
		_, err := newPgVectorStore(t.Context(), genkit.Init(t.Context()), pg, nil, func(context.Context, *genkit.Genkit, *postgresql.Postgres, *postgresql.Config) (*postgresql.DocStore, ai.Retriever, error) {
			return nil, nil, wantErr
		})
		if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "define retriever") {
			t.Fatalf("newPgVectorStore() error = %v", err)
		}
	})
}

func (s *patternCounterStub) Count(context.Context) (int, error) { s.calls++; return s.count, s.err }

func (s *docIndexerStub) Index(_ context.Context, docs []*ai.Document) error {
	s.docs = append(s.docs, docs...)
	return s.err
}

func TestPgVectorStoreAddIndexesSummaryAndResolution(t *testing.T) {
	indexer := &docIndexerStub{}
	store := &PgVectorStore{docs: indexer}
	if err := store.Add(context.Background(), "card testing burst", "denied"); err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	if len(indexer.docs) != 1 {
		t.Fatalf("indexed %d documents, want 1", len(indexer.docs))
	}
	got := patternsFromDocuments(indexer.docs)
	if len(got) != 1 || got[0].Summary != "card testing burst" || got[0].Resolution != "denied" {
		t.Fatalf("indexed document decoded as %#v", got)
	}
}

func TestPgVectorStoreAddWrapsIndexError(t *testing.T) {
	wantErr := errors.New("index unavailable")
	err := (&PgVectorStore{docs: &docIndexerStub{err: wantErr}}).Add(context.Background(), "summary", "resolution")
	if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "index document") {
		t.Fatalf("Add() error = %v, want wrapped index error", err)
	}
}

func TestPatternsFromDocuments(t *testing.T) {
	docs := []*ai.Document{
		ai.DocumentFromText("first", map[string]any{"resolution": "denied"}),
		ai.DocumentFromText("second", map[string]any{"resolution": 42}),
	}
	got := patternsFromDocuments(docs)
	want := []Pattern{{Summary: "first", Resolution: "denied"}, {Summary: "second", Resolution: ""}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("patternsFromDocuments() = %#v, want %#v", got, want)
	}
	if got := patternsFromDocuments(nil); len(got) != 0 {
		t.Fatalf("empty documents produced %#v", got)
	}
}

func TestSeedPatternsIfEmpty(t *testing.T) {
	t.Run("keeps existing data", func(t *testing.T) {
		adds := 0
		err := seedPatternsIfEmpty(context.Background(), func(context.Context) (int, error) { return 2, nil }, func(context.Context, string, string) error { adds++; return nil })
		if err != nil || adds != 0 {
			t.Fatalf("seed existing data: err=%v adds=%d", err, adds)
		}
	})
	t.Run("seeds all defaults when empty", func(t *testing.T) {
		var summaries, resolutions []string
		err := seedPatternsIfEmpty(context.Background(), func(context.Context) (int, error) { return 0, nil }, func(_ context.Context, summary, resolution string) error {
			summaries = append(summaries, summary)
			resolutions = append(resolutions, resolution)
			return nil
		})
		if err != nil {
			t.Fatalf("seed empty store: %v", err)
		}
		if len(summaries) != 5 || len(resolutions) != 5 {
			t.Fatalf("seeded %d summaries and %d resolutions, want 5 each", len(summaries), len(resolutions))
		}
		if !strings.Contains(strings.Join(summaries, "\n"), "crypto merchant medium amount velocity spike foreign country") {
			t.Fatal("crypto fraud example missing from seeds")
		}
	})
	t.Run("wraps count error", func(t *testing.T) {
		wantErr := errors.New("query failed")
		err := seedPatternsIfEmpty(context.Background(), func(context.Context) (int, error) { return 0, wantErr }, func(context.Context, string, string) error { t.Fatal("added despite count error"); return nil })
		if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "count patterns") {
			t.Fatalf("seed error = %v, want wrapped count error", err)
		}
	})
	t.Run("stops on first index error", func(t *testing.T) {
		wantErr := errors.New("index failed")
		adds := 0
		err := seedPatternsIfEmpty(context.Background(), func(context.Context) (int, error) { return 0, nil }, func(context.Context, string, string) error { adds++; return wantErr })
		if !errors.Is(err, wantErr) || adds != 1 {
			t.Fatalf("seed error=%v adds=%d, want first add failure", err, adds)
		}
	})
}

func TestPgVectorStoreSeedIfEmptyUsesCountAndIndexer(t *testing.T) {
	t.Run("existing rows do not seed", func(t *testing.T) {
		counter := &patternCounterStub{count: 1}
		indexer := &docIndexerStub{}
		store := &PgVectorStore{counter: counter, docs: indexer}
		if err := store.SeedIfEmpty(context.Background()); err != nil {
			t.Fatalf("SeedIfEmpty() error = %v", err)
		}
		if counter.calls != 1 || len(indexer.docs) != 0 {
			t.Fatalf("counter calls=%d indexed=%d", counter.calls, len(indexer.docs))
		}
	})
	t.Run("empty table indexes defaults", func(t *testing.T) {
		counter := &patternCounterStub{}
		indexer := &docIndexerStub{}
		if err := (&PgVectorStore{counter: counter, docs: indexer}).SeedIfEmpty(context.Background()); err != nil {
			t.Fatalf("SeedIfEmpty() error = %v", err)
		}
		if len(indexer.docs) != 5 {
			t.Fatalf("indexed %d seed docs, want 5", len(indexer.docs))
		}
	})
	t.Run("count failures are wrapped", func(t *testing.T) {
		wantErr := errors.New("database unavailable")
		err := (&PgVectorStore{counter: &patternCounterStub{err: wantErr}}).SeedIfEmpty(context.Background())
		if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "count patterns") {
			t.Fatalf("SeedIfEmpty() error = %v", err)
		}
	})
}

func TestPgVectorStoreSearch(t *testing.T) {
	t.Run("maps retrieved documents", func(t *testing.T) {
		ctx := t.Context()
		g := genkit.Init(ctx)
		gotQuery := ""
		retriever := genkit.DefineRetrieverAction(g, "test/patterns", nil, func(_ context.Context, req *ai.RetrieverRequest, _ any) (*ai.RetrieverResponse, error) {
			gotQuery = req.Query.Content[0].Text
			return &ai.RetrieverResponse{Documents: []*ai.Document{ai.DocumentFromText("similar case", map[string]any{"resolution": "denied"})}}, nil
		})
		patterns, err := (&PgVectorStore{g: g, retriever: retriever}).Search(ctx, "crypto high amount", 2)
		if err != nil {
			t.Fatalf("Search() error = %v", err)
		}
		if gotQuery != "crypto high amount" || len(patterns) != 1 || patterns[0].Summary != "similar case" || patterns[0].Resolution != "denied" {
			t.Fatalf("query=%q patterns=%#v", gotQuery, patterns)
		}
	})
	t.Run("wraps retriever errors", func(t *testing.T) {
		ctx := t.Context()
		g := genkit.Init(ctx)
		wantErr := errors.New("vector database offline")
		retriever := genkit.DefineRetrieverAction(g, "test/failing-patterns", nil, func(context.Context, *ai.RetrieverRequest, any) (*ai.RetrieverResponse, error) { return nil, wantErr })
		_, err := (&PgVectorStore{g: g, retriever: retriever}).Search(ctx, "anything", 3)
		if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), "search patterns") {
			t.Fatalf("Search() error = %v", err)
		}
	})
}
