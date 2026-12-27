package infra

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresInbox records durable consumer progress so Kafka redelivery and
// explicit replay do not run an investigation twice.
type PostgresInbox struct{ pool *pgxpool.Pool }

func NewPostgresInbox(pool *pgxpool.Pool) *PostgresInbox { return &PostgresInbox{pool: pool} }

func (i *PostgresInbox) Claim(ctx context.Context, eventID string) (inboxClaim, string, error) {
	claimToken := uuid.NewString()
	var claimed bool
	err := i.pool.QueryRow(ctx, `
		INSERT INTO consumer_inbox (consumer_name, event_id, state, claim_until, claim_token)
		VALUES ('investigator', $1, 'processing', now() + interval '10 minutes', $2)
		ON CONFLICT (consumer_name, event_id) DO UPDATE
		SET state = 'processing', claim_until = now() + interval '10 minutes',
		    claim_token = EXCLUDED.claim_token,
		    attempts = consumer_inbox.attempts + 1, updated_at = now()
		WHERE consumer_inbox.state = 'processing' AND consumer_inbox.claim_until < now()
		RETURNING true`, eventID, claimToken).Scan(&claimed)
	if err == nil && claimed {
		return inboxAcquired, claimToken, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return inboxBusy, "", fmt.Errorf("claim inbox event: %w", err)
	}
	var state string
	if err := i.pool.QueryRow(ctx, `SELECT state FROM consumer_inbox WHERE consumer_name='investigator' AND event_id=$1`, eventID).Scan(&state); err != nil {
		return inboxBusy, "", fmt.Errorf("inspect inbox event: %w", err)
	}
	if state == "completed" || state == "dead_lettered" {
		return inboxCompleted, "", nil
	}
	return inboxBusy, "", nil
}

func (i *PostgresInbox) Finish(ctx context.Context, eventID, claimToken, state string) error {
	if state != "completed" && state != "dead_lettered" {
		return fmt.Errorf("invalid inbox terminal state %q", state)
	}
	tag, err := i.pool.Exec(ctx, `UPDATE consumer_inbox SET state=$3, claim_until=NULL, claim_token=NULL, updated_at=now() WHERE consumer_name='investigator' AND event_id=$1 AND claim_token=$2 AND state='processing'`, eventID, claimToken, state)
	if err != nil {
		return fmt.Errorf("finish inbox event: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("finish inbox event: claim is missing or expired")
	}
	return nil
}

func (i *PostgresInbox) Release(ctx context.Context, eventID, claimToken string) error {
	_, err := i.pool.Exec(ctx, `UPDATE consumer_inbox SET claim_until=now(), claim_token=NULL, updated_at=now() WHERE consumer_name='investigator' AND event_id=$1 AND claim_token=$2 AND state='processing'`, eventID, claimToken)
	if err != nil {
		return fmt.Errorf("release inbox event: %w", err)
	}
	return nil
}
