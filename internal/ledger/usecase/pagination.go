package usecase

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrInvalidCursor = errors.New("ledger: invalid pagination cursor")

type Cursor struct {
	CreatedAt time.Time `json:"created_at"`
	ID        string    `json:"id"`
}

func EncodeCursor(cursor Cursor) (string, error) {
	data, err := json.Marshal(cursor)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func DecodeCursor(value string) (*Cursor, error) {
	if value == "" {
		return nil, nil
	}
	data, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, ErrInvalidCursor
	}
	var cursor Cursor
	if err := json.Unmarshal(data, &cursor); err != nil || cursor.CreatedAt.IsZero() || uuid.Validate(cursor.ID) != nil {
		return nil, ErrInvalidCursor
	}
	return &cursor, nil
}

func nextCursor[T any](items []T, limit int, cursorFor func(T) Cursor) (string, []T, error) {
	if len(items) <= limit {
		return "", items, nil
	}
	page := items[:limit]
	token, err := EncodeCursor(cursorFor(page[len(page)-1]))
	if err != nil {
		return "", nil, err
	}
	return token, page, nil
}
