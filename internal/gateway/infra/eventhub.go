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
	WorkspaceID string
	Kind        string
	Payload     []byte
}

// EventHub fans out Kafka messages to in-memory per-payment and global subscribers.
type EventHub struct {
	logger *slog.Logger

	mu     sync.RWMutex
	subs   map[string]map[string]map[chan []byte]struct{}
	global map[chan Event]string
}

func NewEventHub(logger *slog.Logger) *EventHub {
	return &EventHub{
		logger: logger,
		subs:   make(map[string]map[string]map[chan []byte]struct{}),
		global: make(map[chan Event]string),
	}
}

func (h *EventHub) Subscribe(workspaceID, paymentID string) (<-chan []byte, func()) {
	// Buffer absorbs bursts so slow clients do not stall dispatch.
	ch := make(chan []byte, 64)

	h.mu.Lock()
	if _, ok := h.subs[workspaceID]; !ok {
		h.subs[workspaceID] = make(map[string]map[chan []byte]struct{})
	}
	if _, ok := h.subs[workspaceID][paymentID]; !ok {
		h.subs[workspaceID][paymentID] = make(map[chan []byte]struct{})
	}
	h.subs[workspaceID][paymentID][ch] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	cancel := func() {
		// sync.Once prevents panic if callers invoke cancel multiple times.
		once.Do(func() {
			h.mu.Lock()
			if set, ok := h.subs[workspaceID][paymentID]; ok {
				delete(set, ch)
				if len(set) == 0 {
					delete(h.subs[workspaceID], paymentID)
				}
				if len(h.subs[workspaceID]) == 0 {
					delete(h.subs, workspaceID)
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

func (h *EventHub) SubscribeAll(workspaceID string) (<-chan Event, func()) {
	ch := make(chan Event, 64)

	h.mu.Lock()
	h.global[ch] = workspaceID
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
		WorkspaceID string `json:"workspace_id"`
		PaymentID   string `json:"payment_id"`
	}

	if err := json.Unmarshal(payload, &probe); err != nil {
		h.logger.Error("failed to unmarshal event payload", "err", err)
		return
	}
	if probe.WorkspaceID == "" {
		// Legacy and malformed events without tenant ownership are intentionally
		// not broadcast to authenticated subscribers.
		return
	}
	h.logger.Info("dispatching event", "kind", kind, "payment_id", probe.PaymentID, "workspace_id", probe.WorkspaceID)

	h.mu.RLock()
	defer h.mu.RUnlock()

	// Non-blocking sends drop messages for full buffers so one slow
	// subscriber cannot block other subscribers or the Kafka reader loop.
	for ch := range h.subs[probe.WorkspaceID][probe.PaymentID] {
		select {
		case ch <- payload:
		default:
		}
	}

	event := Event{WorkspaceID: probe.WorkspaceID, Kind: kind, Payload: payload}
	for ch, workspaceID := range h.global {
		if workspaceID != probe.WorkspaceID {
			continue
		}
		select {
		case ch <- event:
		default:
		}
	}
}
