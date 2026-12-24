package usecase

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
)

func (a *Authorizer) CreateAccount(ctx context.Context, ownerName, currency string) (AccountEntry, error) {
	ownerName = strings.TrimSpace(ownerName)
	if ownerName == "" || utf8.RuneCountInString(ownerName) > 120 {
		return AccountEntry{}, domain.ErrInvalidAccountName
	}

	currency = strings.ToUpper(strings.TrimSpace(currency))
	if len(currency) != 3 {
		return AccountEntry{}, domain.ErrInvalidCurrency
	}
	for _, character := range currency {
		if character < 'A' || character > 'Z' {
			return AccountEntry{}, domain.ErrInvalidCurrency
		}
	}

	return a.repo.CreateAccount(ctx, ownerName, currency)
}

func (a *Authorizer) Accounts(ctx context.Context, limit int) ([]AccountEntry, error) {
	return a.repo.ListAccounts(ctx, clampLimit(limit))
}
