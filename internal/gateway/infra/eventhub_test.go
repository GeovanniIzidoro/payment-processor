package infra

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	kafkago "github.com/segmentio/kafka-go"
)

type fakeReader struct {
	readFunc func(ctx context.Context) (kafkago.Message, error)
}

func (f *fakeReader) ReadMessage(ctx context.Context) (kafkago.Message, error) {
	return f.readFunc(ctx)
}

func TestNewEventHub(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewEventHub(logger)
	if hub == nil {
		t.Fatal("NewEventHub returned nil")
	}
	if hub.subs == nil || hub.global == nil {
		t.Fatal("internal maps not initialized")
	}
}

func TestEventHubSubscribeAndCancel(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewEventHub(logger)

	paymentID := "pay-123"
	ch1, cancel1 := hub.Subscribe("ws-1", paymentID)
	ch2, cancel2 := hub.Subscribe("ws-1", paymentID)

	payload := []byte(`{"workspace_id":"ws-1","payment_id":"pay-123","status":"approved"}`)
	hub.dispatch("payment.approved", payload)

	select {
	case msg := <-ch1:
		if string(msg) != string(payload) {
			t.Fatalf("ch1 got %s, want %s", msg, payload)
		}
	default:
		t.Fatal("ch1 did not receive message")
	}

	select {
	case msg := <-ch2:
		if string(msg) != string(payload) {
			t.Fatalf("ch2 got %s, want %s", msg, payload)
		}
	default:
		t.Fatal("ch2 did not receive message")
	}

	// Cancel one subscriber: second remains and paymentID entry persists.
	cancel1()
	cancel1() // test once.Do idempotence

	hub.mu.RLock()
	if _, ok := hub.subs["ws-1"][paymentID]; !ok {
		t.Fatal("subs[paymentID] should still exist after cancelling only first sub")
	}
	hub.mu.RUnlock()

	// Cancel second subscriber: paymentID key should be deleted.
	cancel2()
	cancel2() // idempotence

	hub.mu.RLock()
	if _, ok := hub.subs["ws-1"][paymentID]; ok {
		t.Fatal("subs[paymentID] should be removed after all subs cancelled")
	}
	hub.mu.RUnlock()

	// Channel must be closed.
	if _, open := <-ch1; open {
		t.Fatal("ch1 was not closed")
	}
	if _, open := <-ch2; open {
		t.Fatal("ch2 was not closed")
	}
}

func TestEventHubSubscribeAllAndCancel(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewEventHub(logger)

	ch, cancel := hub.SubscribeAll("ws-1")
	payload := []byte(`{"workspace_id":"ws-1","payment_id":"pay-456"}`)
	hub.DispatchForTest("review.started", payload)

	select {
	case ev := <-ch:
		if ev.Kind != "review.started" || string(ev.Payload) != string(payload) {
			t.Fatalf("unexpected event: %+v", ev)
		}
	default:
		t.Fatal("SubscribeAll channel did not receive event")
	}

	cancel()
	cancel() // idempotence

	hub.mu.RLock()
	if len(hub.global) != 0 {
		t.Fatalf("global subs len = %d, want 0", len(hub.global))
	}
	hub.mu.RUnlock()

	if _, open := <-ch; open {
		t.Fatal("global channel was not closed")
	}
}

func TestEventHubDoesNotCrossWorkspaceBoundaries(t *testing.T) {
	hub := NewEventHub(slog.New(slog.NewTextHandler(io.Discard, nil)))
	caseA, cancelA := hub.Subscribe("workspace-a", "same-payment-id")
	defer cancelA()
	caseB, cancelB := hub.Subscribe("workspace-b", "same-payment-id")
	defer cancelB()
	feedA, cancelFeedA := hub.SubscribeAll("workspace-a")
	defer cancelFeedA()
	feedB, cancelFeedB := hub.SubscribeAll("workspace-b")
	defer cancelFeedB()

	payload := []byte(`{"workspace_id":"workspace-a","payment_id":"same-payment-id","step":"human_decision"}`)
	hub.DispatchForTest("review", payload)
	if got := <-caseA; string(got) != string(payload) {
		t.Fatalf("workspace A case event = %s, want %s", got, payload)
	}
	if got := <-feedA; string(got.Payload) != string(payload) {
		t.Fatalf("workspace A feed event = %s, want %s", got.Payload, payload)
	}
	select {
	case got := <-caseB:
		t.Fatalf("workspace B received case event: %s", got)
	default:
	}
	select {
	case got := <-feedB:
		t.Fatalf("workspace B received feed event: %+v", got)
	default:
	}
}

