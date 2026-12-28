// Package usecase implements the fraud scoring pipeline as an
// explicit finite state machine. Every attempt walks the same states;
// enrich, fast rules, ml scoring, semantic tiebreak, finalize. The ml
// stage has a deterministic fallback so the pipeline never blocks the
// authorization path when the model is unavailable.
package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/huncoding/payment-processor-course/internal/fraud/domain"
	"github.com/huncoding/payment-processor-course/pkg/batch"
	"github.com/huncoding/payment-processor-course/pkg/fsm"
	"github.com/huncoding/payment-processor-course/pkg/memcache"
)

// FSM states of the scoring pipeline.
const (
	StateEnrich    = "enrich"
	StateFastRules = "fast_rules"
	StateMLScore   = "ml_score"
	StateTiebreak  = "tiebreak"
	StateFinalize  = "finalize"
	StateDone      = "done"
)

// GeoResolver enriches the attempt with a country code
type GeoResolver interface {
	CountryCode(ctx context.Context, ip string) (string, error)
}

// Embedder converts text to a vector for the semantic cache
type Embedder interface {
	Embed(text string) []float64
}

// SemanticCache resolves ambiguous scores by similarity to recently
// decided attempts.
type SemanticCache interface {
	Lookup(vector []float64) (domain.Verdict, float64, bool)
	Store(vector []float64, verdict domain.Verdict)
}

// Decision is the pipeline output
type Decision struct {
	Verdict   domain.Verdict
	RiskScore float64
	Reasons   []string
	Degraded  bool
}

// scoringData is the mutable payload driven through the FSM
type scoringData struct {
	attempt domain.Attempt
	verdict domain.Verdict
	final   bool
	vector  []float64
}

// Pipeline scores payment attempts
type Pipeline struct {
	machine  *fsm.Machine[scoringData]
	model    *domain.TreeModel
	geo      GeoResolver
	embedder Embedder
	semCache SemanticCache
	velocity *memcache.Cache[int]
	batcher  *batch.Batcher[[]float64, float64]
	logger   *slog.Logger
}

// NewPipeline creates a scoring pipeline. batchSize and batchWait tune the
// dynamic batcher in front of the model.
func NewPipeline(
	model *domain.TreeModel,
	geo GeoResolver,
	embedder Embedder,
	semCache SemanticCache,
	logger *slog.Logger,
	batchSize int,
	batchWait time.Duration,
) *Pipeline {
	if logger == nil {
		logger = slog.Default()
	}

	p := &Pipeline{
		model:    model,
		geo:      geo,
		embedder: embedder,
		semCache: semCache,
		velocity: memcache.New[int](time.Minute, 30*time.Second),
		logger:   logger,
	}

	p.batcher = batch.New[[]float64, float64](
		batchSize,
		batchWait,
		func(_ context.Context, vectors [][]float64) ([]float64, error) {
			scores := make([]float64, len(vectors))
			for i, vector := range vectors {
				score, err := model.Score(vector)
				if err != nil {
					p.logger.Warn("model scoring failed", "error", err)
					return nil, err
				}
				scores[i] = score
			}
			return scores, nil
		},
	)

	p.machine = fsm.New[scoringData](StateEnrich).
		Handle(StateEnrich, p.enrich).
		Handle(StateFastRules, p.fastRules).
		Handle(StateMLScore, p.mlScore).
		FallbackTo(StateMLScore, StateFinalize).
		Handle(StateTiebreak, p.tiebreak).
		Handle(StateFinalize, p.finalize).
		Terminal(StateDone)

	return p
}

// Close releases the batcher worker
func (p *Pipeline) Close() {
	if p.batcher != nil {
		p.batcher.Close()
	}
	if p.velocity != nil {
		if err := p.velocity.Close(); err != nil {
			p.logger.Warn("failed to close velocity cache", "error", err)
		}
	}
}

// Score runs one attempt thought the machine and returns the decision
// together with the transition trace for observability
func (p *Pipeline) Score(
	ctx context.Context,
	attempt domain.Attempt,
) (Decision, []fsm.Transition, error) {
	data := scoringData{attempt: attempt}

	trace, err := p.machine.Run(ctx, &data)
	if err != nil {
		return Decision{}, trace, fmt.Errorf("fraud pipeline: %w", err)
	}

	return Decision{
		Verdict:   data.verdict,
		RiskScore: data.attempt.RiskScore,
		Reasons:   data.attempt.Reasons,
		Degraded:  data.final || data.attempt.Degraded,
	}, trace, nil
}

