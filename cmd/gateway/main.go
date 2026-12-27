// Command gateway exposes the public HTTP API and streams payment events from Kafka.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/huncoding/payment-processor-course/internal/gateway/adapter"
	"github.com/huncoding/payment-processor-course/internal/gateway/infra"
	"github.com/huncoding/payment-processor-course/internal/gateway/usecase"
	"github.com/huncoding/payment-processor-course/internal/platform/config"
	platformkafka "github.com/huncoding/payment-processor-course/internal/platform/kafka"
	"github.com/huncoding/payment-processor-course/internal/platform/logging"
	platformpostgres "github.com/huncoding/payment-processor-course/internal/platform/postgres"
	"github.com/huncoding/payment-processor-course/internal/platform/telemetry"
	ledgerv1 "github.com/huncoding/payment-processor-course/proto/gen/go/ledger/v1"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	logger := logging.New("gateway")
	if err := run(logger); err != nil {
		logger.Error("service stopped", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	shutdownTracing, err := telemetry.Init(ctx, "gateway", config.String("OTEL_EXPORTER_OTLP_ENDPOINT", ""))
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

	httpAddr := config.String("HTTP_ADDR", ":8080")
	ledgerAddr := config.String("LEDGER_GRPC_ADDR", "localhost:9001")
	kafkaBroker := config.String("KAFKA_BROKER", "localhost:19092")
	instanceID := config.String("POD_NAME", "")
	if instanceID == "" {
		var hostnameErr error
		instanceID, hostnameErr = os.Hostname()
		if hostnameErr != nil {
			return fmt.Errorf("resolve gateway instance id: %w", hostnameErr)
		}
	}
	dsn := config.String("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/payments?sslmode=disable")
	smtpPort, err := strconv.Atoi(config.String("AUTH_SMTP_PORT", "587"))
	if err != nil || smtpPort < 1 || smtpPort > 65535 {
		return fmt.Errorf("invalid AUTH_SMTP_PORT")
	}
	secureCookie, err := strconv.ParseBool(config.String("AUTH_COOKIE_SECURE", "false"))
	if err != nil {
		return fmt.Errorf("invalid AUTH_COOKIE_SECURE: %w", err)
	}
	allowInsecureSMTP, err := strconv.ParseBool(config.String("AUTH_SMTP_ALLOW_INSECURE", "false"))
	if err != nil {
		return fmt.Errorf("invalid AUTH_SMTP_ALLOW_INSECURE: %w", err)
	}
	requireEmailVerification, err := strconv.ParseBool(config.String("AUTH_REQUIRE_EMAIL_VERIFICATION", "true"))
	if err != nil {
		return fmt.Errorf("invalid AUTH_REQUIRE_EMAIL_VERIFICATION: %w", err)
	}
	authRateLimit, err := strconv.Atoi(config.String("AUTH_RATE_LIMIT_PER_MINUTE", "10"))
	if err != nil || authRateLimit < 1 {
		return fmt.Errorf("invalid AUTH_RATE_LIMIT_PER_MINUTE")
	}

	if err := platformpostgres.Retry(ctx, 30*time.Second, time.Second, func() error {
		return platformpostgres.Migrate(ctx, dsn)
	}); err != nil {
		return fmt.Errorf("apply gateway migrations: %w", err)
	}
	var pool *pgxpool.Pool
	if err := platformpostgres.Retry(ctx, 30*time.Second, time.Second, func() error {
		var connectErr error
		pool, connectErr = platformpostgres.Connect(ctx, dsn)
		return connectErr
	}); err != nil {
		return fmt.Errorf("connect to gateway database: %w", err)
	}
	defer pool.Close()
	platformpostgres.RegisterPoolMetrics(pool)

	ledgerConn, err := grpc.NewClient(ledgerAddr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithStatsHandler(otelgrpc.NewClientHandler()))
	if err != nil {
		return fmt.Errorf("connect to ledger: %w", err)
	}
	defer ledgerConn.Close()

	consumerGroup := "gateway-" + instanceID
	paymentReader := platformkafka.NewLatestReader([]string{kafkaBroker}, platformkafka.TopicPaymentEvents, consumerGroup)
	defer func() {
		if err := paymentReader.Close(); err != nil {
			logger.Error("close payment event reader", slog.String("error", err.Error()))
		}
	}()

	reviewReader := platformkafka.NewLatestReader([]string{kafkaBroker}, platformkafka.TopicReviewEvents, consumerGroup)
	defer func() {
		if err := reviewReader.Close(); err != nil {
			logger.Error("close review event reader", slog.String("error", err.Error()))
		}
	}()

	events := infra.NewEventHub(logger)
	var readersWG sync.WaitGroup
	readersWG.Add(2)
	go func() {
		defer readersWG.Done()
		runTopicLoop(ctx, logger, "payment", func() error {
			return events.RunTopic(ctx, paymentReader, "payment")
		})
	}()
	go func() {
		defer readersWG.Done()
		runTopicLoop(ctx, logger, "review", func() error {
			return events.RunTopic(ctx, reviewReader, "review")
		})
	}()

	apiHandler := adapter.NewHandler(ledgerv1.NewLedgerServiceClient(ledgerConn), events, logger).Routes()
	authMailer := infra.NewSMTPMailer(infra.SMTPConfig{
		Host:          config.String("AUTH_SMTP_HOST", ""),
		Port:          smtpPort,
		Username:      config.String("AUTH_SMTP_USERNAME", ""),
		Password:      config.String("AUTH_SMTP_PASSWORD", ""),
		From:          config.String("AUTH_SMTP_FROM", ""),
		PublicURL:     config.String("AUTH_PUBLIC_URL", "http://localhost:3001"),
		AllowInsecure: allowInsecureSMTP,
	})
	authRepository := infra.NewAuthRepository(pool)
	go runInvitationOutbox(ctx, logger, authRepository, authMailer)
	authService := usecase.NewAuthService(authRepository, authMailer).
		WithEmailVerification(requireEmailVerification)
	authHandler := adapter.NewAuthHandler(authService, logger, secureCookie).WithAuthRateLimit(authRateLimit, time.Minute)
	mux := http.NewServeMux()
	mux.Handle("/v1/auth/", authHandler.Routes())
	mux.Handle("/v1/", authHandler.Require(apiHandler))
	mux.Handle("/", apiHandler)

	server := &http.Server{
		Addr:              httpAddr,
		Handler:           otelhttp.NewHandler(telemetry.TraceIDHeader(mux), "gateway.http"),
		ReadHeaderTimeout: 5 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.ListenAndServe()
	}()

	logger.Info("starting HTTP server", slog.String("addr", httpAddr))
	select {
	case err := <-serverErrors:
		stop()
		readersWG.Wait()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve gateway HTTP: %w", err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := server.Shutdown(shutdownCtx)
		readersWG.Wait()
		if err != nil {
			return fmt.Errorf("shutdown gateway HTTP: %w", err)
		}
		return nil
	}
}

func runInvitationOutbox(ctx context.Context, logger *slog.Logger, repository *infra.AuthRepository, mailer *infra.SMTPMailer) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := repository.DeliverWorkspaceInvitationOutbox(ctx, mailer); err != nil {
				logger.Error("deliver workspace invitation", slog.String("error", err.Error()))
			}
		}
	}
}

func runTopicLoop(ctx context.Context, logger *slog.Logger, kind string, run func() error) {
	for {
		err := run()
		if err == nil || ctx.Err() != nil {
			return
		}
		logger.Warn("event stream reader interrupted, retrying",
			slog.String("kind", kind),
			slog.String("error", err.Error()))
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
