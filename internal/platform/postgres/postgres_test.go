package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestConnectRejectsInvalidDSN(t *testing.T) {
	_, err := Connect(context.Background(), "://invalid")
	if err == nil {
		t.Fatal("Connect() error = nil, want invalid DSN error")
	}
	if !strings.Contains(err.Error(), "failed to parse dsn") {
		t.Fatalf("Connect() error = %q, want parse context", err.Error())
	}
}

func TestRetry(t *testing.T) {
	t.Run("succeeds after transient failures", func(t *testing.T) {
		attempts := 0
		err := Retry(context.Background(), 200*time.Millisecond, 5*time.Millisecond, func() error {
			attempts++
			if attempts < 3 {
				return errors.New("not ready")
			}
			return nil
		})
		if err != nil {
			t.Fatalf("Retry() error = %v, want nil", err)
		}
		if attempts != 3 {
			t.Fatalf("attempts = %d, want 3", attempts)
		}
	})

	t.Run("returns last error when context is canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		want := errors.New("still failing")
		err := Retry(ctx, time.Second, 5*time.Millisecond, func() error {
			return want
		})
		if !errors.Is(err, want) {
			t.Fatalf("Retry() error = %v, want %v", err, want)
		}
	})
}
