package domain_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
)

func TestEntriesFor(t *testing.T) {
	tests := []struct {
		name   string
		charge domain.Charge
		want   []domain.Entry
	}{
		{
			name: "creates debit and settlement credit for a charge",
			charge: domain.Charge{
				AccountID:   "account-123",
				AmountCents: 1250,
			},
			want: []domain.Entry{
				{AccountID: "account-123", Direction: domain.DirectionDebit, AmountCents: 1250},
				{AccountID: domain.MerchantSettlementAccount, Direction: domain.DirectionCredit, AmountCents: 1250},
			},
		},
		{
			name: "maps zero-value charge fields",
			want: []domain.Entry{
				{AccountID: "", Direction: domain.DirectionDebit, AmountCents: 0},
				{AccountID: domain.MerchantSettlementAccount, Direction: domain.DirectionCredit, AmountCents: 0},
			},
		},
		{
			name: "preserves negative amount without validating the charge",
			charge: domain.Charge{
				AccountID:   "account-456",
				AmountCents: -1,
			},
			want: []domain.Entry{
				{AccountID: "account-456", Direction: domain.DirectionDebit, AmountCents: -1},
				{AccountID: domain.MerchantSettlementAccount, Direction: domain.DirectionCredit, AmountCents: -1},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := domain.EntriesFor(tt.charge); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("EntriesFor() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestBalanced(t *testing.T) {
	tests := []struct {
		name    string
		entries []domain.Entry
		want    bool
	}{
		{name: "empty entries are balanced", entries: nil, want: true},
		{name: "empty non-nil entries are balanced", entries: []domain.Entry{}, want: true},
		{
			name: "matching debit and credit are balanced",
			entries: []domain.Entry{
				{Direction: domain.DirectionDebit, AmountCents: 1250},
				{Direction: domain.DirectionCredit, AmountCents: 1250},
			},
			want: true,
		},
		{
			name: "multiple matching debits and credits are balanced",
			entries: []domain.Entry{
				{Direction: domain.DirectionDebit, AmountCents: 500},
				{Direction: domain.DirectionDebit, AmountCents: 750},
				{Direction: domain.DirectionCredit, AmountCents: 1000},
				{Direction: domain.DirectionCredit, AmountCents: 250},
			},
			want: true,
		},
		{
			name: "debit without matching credit is unbalanced",
			entries: []domain.Entry{
				{Direction: domain.DirectionDebit, AmountCents: 1250},
			},
			want: false,
		},
		{
			name: "credit without matching debit is unbalanced",
			entries: []domain.Entry{
				{Direction: domain.DirectionCredit, AmountCents: 1250},
			},
			want: false,
		},
		{
			name: "one-cent difference is unbalanced",
			entries: []domain.Entry{
				{Direction: domain.DirectionDebit, AmountCents: 1251},
				{Direction: domain.DirectionCredit, AmountCents: 1250},
			},
			want: false,
		},
		{
			name: "negative debit and credit amounts are balanced when equal",
			entries: []domain.Entry{
				{Direction: domain.DirectionDebit, AmountCents: -100},
				{Direction: domain.DirectionCredit, AmountCents: -100},
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := domain.Balanced(tt.entries); got != tt.want {
				t.Errorf("Balanced() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestChargeValidate(t *testing.T) {
	tests := []struct {
		name    string
		charge  domain.Charge
		wantErr error
	}{
		{
			name: "valid charge",
			charge: domain.Charge{
				IdempotencyKey: "request-123",
				AccountID:      "account-123",
				AmountCents:    1250,
			},
		},
		{
			name: "maximum positive amount",
			charge: domain.Charge{
				IdempotencyKey: "request-123",
				AccountID:      "account-123",
				AmountCents:    int64(^uint64(0) >> 1),
			},
		},
		{
			name: "missing idempotency key",
			charge: domain.Charge{
				AccountID:   "account-123",
				AmountCents: 1250,
			},
			wantErr: domain.ErrMissingIdempotencyKey,
		},
		{
			name: "missing account",
			charge: domain.Charge{
				IdempotencyKey: "request-123",
				AmountCents:    1250,
			},
			wantErr: domain.ErrMissingAccount,
		},
		{
			name: "zero amount",
			charge: domain.Charge{
				IdempotencyKey: "request-123",
				AccountID:      "account-123",
			},
			wantErr: domain.ErrInvalidAmount,
		},
		{
			name: "negative amount",
			charge: domain.Charge{
				IdempotencyKey: "request-123",
				AccountID:      "account-123",
				AmountCents:    -1,
			},
			wantErr: domain.ErrInvalidAmount,
		},
		{
			name: "missing idempotency key takes precedence",
			charge: domain.Charge{
				AmountCents: 0,
			},
			wantErr: domain.ErrMissingIdempotencyKey,
		},
		{
			name: "missing account takes precedence over invalid amount",
			charge: domain.Charge{
				IdempotencyKey: "request-123",
				AmountCents:    0,
			},
			wantErr: domain.ErrMissingAccount,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.charge.Validate()
			if tt.wantErr == nil {
				if err != nil {
					t.Fatalf("Validate() error = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("Validate() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}