func (p *Pipeline) enrich(
	ctx context.Context,
	d *scoringData,
) (fsm.State, error) {
	d.attempt.VelocityLastMin = p.velocity.Increment(
		"card:"+d.attempt.CardFingerprint,
		func(current int, exists bool) int {
			if !exists {
				return 1
			}
			return current + 1
		})

	if p.geo != nil {
		country, err := p.geo.CountryCode(ctx, d.attempt.ClientIP)
		if err != nil {
			p.logger.Warn("geo enrichment failed",
				slog.String("payment_id", d.attempt.PaymentID),
				slog.String("error", err.Error()))
		} else {
			d.attempt.CountryCode = country
		}
	}

	return StateFastRules, nil
}

func (p *Pipeline) fastRules(
	_ context.Context,
	d *scoringData,
) (fsm.State, error) {
	result := domain.ApplyFastRules(d.attempt)
	if result.Final {
		d.verdict = result.Verdict
		switch result.Verdict {
		case domain.VerdictDeny:
			d.attempt.RiskScore = 1
		case domain.VerdictManualReview:
			// The hard amount limit deterministically routes to review without
			// running the model. Report the review-band boundary instead of the
			// zero value, which falsely looked like a no-risk score in the UI.
			d.attempt.RiskScore = domain.DenyAbove
		}
		if result.Reason != "" {
			d.attempt.Reasons = append(d.attempt.Reasons, result.Reason)
		}
		d.final = true
		return StateDone, nil
	}

	d.attempt.Reasons = append(d.attempt.Reasons, result.Reason)
	return StateMLScore, nil
}

func (p *Pipeline) mlScore(
	ctx context.Context,
	d *scoringData,
) (fsm.State, error) {
	features := domain.FeatureVector(d.attempt)
	score, err := p.batcher.Submit(ctx, features)
	if err != nil {
		d.attempt.Degraded = true
		d.attempt.Reasons = append(d.attempt.Reasons, "ml_stage_skipped")
		d.verdict = domain.VerdictManualReview
		return StateFinalize, fmt.Errorf("ml score: %w", err)
	}

	d.attempt.RiskScore = score
	d.verdict = domain.VerdictFromScore(score)
	if d.verdict == domain.VerdictManualReview {
		return StateTiebreak, nil
	}

	d.attempt.Reasons = append(d.attempt.Reasons, "ml_score_confident")
	return StateDone, nil
}

func (p *Pipeline) tiebreak(
	_ context.Context,
	d *scoringData,
) (fsm.State, error) {
	if p.embedder == nil || p.semCache == nil {
		d.verdict = domain.VerdictManualReview
		d.attempt.Reasons = append(d.attempt.Reasons, "ambiguous_score_manual_review")
		return StateFinalize, nil
	}

	// the summary buckets the amount so near identical situations
	// embed to the same vector. Velocity stays out on purpose, it
	// changes between retries of the same situation.
	summary := fmt.Sprintf("%s %s bucket: %d country: %s",
		d.attempt.MerchantCategory,
		d.attempt.CardFingerprint,
		d.attempt.AmountCents/50000,
		d.attempt.CountryCode)
	d.vector = p.embedder.Embed(summary)

	verdict, similarity, hit := p.semCache.Lookup(d.vector)
	if hit {
		d.verdict = verdict
		d.attempt.Reasons = append(d.attempt.Reasons, fmt.Sprintf("semantic_cache_hit:%.2f", similarity))
		return StateFinalize, nil
	}

	d.attempt.Reasons = append(d.attempt.Reasons, "ambiguous_score_manual_review")
	return StateFinalize, nil
}

func (p *Pipeline) finalize(
	_ context.Context,
	d *scoringData,
) (fsm.State, error) {
	if d.verdict == "" {
		d.verdict = domain.VerdictManualReview
	}
	if d.vector != nil && p.semCache != nil {
		p.semCache.Store(d.vector, d.verdict)
	}

	return StateDone, nil
}
