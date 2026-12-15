package postgres

import (
	"context"
	"strings"
	"testing"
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
