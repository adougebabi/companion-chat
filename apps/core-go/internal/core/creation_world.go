package core

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

type initialWorldKey struct{}

// WithInitialWorld carries the Owner's explicit "join this existing world"
// choice into creation admission. The binding is written in the creation
// transaction, so durable persona preparation never waits on a later browser
// step that may fail or be abandoned.
func WithInitialWorld(ctx context.Context, worldID string) context.Context {
	worldID = strings.TrimSpace(worldID)
	if worldID == "" {
		return ctx
	}
	return context.WithValue(ctx, initialWorldKey{}, worldID)
}

func initialWorldFrom(ctx context.Context) string {
	value, _ := ctx.Value(initialWorldKey{}).(string)
	return value
}

// bindInitialWorldTx is idempotent for request-id replays: an existing binding
// (the same world or a later explicit choice) is preserved, never overwritten.
func bindInitialWorldTx(ctx context.Context, tx pgx.Tx, owner, fid string) error {
	world := initialWorldFrom(ctx)
	if world == "" {
		return nil
	}
	var owned bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.life_worlds WHERE id=$1 AND owner_actor_id=$2)`, world, owner).Scan(&owned); err != nil {
		return err
	}
	if !owned {
		return &SurfaceError{Status: 404, Code: "initial_world_not_found", Message: "所选世界不存在或不属于当前主人"}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO public.fluctlight_world_bindings(fluctlight_id,world_id,revision) VALUES($1,$2,1) ON CONFLICT(fluctlight_id) DO NOTHING`, fid, world)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `SELECT public.bump_fluctlight_context_generation_with_source($1,'world_binding','UPDATE',NULL)`, fid)
	return err
}
