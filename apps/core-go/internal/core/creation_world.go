package core

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

type initialWorldKey struct{}
type initialDefaultWorldKey struct{}
type initialWorldTemplateKey struct{}

type initialWorldTemplate struct{ ResourceID, Version string }

// WithInitialWorld carries the Owner's explicit "join this existing world"
// choice into creation admission. Every creation world choice (join, daily
// default world, published world template) is bound in the creation
// transaction, so durable persona preparation never waits on a later browser
// step that may fail or be abandoned. The browser world step only confirms it.
func WithInitialWorld(ctx context.Context, worldID string) context.Context {
	worldID = strings.TrimSpace(worldID)
	if worldID == "" {
		return ctx
	}
	return context.WithValue(ctx, initialWorldKey{}, worldID)
}

// WithInitialDefaultWorld carries the Owner's explicit "use the daily world"
// choice. The world is created and bound in the creation transaction.
func WithInitialDefaultWorld(ctx context.Context, enabled bool) context.Context {
	if !enabled {
		return ctx
	}
	return context.WithValue(ctx, initialDefaultWorldKey{}, true)
}

// WithInitialWorldTemplate carries the Owner's chosen published world
// resource version. An Owner world already created from that exact version is
// reused; otherwise one is created from the publication. Either is bound in
// the creation transaction.
func WithInitialWorldTemplate(ctx context.Context, resourceID, version string) context.Context {
	resourceID, version = strings.TrimSpace(resourceID), strings.TrimSpace(version)
	if resourceID == "" || version == "" {
		return ctx
	}
	return context.WithValue(ctx, initialWorldTemplateKey{}, initialWorldTemplate{ResourceID: resourceID, Version: version})
}

func initialWorldFrom(ctx context.Context) string {
	value, _ := ctx.Value(initialWorldKey{}).(string)
	return value
}

func initialDefaultWorldFrom(ctx context.Context) bool {
	value, _ := ctx.Value(initialDefaultWorldKey{}).(bool)
	return value
}

func initialWorldTemplateFrom(ctx context.Context) (initialWorldTemplate, bool) {
	value, ok := ctx.Value(initialWorldTemplateKey{}).(initialWorldTemplate)
	return value, ok
}

// Only one world choice can accompany a creation request.
func initialWorldChoiceCount(ctx context.Context) int {
	count := 0
	if initialWorldFrom(ctx) != "" {
		count++
	}
	if initialDefaultWorldFrom(ctx) {
		count++
	}
	if _, ok := initialWorldTemplateFrom(ctx); ok {
		count++
	}
	return count
}

// bindInitialWorldTx is idempotent for request-id replays: an existing binding
// (the same world or a later explicit choice) is preserved, never overwritten.
// A replay belongs to an already committed character, so a choice that has
// since become unavailable never turns that replay into a failure; the browser
// world step reports it instead.
func (a *App) bindInitialWorldTx(ctx context.Context, tx pgx.Tx, owner, fid string, replay bool) error {
	if initialWorldChoiceCount(ctx) == 0 {
		return nil
	}
	if initialWorldChoiceCount(ctx) > 1 {
		return &SurfaceError{Status: 422, Code: "initial_world_choice_invalid", Message: "创建时只能选择一种生活世界", Details: map[string]any{"retryable": false}}
	}
	var bound bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.fluctlight_world_bindings WHERE fluctlight_id=$1)`, fid).Scan(&bound); err != nil || bound {
		return err
	}
	if world := initialWorldFrom(ctx); world != "" {
		var owned bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.life_worlds WHERE id=$1 AND owner_actor_id=$2)`, world, owner).Scan(&owned); err != nil {
			return err
		}
		if !owned {
			if replay {
				return nil
			}
			return &SurfaceError{Status: 404, Code: "initial_world_not_found", Message: "所选世界不存在或不属于当前主人", Details: map[string]any{"retryable": false}}
		}
		return insertInitialWorldBindingTx(ctx, tx, fid, world)
	}
	if replay {
		// The original admission bound (or rejected) its new world atomically.
		return nil
	}
	if err := lockOwnerWorldMutationTx(ctx, tx, owner); err != nil {
		return err
	}
	if initialDefaultWorldFrom(ctx) {
		return a.createInitialDefaultWorldTx(ctx, tx, fid)
	}
	template, _ := initialWorldTemplateFrom(ctx)
	return a.createInitialTemplateWorldTx(ctx, tx, owner, fid, template)
}