func TestEventHubDispatchBufferFull(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewEventHub(logger)

	paymentID := "pay-full"
	chSub, cancelSub := hub.Subscribe("ws-1", paymentID)
	defer cancelSub()

	chAll, cancelAll := hub.SubscribeAll("ws-1")
	defer cancelAll()

	payload := []byte(`{"workspace_id":"ws-1","payment_id":"pay-full"}`)

	// Fill the 64-capacity buffers.
	for i := 0; i < 64; i++ {
		hub.dispatch("test.fill", payload)
	}

	// 65th dispatch hits default branch for both subs and global.
	hub.dispatch("test.overflow", payload)

	// Verify buffer has 64 items and did not deadlock.
	if len(chSub) != 64 {
		t.Fatalf("expected chSub len 64, got %d", len(chSub))
	}
	if len(chAll) != 64 {
		t.Fatalf("expected chAll len 64, got %d", len(chAll))
	}
}

func TestEventHubDispatchInvalidJSON(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := NewEventHub(logger)

	ch, cancel := hub.Subscribe("ws-1", "pay-1")
	defer cancel()

	hub.dispatch("invalid", []byte("invalid-json"))

	select {
	case msg := <-ch:
		t.Fatalf("unexpected message received: %s", msg)
	default:
	}
}

func TestEventHubRunTopic(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	tests := []struct {
		name    string
		reader  *fakeReader
		ctx     func() (context.Context, context.CancelFunc)
		wantErr bool
	}{
		{
			name: "dispatches message then exits cleanly on context cancel",
			reader: func() *fakeReader {
				calls := 0
				return &fakeReader{
					readFunc: func(ctx context.Context) (kafkago.Message, error) {
						calls++
						if calls == 1 {
							return kafkago.Message{
								Value: []byte(`{"workspace_id":"ws-1","payment_id":"pay-topic"}`),
							}, nil
						}
						<-ctx.Done()
						return kafkago.Message{}, ctx.Err()
					},
				}
			}(),
			ctx: func() (context.Context, context.CancelFunc) {
				ctx, cancel := context.WithCancel(context.Background())
				// cancel will be called by test during second call
				return ctx, cancel
			},
			wantErr: false,
		},
		{
			name: "returns error on reader failure",
			reader: &fakeReader{
				readFunc: func(ctx context.Context) (kafkago.Message, error) {
					return kafkago.Message{}, errors.New("kafka broker unreachable")
				},
			},
			ctx: func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.Background())
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hub := NewEventHub(logger)
			ctx, cancel := tt.ctx()
			defer cancel()

			if tt.name == "dispatches message then exits cleanly on context cancel" {
				ch, subCancel := hub.Subscribe("ws-1", "pay-topic")
				defer subCancel()

				errCh := make(chan error, 1)
				go func() {
					errCh <- hub.RunTopic(ctx, tt.reader, "payment.created")
				}()

				// Wait for message to be dispatched
				msg := <-ch
				if string(msg) != `{"workspace_id":"ws-1","payment_id":"pay-topic"}` {
					t.Fatalf("unexpected message: %s", msg)
				}
				cancel() // trigger context cancellation

				err := <-errCh
				if err != nil {
					t.Fatalf("RunTopic error = %v, want nil", err)
				}
				return
			}

			err := hub.RunTopic(ctx, tt.reader, "test.kind")
			if (err != nil) != tt.wantErr {
				t.Fatalf("RunTopic() err = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}
