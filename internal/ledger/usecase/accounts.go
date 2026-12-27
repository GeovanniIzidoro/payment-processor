package usecase

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/huncoding/payment-processor-course/internal/ledger/domain"
)

func (a *Authorizer) CreateAccount(ctx context.Context, workspaceID, ownerName, currency string) (AccountEntry, error) {
	if workspaceID == "" {
		return AccountEntry{}, domain.ErrMissingWorkspace
	}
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

	return a.repo.CreateAccount(ctx, workspaceID, ownerName, currency)
}

func (a *Authorizer) Accounts(ctx context.Context, workspaceID string, limit int, token string) ([]AccountEntry, string, error) {
	cursor, err := DecodeCursor(token)
	if err != nil {
		return nil, "", err
	}
	limit = clampLimit(limit)
	items, err := a.repo.ListAccounts(ctx, workspaceID, limit+1, cursor)
	if err != nil {
		return nil, "", err
	}
	next, items, err := nextCursor(items, limit, func(item AccountEntry) Cursor { return Cursor{CreatedAt: item.CreatedAt, ID: item.AccountID} })
	return items, next, err
}