func insertInitialWorldBindingTx(ctx context.Context, tx pgx.Tx, fid, world string) error {
	tag, err := tx.Exec(ctx, `INSERT INTO public.fluctlight_world_bindings(fluctlight_id,world_id,revision) VALUES($1,$2,1) ON CONFLICT(fluctlight_id) DO NOTHING`, fid, world)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	_, err = tx.Exec(ctx, `SELECT public.bump_fluctlight_context_generation_with_source($1,'world_binding','UPDATE',NULL)`, fid)
	return err
}

// The daily world matches the browser's explicit default-world command. It
// still never silently replaces joining: an Owner who already has a world must
// choose one explicitly, and nothing is created in that case.
func (a *App) createInitialDefaultWorldTx(ctx context.Context, tx pgx.Tx, fid string) error {
	ctx = context.WithValue(ctx, worldMutationActorKey{}, fid)
	_, err := a.writeWorldTx(ctx, tx, fid, map[string]any{"creation_preset": "daily", "expected_revision": 0, "name": "日常世界", "background": "日常生活，包含居所、商店和公共空间，以及独立的社区居民。"})
	var surface *SurfaceError
	if errors.As(err, &surface) && surface.Code == "world_choice_required" {
		return &SurfaceError{Status: 409, Code: "world_choice_required", Message: surface.Message, Details: map[string]any{"retryable": false}}
	}
	if err != nil {
		return err
	}
	var bound bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.fluctlight_world_bindings WHERE fluctlight_id=$1)`, fid).Scan(&bound); err != nil {
		return err
	}
	if !bound {
		return errors.New("initial default world was not bound")
	}
	_, err = tx.Exec(ctx, `SELECT public.bump_fluctlight_context_generation_with_source($1,'world_binding','UPDATE',NULL)`, fid)
	return err
}

// This mirrors Studio apply for a brand-new world followed by select, which is
// exactly what the browser world step would otherwise do after admission.
func (a *App) createInitialTemplateWorldTx(ctx context.Context, tx pgx.Tx, owner, fid string, template initialWorldTemplate) error {
	ctx = context.WithValue(ctx, worldMutationActorKey{}, fid)
	unavailable := func() error {
		return &SurfaceError{Status: 404, Code: "initial_world_template_not_found", Message: "所选世界底稿不存在、未发布或已停用", Details: map[string]any{"retryable": false}}
	}
	source, found, err := (postgresSurfaceTx{tx}).Get(ctx, owner, template.ResourceID)
	if err != nil {
		return err
	}
	if !found || source.Kind != "studio_resource" || activeStudioResource(source.Status) != nil {
		return unavailable()
	}
	publication, err := readWorldPublication(ctx, tx, owner, template.ResourceID, template.Version)
	var surface *SurfaceError
	if errors.As(err, &surface) && surface.Code == "resource_not_published" {
		return unavailable()
	}
	if err != nil {
		return err
	}
	if publication.Kind != "world" {
		return unavailable()
	}
	if containsPermanentHarm(publication.Body) {
		return harmError()
	}
	var world string
	err = tx.QueryRow(ctx, `SELECT id FROM public.life_worlds WHERE owner_actor_id=$1 AND source_resource_id=$2 AND source_version=$3 ORDER BY created_at,id LIMIT 1`, owner, publication.ID, publication.Version).Scan(&world)
	if errors.Is(err, pgx.ErrNoRows) {
		values := map[string]any{"name": publication.Name, "catalog_create": true, "expected_revision": 0}
		for _, key := range []string{"background", "rules", "description"} {
			values[key] = stringValue(publication.Body[key])
		}
		for _, key := range []string{"framework", "flavor", "item_pool"} {
			if value, ok := publication.Body[key]; ok {
				values[key] = value
			}
		}
		result, createErr := a.createCatalogWorldTx(ctx, tx, fid, values)
		if createErr != nil {
			return createErr
		}
		world = stringValue(result["id"])
		if _, err := tx.Exec(ctx, `UPDATE public.life_worlds SET source_resource_id=$2,source_version=$3 WHERE id=$1`, world, publication.ID, publication.Version); err != nil {
			return err
		}
		if values["framework"] != nil {
			if _, err := a.materializeWorldFrameworkTx(ctx, tx, fid, world, publication); err != nil {
				return err
			}
		}
	} else if err != nil {
		return err
	}
	return insertInitialWorldBindingTx(ctx, tx, fid, world)
}
