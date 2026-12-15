package kafka

import (
	"context"
	"testing"
	"time"

	kafkago "github.com/segmentio/kafka-go"
)

func TestNewWriter(t *testing.T) {
	writer := NewWriter([]string{"localhost:9092"}, TopicPaymentEvents)
	defer writer.Close()

	if writer.Topic != TopicPaymentEvents {
		t.Errorf("Topic = %q, want %q", writer.Topic, TopicPaymentEvents)
	}
	if writer.Balancer == nil {
		t.Error("Balancer is nil")
	}
	if writer.BatchTimeout != 10*time.Millisecond {
		t.Errorf("BatchTimeout = %s, want 10ms", writer.BatchTimeout)
	}
	if writer.RequiredAcks != kafkago.RequireNone {
		t.Errorf("RequiredAcks = %v, want RequireNone", writer.RequiredAcks)
	}
}

func TestNewReader(t *testing.T) {
	reader := NewReader([]string{"localhost:9092"}, TopicReviewEvents, "test-group")
	if err := reader.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

func TestEnsureTopicsReturnsCanceledContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := EnsureTopics(ctx, "127.0.0.1:1")
	if err == nil {
		t.Fatal("EnsureTopics() error = nil, want canceled dial error")
	}
}
