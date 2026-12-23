package migrations

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// HeadReason classifies why the database schema does not match this build.
type HeadReason string

const (
	HeadNotMigrated  HeadReason = "schema_not_migrated"
	HeadMultiple     HeadReason = "schema_multiple_heads"
	HeadNonCanonical HeadReason = "schema_head_not_canonical"
	HeadMismatch     HeadReason = "schema_head_mismatch"
)

// HeadError reports a database whose migration ledger is not exactly Head.
type HeadError struct {
	Reason   HeadReason
	Current  string
	Expected string
}

func (e *HeadError) Error() string {
	switch e.Reason {
	case HeadNotMigrated:
		return fmt.Sprintf("database schema is not migrated (no migration ledger head); run cmd/migrate to install %s before starting API/Worker", e.Expected)
	case HeadMultiple:
		return "database migration ledger contains multiple heads; repair the ledger explicitly before starting API/Worker"
	case HeadNonCanonical:
		return fmt.Sprintf("database migration ledger head %q is not canonical; repair the ledger explicitly before starting API/Worker", e.Current)
	default:
		return fmt.Sprintf("database schema head %q does not match this build's head %s; run cmd/migrate for this build (or deploy the build matching the database) before starting API/Worker", e.Current, e.Expected)
	}
}

// Querier is the read access VerifyHead needs (a pool, connection or transaction).
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// VerifyHead checks, read-only, that the single ledger row equals Head. It
// never applies or repairs migrations: API and Worker only refuse to run.
func VerifyHead(ctx context.Context, db Querier) error {
	rows, err := db.Query(ctx, `SELECT version_num FROM public.alembic_version`)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42P01" {
			return &HeadError{Reason: HeadNotMigrated, Expected: Head}
		}
		return fmt.Errorf("read migration ledger: %w", err)
	}
	revisions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42P01" {
			return &HeadError{Reason: HeadNotMigrated, Expected: Head}
		}
		return fmt.Errorf("read migration ledger: %w", err)
	}
	switch {
	case len(revisions) == 0:
		return &HeadError{Reason: HeadNotMigrated, Expected: Head}
	case len(revisions) > 1:
		return &HeadError{Reason: HeadMultiple, Current: strings.Join(revisions, ","), Expected: Head}
	case strings.TrimSpace(revisions[0]) != revisions[0]:
		return &HeadError{Reason: HeadNonCanonical, Current: revisions[0], Expected: Head}
	case revisions[0] != Head:
		return &HeadError{Reason: HeadMismatch, Current: revisions[0], Expected: Head}
	}
	return nil
}
