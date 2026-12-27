// Command ledger runs the money movement service: gRPC API, embedded migrations and the outbox relay.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/huncoding/payment-processor-course/internal/ledger/adapter"
	"github.com/huncoding/payment-processor-course/internal/ledger/infra"
	"github.com/huncoding/payment-processor-course/internal/ledger/usecase"
	"github.com/huncoding/payment-processor-course/internal/platform/config"
	"github.com/huncoding/payment-processor-course/internal/platform/kafka"
	"github.com/huncoding/payment-processor-course/internal/platform/logging"
	"github.com/huncoding/payment-processor-course/internal/platform/metrics"
	"github.com/huncoding/payment-processor-course/internal/platform/postgres"
	"github.com/huncoding/payment-processor-course/internal/platform/telemetry"
	fraudv1 "github.com/huncoding/payment-processor-course/proto/gen/go/fraud/v1"
	ledgerv1 "github.com/huncoding/payment-processor-course/proto/gen/go/ledger/v1"
	"github.com/jackc/pgx/v5/pgxpool"
	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	logger := logging.New("ledger")
	if len(os.Args) > 1 && os.Args[1] == "reconcile" {
		if err := reconcileOnce(context.Background(), logger); err != nil {
			logger.Error("one-shot reconciliation failed", slog.String("error", err.Error()))
			os.Exit(1)
		}
		return
	}
	if err := run(logger); err != nil {
		logger.Error("service stopped", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func reconcileOnce(ctx context.Context, logger *slog.Logger) error {
	key := config.String("STRIPE_API_KEY", "")
	if key == "" {
		return fmt.Errorf("STRIPE_API_KEY is required for direct Stripe reconciliation")
	}
	dsn := config.String("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/payments?sslmode=disable")
	if err := infra.Migrate(ctx, dsn); err != nil {
		return fmt.Errorf("apply ledger migrations: %w", err)
	}
	pool, err := postgres.Connect(ctx, dsn)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer pool.Close()
	local, err := infra.ReconcileOnce(ctx, pool)
	if err != nil {
		return err
	}
	stripe, err := infra.ReconcileStripeOnce(ctx, pool, infra.NewStripeProcessor(key), 100)
	if err != nil {
		return err
	}
	logger.Info("reconciliation complete",
		slog.Int64("unbalanced_payments", local.UnbalancedPayments),
		slog.Int64("invalid_entry_counts", local.InvalidEntryCounts),
		slog.Int64("missing_reviews", local.MissingReviews),
		slog.Int64("stale_outbox_rows", local.StaleOutboxRows),
		slog.Int64("processor_mismatches", local.ProcessorMismatches),
		slog.Int64("stripe_mismatches", stripe.StripeMismatches),
		slog.Int64("stripe_check_errors", stripe.StripeCheckErrors),
		slog.Int64("stripe_unresolved", stripe.StripeUnresolved))
	if stripe.StripeMismatches > 0 || stripe.StripeCheckErrors > 0 || stripe.StripeUnresolved > 0 || local.UnbalancedPayments > 0 || local.InvalidEntryCounts > 0 || local.MissingReviews > 0 || local.ProcessorMismatches > 0 {
		return fmt.Errorf("reconciliation found inconsistencies")
	}
	return nil
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	shutdownTracing, err := telemetry.Init(ctx, "ledger", config.String("OTEL_EXPORTER_OTLP_ENDPOINT", ""))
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

	dsn := config.String("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/payments?sslmode=disable")
	grpcAddr := config.String("GRPC_ADDR", ":9001")
	metricsAddr := config.String("METRICS_ADDR", ":9101")
	fraudAddr := config.String("FRAUD_GRPC_ADDR", "localhost:9002")
	kafkaBroker := config.String("KAFKA_BROKER", "localhost:19092")

	go metrics.Serve(ctx, metricsAddr, logger)

	if err := postgres.Retry(ctx, 30*time.Second, time.Second, func() error {
		return infra.Migrate(ctx, dsn)
	}); err != nil {
		return fmt.Errorf("apply ledger migrations: %w", err)
	}
	logger.Info("migrations applied")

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

	if err := postgres.Retry(ctx, 15*time.Second, time.Second, func() error {
		return kafka.EnsureTopics(ctx, kafkaBroker)
	}); err != nil {
		logger.Warn("topic bootstrap failed, continuing", slog.String("error", err.Error()))
	}

	fraudConn, err := grpc.NewClient(fraudAddr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithStatsHandler(otelgrpc.NewClientHandler()))
	if err != nil {
		return fmt.Errorf("connect to fraud service: %w", err)
	}
	defer fraudConn.Close()

	var processor usecase.PaymentProcessor
	var stripeProcessor *infra.StripeProcessor
	if key := config.String("STRIPE_API_KEY", ""); key != "" {
		stripeProcessor = infra.NewStripeProcessor(key)
		processor = stripeProcessor
		logger.Info("using stripe test mode processor")
	} else {
		processor = infra.NewFakeProcessor(logger)
		logger.Info("using fake processor")
	}

	repo := infra.NewRepository(pool)
	fraudClient := infra.NewFraudClient(fraudv1.NewFraudServiceClient(fraudConn))
	authorizer := usecase.NewAuthorizer(repo, fraudClient, processor, logger)

	paymentWriter := kafka.NewWriter([]string{kafkaBroker}, kafka.TopicPaymentEvents)
	reviewWriter := kafka.NewWriter([]string{kafkaBroker}, kafka.TopicReviewEvents)
	defer func() {
		if err := paymentWriter.Close(); err != nil {
			logger.Error("close payment event writer", slog.String("error", err.Error()))
		}
		if err := reviewWriter.Close(); err != nil {
			logger.Error("close review event writer", slog.String("error", err.Error()))
		}
	}()

	relay := infra.NewOutboxRelay(pool, map[string]*kafkago.Writer{
		kafka.TopicPaymentEvents: paymentWriter,
		kafka.TopicReviewEvents:  reviewWriter,
	}, logger, 250*time.Millisecond, 100)
	relayDone := make(chan struct{})
	go func() {
		defer close(relayDone)
		relay.Run(ctx)
	}()
	var reconciliation *infra.ReconciliationRunner
	if stripeProcessor != nil {
		reconciliation = infra.NewReconciliationRunner(pool, logger, time.Minute, stripeProcessor)
	} else {
		reconciliation = infra.NewReconciliationRunner(pool, logger, time.Minute)
	}
	go reconciliation.Run(ctx)

	listener, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		stop()
		<-relayDone
		return fmt.Errorf("listen for ledger gRPC: %w", err)
	}
	defer func() {
		if err := listener.Close(); err != nil {
			logger.Error("close ledger gRPC listener", slog.String("error", err.Error()))
		}
	}()

	server := grpc.NewServer(grpc.ChainUnaryInterceptor(metrics.UnaryServerInterceptor()), grpc.StatsHandler(otelgrpc.NewServerHandler()))
	ledgerv1.RegisterLedgerServiceServer(server, adapter.NewServer(authorizer))
	go func() {
		<-ctx.Done()
		server.GracefulStop()
	}()

	logger.Info("starting gRPC server", slog.String("addr", grpcAddr))
	serveErr := server.Serve(listener)
	stop()
	<-relayDone
	if serveErr != nil && !errors.Is(serveErr, grpc.ErrServerStopped) {
		return fmt.Errorf("serve ledger gRPC: %w", serveErr)
	}
	return nil
}
