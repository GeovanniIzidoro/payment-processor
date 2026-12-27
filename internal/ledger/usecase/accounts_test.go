package usecase

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
)

func TestCreateAccountNormalizesInput(t *testing.T) {
	want := AccountEntry{AccountID: "c0f4b69f-ffb7-4bce-b4d2-cf4522b67ac6", OwnerName: "Primary account", Currency: "USD"}
	repo := &authorizerRepositoryStub{createdAccount: want}
	authorizer := NewAuthorizer(repo, &fraudScorerStub{}, &paymentProcessorStub{}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	got, err := authorizer.CreateAccount(context.Background(), "workspace-1", "  Primary account  ", " usd ")
	if err != nil {
		t.Fatalf("CreateAccount() error = %v", err)
	}
	if got != want || repo.createAccountName != "Primary account" || repo.createAccountCurrency != "USD" {
		t.Fatalf("CreateAccount() = %+v, repository received %q/%q", got, repo.createAccountName, repo.createAccountCurrency)
	}
}

func TestCreateAccountRejectsInvalidInput(t *testing.T) {
	authorizer := NewAuthorizer(&authorizerRepositoryStub{}, &fraudScorerStub{}, &paymentProcessorStub{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	tests := []struct {
		name      string
		ownerName string
		currency  string
		wantErr   error
	}{
		{name: "empty owner", ownerName: "  ", currency: "BRL", wantErr: domain.ErrInvalidAccountName},
		{name: "invalid currency length", ownerName: "Primary", currency: "BR", wantErr: domain.ErrInvalidCurrency},
		{name: "invalid currency characters", ownerName: "Primary", currency: "B1L", wantErr: domain.ErrInvalidCurrency},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := authorizer.CreateAccount(context.Background(), "workspace-1", tt.ownerName, tt.currency)
			if err == nil {
				t.Fatal("CreateAccount() error = nil")
			}
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("CreateAccount() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestListAccountsClampsLimit(t *testing.T) {
	want := []AccountEntry{{AccountID: "c0f4b69f-ffb7-4bce-b4d2-cf4522b67ac6", OwnerName: "Primary account", Currency: "BRL"}}
	repo := &authorizerRepositoryStub{accountRows: want}
	authorizer := NewAuthorizer(repo, &fraudScorerStub{}, &paymentProcessorStub{}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	got, _, err := authorizer.Accounts(context.Background(), "workspace-1", 0, "")
	if err != nil || len(got) != 1 || got[0].AccountID != want[0].AccountID || repo.accountsLimit != 21 {
		t.Fatalf("Accounts() = %+v, limit=%d, error=%v", got, repo.accountsLimit, err)
	}
}
