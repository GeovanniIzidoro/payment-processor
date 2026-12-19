package infra

import (
	"context"

	"github.com/huncoding/payment-processor-course/internal/platform/postgres"
)

// Migrate applies pending migrations at service startup. Embedding the
// SQL files in the binary this the deployed artifact and its
// can never drift apart.
func Migrate(ctx context.Context, dsn string) error {
	return postgres.Migrate(ctx, dsn)
}
