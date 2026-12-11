package infra

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"

	kafkago "github.com/segmentio/kafka-go"
)

// Event carries a tagged raw payload for global stream subscribers.
type Event struct {
	Kind    string
	Payload []byte
}

// EventHub fans out Kafka messages to in-memory per-payment and global subscribers.
type EventHub struct {
	logger *slog.Logger

	mu     sync.RWMutex
	subs   map[string]map[chan []byte]struct{}
	global map[chan Event]struct{}
}

func NewEventHub(logger *slog.Logger) *EventHub {
	return &EventHub{
		logger: logger,
		subs:   make(map[string]map[chan []byte]struct{}),
		global: make(map[chan Event]struct{}),
	}
}

func (h *EventHub) Subscribe(paymentID string) (<-chan []byte, func()) {
	// Buffer absorbs bursts so slow clients do not stall dispatch.
	ch := make(chan []byte, 64)

	h.mu.Lock()
	if _, ok := h.subs[paymentID]; !ok {
		h.subs[paymentID] = make(map[chan []byte]struct{})
	}
	h.subs[paymentID][ch] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	cancel := func() {
		// sync.Once prevents panic if callers invoke cancel multiple times.
		once.Do(func() {
			h.mu.Lock()
			if set, ok := h.subs[paymentID]; ok {
				delete(set, ch)
				if len(set) == 0 {
					delete(h.subs, paymentID)
				}
			}
			h.mu.Unlock()

			// Dispatch sends only while holding the read lock, so once the
			// write lock above is released no goroutine can still send to ch.
			close(ch)
		})
	}
	return ch, cancel
}

func (h *EventHub) SubscribeAll() (<-chan Event, func()) {
	ch := make(chan Event, 64)

	h.mu.Lock()
	h.global[ch] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.global, ch)
			h.mu.Unlock()
			close(ch)
		})
	}
	return ch, cancel
}

// TopicReader abstracts Kafka message consumption.
type TopicReader interface {
	ReadMessage(ctx context.Context) (kafkago.Message, error)
}

func (h *EventHub) RunTopic(ctx context.Context, reader TopicReader, kind string) error {
	for {
		msg, err := reader.ReadMessage(ctx)
		if err != nil {
			// Context cancellation signals a clean shutdown rather than a broker failure.
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		h.dispatch(kind, msg.Value)
	}
}

// DispatchForTest exposes dispatch to tests without requiring a Kafka reader.
func (h *EventHub) DispatchForTest(kind string, payload []byte) {
	h.dispatch(kind, payload)
}

func (h *EventHub) dispatch(kind string, payload []byte) {
	// Extract only payment_id to stay decoupled from full event schemas.
	var probe struct {
		PaymentID string `json:"payment_id"`
	}

	if err := json.Unmarshal(payload, &probe); err != nil {
		h.logger.Error("failed to unmarshal event payload", "err", err)
		return
	}
	h.logger.Info("dispatching event", "kind", kind, "payment_id", probe.PaymentID)

	h.mu.RLock()
	defer h.mu.RUnlock()

	// Non-blocking sends drop messages for full buffers so one slow
	// subscriber cannot block other subscribers or the Kafka reader loop.
	for ch := range h.subs[probe.PaymentID] {
		select {
		case ch <- payload:
		default:
		}
	}

	event := Event{Kind: kind, Payload: payload}
	for ch := range h.global {
		select {
		case ch <- event:
		default:
		}
	}
}
