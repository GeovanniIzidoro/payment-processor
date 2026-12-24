// Command fraud runs the scoring service used inside the synchronous authorization path.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/huncoding/payment-processor-course/internal/fraud/adapter"
	"github.com/huncoding/payment-processor-course/internal/fraud/infra"
	"github.com/huncoding/payment-processor-course/internal/fraude/domain"
	"github.com/huncoding/payment-processor-course/internal/fraude/usecase"
	"github.com/huncoding/payment-processor-course/internal/platform/config"
	"github.com/huncoding/payment-processor-course/internal/platform/logging"
	"github.com/huncoding/payment-processor-course/internal/platform/metrics"
	"github.com/huncoding/payment-processor-course/internal/platform/telemetry"
	fraudv1 "github.com/huncoding/payment-processor-course/proto/gen/go/fraud/v1"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
)

func main() {
	logger := logging.New("fraud")
	if err := run(logger); err != nil {
		logger.Error("service stopped", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	shutdownTracing, err := telemetry.Init(ctx, "fraud", config.String("OTEL_EXPORTER_OTLP_ENDPOINT", ""))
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

	grpcAddr := config.String("GRPC_ADDR", ":9002")
	metricsAddr := config.String("METRICS_ADDR", ":9102")
	modelPath := config.String("MODEL_PATH", "")
	go metrics.Serve(ctx, metricsAddr, logger)

	batchSize := config.Int("BATCH_SIZE")
	if batchSize <= 0 {
		batchSize = 32
	}
	batchWait := config.Duration("BATCH_WAIT", 5*time.Millisecond)

	model, err := infra.LoadModel(modelPath)
	if err != nil {
		return err
	}
	logger.Info("model loaded", slog.String("version", model.Version))

	var geo usecase.GeoResolver
	if config.String("GEO_PROVIDER", "static") == "ipapi" {
		geo = infra.NewHTTPGeoResolver()
		logger.Info("using ipapi.co geo resolver")
	} else {
		geo = infra.NewStaticGeoResolver()
		logger.Info("using static geo resolver")
	}

	pipeline := usecase.NewPipeline(
		model,
		geo,
		infra.NewHashingEmbedder(),
		noOpSemanticCache{},
		logger,
		batchSize,
		batchWait,
	)
	defer pipeline.Close()

	listener, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		return fmt.Errorf("listen for fraud gRPC: %w", err)
	}
	defer func() {
		if err := listener.Close(); err != nil {
			logger.Error("close fraud gRPC listener", slog.String("error", err.Error()))
		}
	}()

	server := grpc.NewServer(grpc.ChainUnaryInterceptor(metrics.UnaryServerInterceptor()), grpc.StatsHandler(otelgrpc.NewServerHandler()))
	fraudv1.RegisterFraudServiceServer(server, adapter.NewServer(pipeline, logger))

	go func() {
		<-ctx.Done()
		server.GracefulStop()
	}()

	logger.Info("starting gRPC server", slog.String("addr", grpcAddr))
	if err := server.Serve(listener); err != nil {
		return fmt.Errorf("serve fraud gRPC: %w", err)
	}
	return nil
}

type noOpSemanticCache struct{}

func (noOpSemanticCache) Lookup([]float64) (domain.Verdict, float64, bool) {
	return "", 0, false
}

func (noOpSemanticCache) Store([]float64, domain.Verdict) {}
