package infra

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/huncoding/payment-processor-course/internal/investigador/domain"
	"github.com/huncoding/payment-processor-course/internal/investigador/usecase"
	"github.com/huncoding/payment-processor-course/internal/platform/metrics"
	kafkago "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

type messageReader interface {
	FetchMessage(context.Context) (kafkago.Message, error)
	CommitMessages(context.Context, ...kafkago.Message) error
}

type deadLetterWriter interface {
	WriteMessages(context.Context, ...kafkago.Message) error
}

type inboxClaim int

const (
	inboxBusy inboxClaim = iota
	inboxAcquired
	inboxCompleted
)

type eventInbox interface {
	Claim(context.Context, string) (inboxClaim, string, error)
	Finish(context.Context, string, string, string) error
	Release(context.Context, string, string) error
}

type Consumer struct {
	reader       messageReader
	deadLetters  deadLetterWriter
	investigator *usecase.Investigator
	logger       *slog.Logger
	inbox        eventInbox
}

const maxInvestigationAttempts = 3

var investigationEvents = metrics.NewCounter("investigator_events_total", "Investigation event outcomes.", "outcome")

func NewConsumer(reader messageReader, deadLetters deadLetterWriter, investigator *usecase.Investigator, logger *slog.Logger, inboxes ...eventInbox) *Consumer {
	c := &Consumer{reader: reader, deadLetters: deadLetters, investigator: investigator, logger: logger}
	if len(inboxes) > 0 {
		c.inbox = inboxes[0]
	}
	return c
}

func (c *Consumer) Run(ctx context.Context) error {
	for {
		msg, err := c.reader.FetchMessage(ctx)
		if err != nil {
			return fmt.Errorf("fetch message: %w", err)
		}
		c.logger.Info("received investigation event", "topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset)

		var event domain.PaymentCase
		if err := json.Unmarshal(msg.Value, &event); err != nil {
			if c.deadLetters == nil {
				return fmt.Errorf("unmarshal message at %s/%d/%d: %w", msg.Topic, msg.Partition, msg.Offset, err)
			}
			dlqMessage := kafkago.Message{
				Key:   msg.Key,
				Value: msg.Value,
				Headers: []kafkago.Header{
					{Key: "source_topic", Value: []byte(msg.Topic)},
					{Key: "decode_error", Value: []byte(err.Error())},
				},
			}
			if dlqErr := c.deadLetters.WriteMessages(ctx, dlqMessage); dlqErr != nil {
				return fmt.Errorf("publish malformed message to dead-letter topic: %w", dlqErr)
			}
			if commitErr := c.reader.CommitMessages(ctx, msg); commitErr != nil {
				return fmt.Errorf("commit dead-lettered message: %w", commitErr)
			}
			c.logger.Error("malformed investigation event moved to dead-letter topic", "topic", msg.Topic, "partition", msg.Partition, "offset", msg.Offset)
			continue
		}

		messageCtx := otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier{"traceparent": event.TraceParent})
		alreadyHandled := false
		claimToken := ""
		if c.inbox != nil {
			if _, parseErr := uuid.Parse(event.EventID); parseErr != nil {
				name := append([]byte(msg.Topic+"\x00"+string(msg.Key)+"\x00"), msg.Value...)
				event.EventID = uuid.NewSHA1(uuid.NameSpaceOID, name).String()
			}
			for {
				claim, token, claimErr := c.inbox.Claim(ctx, event.EventID)
				if claimErr != nil {
					return fmt.Errorf("claim event %s: %w", event.EventID, claimErr)
				}
				if claim == inboxCompleted {
					investigationEvents.WithLabelValues("duplicate").Inc()
					if err := c.reader.CommitMessages(ctx, msg); err != nil {
						return fmt.Errorf("commit duplicate event %s: %w", event.EventID, err)
					}
					alreadyHandled = true
					break
				}
				if claim == inboxAcquired {
					claimToken = token
					break
				}
				timer := time.NewTimer(250 * time.Millisecond)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
			}
		}
		if alreadyHandled {
			continue
		}
		var investigationErr error
		for attempt := 1; attempt <= maxInvestigationAttempts; attempt++ {
			investigationErr = c.investigator.Handle(messageCtx, event)
			if investigationErr == nil {
				break
			}
			if attempt < maxInvestigationAttempts {
				investigationEvents.WithLabelValues("retry").Inc()
				timer := time.NewTimer(time.Duration(attempt) * 250 * time.Millisecond)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
			}
		}
		if investigationErr != nil {
			if c.deadLetters == nil {
				if c.inbox != nil {
					_ = c.inbox.Release(ctx, event.EventID, claimToken)
				}
				return fmt.Errorf("investigation failed after %d attempts for %s: %w", maxInvestigationAttempts, event.PaymentID, investigationErr)
			}
			dlqMessage := kafkago.Message{Key: msg.Key, Value: msg.Value, Headers: []kafkago.Header{
				{Key: "source_topic", Value: []byte(msg.Topic)},
				{Key: "failure_reason", Value: []byte(investigationErr.Error())},
				{Key: "attempts", Value: []byte(fmt.Sprint(maxInvestigationAttempts))},
			}}
			if err := c.deadLetters.WriteMessages(ctx, dlqMessage); err != nil {
				if c.inbox != nil {
					_ = c.inbox.Release(ctx, event.EventID, claimToken)
				}
				return fmt.Errorf("publish failed investigation to dead-letter topic: %w", err)
			}
			if c.inbox != nil {
				if err := c.inbox.Finish(ctx, event.EventID, claimToken, "dead_lettered"); err != nil {
					return fmt.Errorf("finish dead-lettered event %s: %w", event.EventID, err)
				}
			}
			investigationEvents.WithLabelValues("dead_lettered").Inc()
			if err := c.reader.CommitMessages(ctx, msg); err != nil {
				return fmt.Errorf("commit dead-lettered investigation: %w", err)
			}
			c.logger.Error("investigation moved to dead-letter topic after retries", slog.String("payment_id", event.PaymentID), slog.String("error", investigationErr.Error()))
			continue
		}
		if c.inbox != nil {
			if err := c.inbox.Finish(ctx, event.EventID, claimToken, "completed"); err != nil {
				return fmt.Errorf("finish event %s: %w", event.EventID, err)
			}
		}
		if err := c.reader.CommitMessages(ctx, msg); err != nil {
			return fmt.Errorf("commit investigation event %s: %w", event.PaymentID, err)
		}
		investigationEvents.WithLabelValues("completed").Inc()
	}
}
