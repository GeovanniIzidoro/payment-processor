// Command investigator consumes manual review payment events and
// investigates them with the tool registry. With --mcp it serves the
// same tools over stdio so any MCP client can drive the investigation.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	fraudinfra "github.com/huncoding/payment-processor-course/internal/fraud/infra"
	"github.com/huncoding/payment-processor-course/internal/investigador/infra"
	"github.com/huncoding/payment-processor-course/internal/investigador/usecase"

	"github.com/huncoding/payment-processor-course/internal/platform/config"
	platformkafka "github.com/huncoding/payment-processor-course/internal/platform/kafka"
	"github.com/huncoding/payment-processor-course/internal/platform/logging"
	"github.com/huncoding/payment-processor-course/internal/platform/metrics"
	"github.com/huncoding/payment-processor-course/internal/platform/postgres"
	"github.com/huncoding/payment-processor-course/internal/platform/telemetry"
	ledgerv1 "github.com/huncoding/payment-processor-course/proto/gen/go/ledger/v1"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/firebase/genkit/go/core/api"
	"github.com/firebase/genkit/go/genkit"

	"github.com/firebase/genkit/go/plugins/anthropic"
	"github.com/firebase/genkit/go/plugins/googlegenai"
	"github.com/firebase/genkit/go/plugins/postgresql"
)

