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
	"syscall"
	"time"

	"github.com/huncoding/payment-processor-course/internal/gateway/adapter"
	"github.com/huncoding/payment-processor-course/internal/gateway/infra"
	"github.com/huncoding/payment-processor-course/internal/platform/config"
	platformkafka "github.com/huncoding/payment-processor-course/internal/platform/kafka"
	"github.com/huncoding/payment-processor-course/internal/platform/logging"
	ledgerv1 "github.com/huncoding/payment-processor-course/proto/gen/go/ledger/v1"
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

	httpAddr := config.String("HTTP_ADDR", ":8080")
	ledgerAddr := config.String("LEDGER_GRPC_ADDR", "localhost:9001")
	kafkaBroker := config.String("KAFKA_BROKER", "localhost:19092")

	ledgerConn, err := grpc.NewClient(ledgerAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("connect to ledger: %w", err)
	}
	defer ledgerConn.Close()

	paymentReader := platformkafka.NewReader([]string{kafkaBroker}, platformkafka.TopicPaymentEvents, "gateway")
	defer func() {
		if err := paymentReader.Close(); err != nil {
			logger.Error("close payment event reader", slog.String("error", err.Error()))
		}
	}()

	reviewReader := platformkafka.NewReader([]string{kafkaBroker}, platformkafka.TopicReviewEvents, "gateway")
	defer func() {
		if err := reviewReader.Close(); err != nil {
			logger.Error("close review event reader", slog.String("error", err.Error()))
		}
	}()

	events := infra.NewEventHub(logger)
	readerErrors := make(chan error, 2)
	go func() {
		if err := events.RunTopic(ctx, paymentReader, "payment"); err != nil && ctx.Err() == nil {
			readerErrors <- fmt.Errorf("consume payment events: %w", err)
		}
	}()
	go func() {
		if err := events.RunTopic(ctx, reviewReader, "review"); err != nil && ctx.Err() == nil {
			readerErrors <- fmt.Errorf("consume review events: %w", err)
		}
	}()

	server := &http.Server{
		Addr:              httpAddr,
		Handler:           adapter.NewHandler(ledgerv1.NewLedgerServiceClient(ledgerConn), events, logger).Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.ListenAndServe()
	}()

	logger.Info("starting HTTP server", slog.String("addr", httpAddr))
	select {
	case err := <-serverErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		stop()
		return fmt.Errorf("serve gateway HTTP: %w", err)
	case err := <-readerErrors:
		stop()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if shutdownErr := server.Shutdown(shutdownCtx); shutdownErr != nil {
			return errors.Join(err, fmt.Errorf("shutdown gateway HTTP: %w", shutdownErr))
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown gateway HTTP: %w", err)
		}
		return nil
	}
}
