package usecase

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAccountsReturnsNextCursorForAdditionalRows(t *testing.T) {
	first := AccountEntry{AccountID: "00000000-0000-0000-0000-000000000101", CreatedAt: time.Unix(100, 0).UTC()}
	second := AccountEntry{AccountID: "00000000-0000-0000-0000-000000000100", CreatedAt: time.Unix(99, 0).UTC()}
	repo := &authorizerRepositoryStub{accountRows: []AccountEntry{first, second}}
	authorizer := &Authorizer{repo: repo}

	items, next, err := authorizer.Accounts(context.Background(), "workspace-1", 1, "")
	if err != nil {
		t.Fatalf("Accounts() error = %v", err)
	}
	if len(items) != 1 || items[0].AccountID != first.AccountID || next == "" {
		t.Fatalf("Accounts() = %#v next=%q, want first row and next cursor", items, next)
	}
	cursor, err := DecodeCursor(next)
	if err != nil || cursor.ID != first.AccountID || !cursor.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("DecodeCursor(next) = %#v, %v", cursor, err)
	}
}

func TestDecodeCursorRejectsMalformedTokens(t *testing.T) {
	_, err := DecodeCursor("not-a-valid-cursor")
	if !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("DecodeCursor() error = %v, want ErrInvalidCursor", err)
	}
}