func main() {
	mcpMode := flag.Bool("mcp", false, "serve the investigation tools over stdio as an MCP server")
	flag.Parse()

	// MCP sessions own stdout for the JSON-RPC stream, so every log
	// line must go to stderr in that mode.
	var logger *slog.Logger
	if *mcpMode {
		logger = logging.NewWithWriter("investigator", os.Stderr)
	} else {
		logger = logging.New("investigator")
	}

	if err := run(logger, *mcpMode); err != nil {
		logger.Error("service stopped", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(logger *slog.Logger, mcpMode bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	shutdownTracing, err := telemetry.Init(ctx, "investigator", config.String("OTEL_EXPORTER_OTLP_ENDPOINT", ""))
	if err != nil {
		return fmt.Errorf("initialize tracing: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := shutdownTracing(shutdownCtx); err != nil {
			logger.Warn("flush traces", slog.String("error", err.Error()))
		}
	}()

	dsn := config.String("DATABASE_URL",
		"postgres://postgres:postgres@localhost:5432/payments?sslmode=disable")
	ledgerAddr := config.String("LEDGER_GRPC_ADDR", "localhost:9001")
	kafkaBroker := config.String("KAFKA_BROKER", "localhost:19092")

	var pool *pgxpool.Pool
	if err := postgres.Retry(ctx, 30*time.Second, time.Second, func() error {
		var connectErr error
		pool, connectErr = postgres.Connect(ctx, dsn)
		return connectErr
	}); err != nil {
		return err
	}
	defer pool.Close()
	postgres.RegisterPoolMetrics(pool)

	ledgerConn, err := grpc.NewClient(ledgerAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()))
	if err != nil {
		return err
	}
	defer ledgerConn.Close()
	ledgerClient := ledgerv1.NewLedgerServiceClient(ledgerConn)

	// WithDatabase is required by the plugin's validation even though
	// WithPool means it is never used to open a connection, the pool
	// is already connected.
	pgEngine, err := postgresql.NewPostgresEngine(ctx,
		postgresql.WithPool(pool),
		postgresql.WithDatabase(pool.Config().ConnConfig.Database))
	if err != nil {
		return err
	}
	pgPlugin := &postgresql.Postgres{Engine: pgEngine}

	anthropicKey := config.String("ANTHROPIC_API_KEY", "")
	geminiKey := config.String("GEMINI_API_KEY", "")
	provider := strings.ToLower(strings.TrimSpace(config.String("INVESTIGATOR_PROVIDER", "auto")))
	if provider == "auto" {
		switch {
		case geminiKey != "":
			provider = "gemini"
		case anthropicKey != "":
			provider = "anthropic"
		default:
			provider = "rules"
		}
	}

	plugins := []api.Plugin{pgPlugin}
	switch provider {
	case "gemini":
		if geminiKey == "" {
			return fmt.Errorf("GEMINI_API_KEY is required when INVESTIGATOR_PROVIDER=gemini")
		}
		plugins = append(plugins, &googlegenai.GoogleAI{APIKey: geminiKey})
	case "anthropic":
		if anthropicKey == "" {
			return fmt.Errorf("ANTHROPIC_API_KEY is required when INVESTIGATOR_PROVIDER=anthropic")
		}
		plugins = append(plugins, &anthropic.Anthropic{APIKey: anthropicKey})
	case "rules":
	default:
		return fmt.Errorf("unsupported INVESTIGATOR_PROVIDER %q (use auto, gemini, anthropic, or rules)", provider)
	}
	g := genkit.Init(ctx, genkit.WithPlugins(plugins...))

	embedder := fraudinfra.NewHashingEmbedder().DefineEmbedder(g)
	patterns, err := infra.NewPgVectorStore(ctx, g, pgPlugin, embedder)
	if err != nil {
		return err
	}
	if err := postgres.Retry(ctx, 15*time.Second, time.Second, func() error {
		return patterns.SeedIfEmpty(ctx)
	}); err != nil {
		return err
	}

	var geo infra.GeoResolver
	if config.String("GEO_PROVIDER", "static") == "ipapi" {
		geo = fraudinfra.NewHTTPGeoResolver()
	} else {
		geo = fraudinfra.NewStaticGeoResolver()
	}

	mcpServer := infra.NewMCPServer(g, ledgerClient, geo, patterns)

	if mcpMode {
		// MCP sessions own stdout, so logs must go elsewhere. The
		// harness that spawned us reads stderr.
		logger.Info("serving MCP over stdio")
		return mcpServer.ServeStdio()
	}

	go metrics.Serve(ctx, config.String("METRICS_ADDR", ":9103"), logger)

	var advisor usecase.Advisor
	switch provider {
	case "gemini":
		model := config.String("GEMINI_MODEL", "googleai/gemini-3.5-flash-lite")
		advisor = infra.NewTimedAdvisor("gemini", infra.NewGenkitAdvisor(g, model))
		logger.Info("using gemini advisor", slog.String("model", model))
	case "anthropic":
		model := config.String("ANTHROPIC_MODEL", "anthropic/claude-sonnet-5")
		advisor = infra.NewTimedAdvisor("anthropic", infra.NewGenkitAdvisor(g, model))
		logger.Info("using anthropic advisor", slog.String("model", model))
	default:
		advisor = infra.NewTimedAdvisor("rule_based", infra.NewRuleBasedAdvisor(g))
		logger.Info("using rule based advisor")
	}

	reviewWriter := platformkafka.NewWriter([]string{kafkaBroker}, platformkafka.TopicReviewEvents)
	defer reviewWriter.Close()
	deadLetterWriter := platformkafka.NewWriter([]string{kafkaBroker}, platformkafka.TopicInvestigationDLQ)
	defer deadLetterWriter.Close()

	notifiers := []usecase.Notifier{infra.NewMetricsNotifier()}
	if url := config.String("SLACK_WEBHOOK_URL", ""); url != "" {
		notifiers = append(notifiers, infra.NewSlackNotifier(url))
		logger.Info("slack notifier enabled")
	}
	if key := config.String("RESEND_API_KEY", ""); key != "" {
		notifiers = append(notifiers, infra.NewResendNotifier(
			key,
			config.String("RESEND_FROM", "geovanniizi2002@hotmail.com"),
			config.String("RESEND_TO", "geovanniizi2002@hotmail.com")))
		logger.Info("resend notifier enabled")
	}

	investigator := usecase.NewInvestigator(
		advisor,
		infra.NewReviewRepository(pool),
		infra.NewKafkaProgressPublisher(reviewWriter),
		notifiers,
		logger,
	)

	reader := platformkafka.NewReader([]string{kafkaBroker},
		platformkafka.TopicPaymentEvents, "investigator")
	defer reader.Close()

	logger.Info("investigator consuming payment events")
	consumer := infra.NewConsumer(reader, deadLetterWriter, investigator, logger, infra.NewPostgresInbox(pool))
	for {
		err := consumer.Run(ctx)
		if err == nil || ctx.Err() != nil {
			return nil
		}
		logger.Warn("investigator stream interrupted, retrying", slog.String("error", err.Error()))
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}
