package migrations

import (
	"errors"
	"testing"
)

func TestVerifyHeadIsReadOnlyAndRequiresExactlyTheBuildHead(t *testing.T) {
	ctx, pool := isolatedMigrationPool(t)
	expect := func(reason HeadReason) {
		t.Helper()
		var head *HeadError
		if err := VerifyHead(ctx, pool); !errors.As(err, &head) || head.Reason != reason || head.Expected != Head {
			t.Fatalf("VerifyHead = %v, want reason %s", err, reason)
		}
	}
	expect(HeadNotMigrated)
	var ledger bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.alembic_version') IS NOT NULL`).Scan(&ledger); err != nil || ledger {
		t.Fatalf("VerifyHead must not create the ledger: exists=%v err=%v", ledger, err)
	}
	if err := New(pool).Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if err := VerifyHead(ctx, pool); err != nil {
		t.Fatalf("migrated database: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.alembic_version SET version_num=$1`, SystemOneNamingPreviousHead); err != nil {
		t.Fatal(err)
	}
	expect(HeadMismatch)
	var current string
	if err := pool.QueryRow(ctx, `SELECT version_num FROM public.alembic_version`).Scan(&current); err != nil || current != SystemOneNamingPreviousHead {
		t.Fatalf("VerifyHead must not migrate: head=%q err=%v", current, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE public.alembic_version SET version_num=$1`, Head+" "); err != nil {
		t.Fatal(err)
	}
	expect(HeadNonCanonical)
	if _, err := pool.Exec(ctx, `UPDATE public.alembic_version SET version_num=$1`, Head); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO public.alembic_version VALUES ($1)`, SystemOneNamingPreviousHead); err != nil {
		t.Fatal(err)
	}
	expect(HeadMultiple)
	if _, err := pool.Exec(ctx, `DELETE FROM public.alembic_version`); err != nil {
		t.Fatal(err)
	}
	expect(HeadNotMigrated)
}
