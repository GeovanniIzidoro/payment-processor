package infra

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
	"github.com/huncoding/payment-processor-course/internal/investigador/usecase"
	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

type Consumer struct {
	reader       messageReader
	investigator *usecase.Investigator
	logger       *slog.Logger
}

type messageReader interface {
	ReadMessage(context.Context) (kafkago.Message, error)
}

func NewConsumer(reader messageReader, investigator *usecase.Investigator, logger *slog.Logger) *Consumer {
	return &Consumer{reader: reader, investigator: investigator, logger: logger}
}

func (c *Consumer) Run(ctx context.Context) (err error) {
	for {
		msg, err := c.reader.ReadMessage(ctx)
		if err != nil {
			return fmt.Errorf("read message: %w", err)
		}
		c.logger.Info("received message", "topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset, "key", string(msg.Key), "value", string(msg.Value))

		var event domain.PaymentCase
		if err := json.Unmarshal(msg.Value, &event); err != nil {
			return fmt.Errorf("unmarshal message: %w", err)
		}
		c.logger.Info("unmarshalled message", "event", event)

		messageCtx := otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier{"traceparent": event.TraceParent})
		if err := c.investigator.Handle(messageCtx, event); err != nil {
			c.logger.Error("investigation failed",
				slog.String("payment_id", event.PaymentID),
				slog.String("error", err.Error()))
		}
	}
}
