package core

import (
	"context"
	"errors"
	"testing"
)

func seedCreationWorldOwners(t *testing.T, owners ...string) (context.Context, *App, func(string, ...any) error) {
	t.Helper()
	ctx, repository := isolatedCoreTestRepository(t)
	app := &App{DB: repository}
	for _, owner := range owners {
		if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.actors(id,actor_type,status) VALUES($1,'human','active')`, owner); err != nil {
			t.Fatal(err)
		}
		if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.owner_accounts(human_actor_id,credential_hash,credential_revision) VALUES($1,'hash','rev')`, owner); err != nil {
			t.Fatal(err)
		}
	}
	scan := func(sql string, dest ...any) error {
		return repository.Pool().QueryRow(ctx, sql).Scan(dest...)
	}
	return ctx, app, scan
}

// Choosing the daily world must not depend on the browser world step: the
// world is created and bound when admission commits, so a page closed right
// after creation can never leave persona preparation waiting forever.
func TestAdmissionCreatesAndBindsDefaultWorldInsideCreationTransaction(t *testing.T) {
	base, app, scan := seedCreationWorldOwners(t, "daily-owner")
	ctx := WithInitialDefaultWorld(base, true)
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := app.AdmitFluctlight(ctx, "daily-owner", "daily-role", "日常角色", "blank_slate", "", nil, nil, nil, "Asia/Shanghai"); err != nil {
			t.Fatal(attempt, err)
		}
	}
	var world, name string
	if err := scan(`SELECT b.world_id,w.name FROM public.fluctlight_world_bindings b JOIN public.life_worlds w ON w.id=b.world_id WHERE b.fluctlight_id='daily-role'`, &world, &name); err != nil || name != "日常世界" {
		t.Fatal("creation did not bind the daily world", world, name, err)
	}
	var worlds, places, npcs int
	if err := scan(`SELECT (SELECT count(*) FROM public.life_worlds WHERE owner_actor_id='daily-owner'),(SELECT count(*) FROM public.world_places WHERE world_id='`+world+`'),(SELECT count(*) FROM public.world_npcs WHERE world_id='`+world+`')`, &worlds, &places, &npcs); err != nil || worlds != 1 || places == 0 || npcs == 0 {
		t.Fatal("daily world was duplicated on replay or not bootstrapped", worlds, places, npcs, err)
	}
	// Joining remains explicit: once a world exists, a default-world request is
	// rejected before anything is created, so it can be resubmitted with a choice.
	_, err := app.AdmitFluctlight(ctx, "daily-owner", "second-role", "第二个角色", "blank_slate", "", nil, nil, nil, "Asia/Shanghai")
	var surface *SurfaceError
	if !errors.As(err, &surface) || surface.Code != "world_choice_required" || surface.Details["retryable"] != false {
		t.Fatal("default world silently joined or created a second world", err)
	}
	var created bool
	if err := scan(`SELECT EXISTS(SELECT 1 FROM public.fluctlights WHERE id='second-role')`, &created); err != nil || created {
		t.Fatal("rejected default world left a partial character", created, err)
	}
}

// A published world template is applied and selected inside admission, and a
// second creation from the same exact version reuses that Owner world.
func TestAdmissionBindsWorldTemplateInsideCreationTransaction(t *testing.T) {
	ctx, app, scan := seedCreationWorldOwners(t, "template-owner")
	resource, err := app.DispatchOwnerSurface(ctx, "POST", "/internal/studio/resources", nil, "template-owner", map[string]any{"kind": "world", "name": "海边小镇", "body": map[string]any{"background": "潮湿的海风", "description": "一个海边小镇"}, "reason": "Creation template", "idempotency_key": randomID("world_template_")})
	if err != nil {
		t.Fatal(err)
	}
	rid := stringValue(resource["id"])
	pub, err := app.DispatchWorldSurface(ctx, "POST", "/internal/studio/resources/"+rid+"/publish", nil, "template-owner", map[string]any{"expected_revision": 1, "reason": "Creation template", "idempotency_key": randomID("world_template_")})
	if err != nil {
		t.Fatal(err)
	}
	version := stringValue(pub["published_version"])
	templated := WithInitialWorldTemplate(ctx, rid, version)
	for _, fid := range []string{"template-role", "template-role", "template-role-2"} {
		if _, err := app.AdmitFluctlight(templated, "template-owner", fid, "模板角色", "blank_slate", "", nil, nil, nil, "Asia/Shanghai"); err != nil {
			t.Fatal(fid, err)
		}
	}
	var first, second, name, source string
	if err := scan(`SELECT b.world_id,w.name,w.source_resource_id||'@'||w.source_version FROM public.fluctlight_world_bindings b JOIN public.life_worlds w ON w.id=b.world_id WHERE b.fluctlight_id='template-role'`, &first, &name, &source); err != nil || name != "海边小镇" || source != rid+"@"+version {
		t.Fatal("creation did not bind the template world", first, name, source, err)
	}
	if err := scan(`SELECT world_id FROM public.fluctlight_world_bindings WHERE fluctlight_id='template-role-2'`, &second); err != nil || second != first {
		t.Fatal("same template version forked a second world", first, second, err)
	}
	var worlds int
	if err := scan(`SELECT count(*) FROM public.life_worlds WHERE owner_actor_id='template-owner'`, &worlds); err != nil || worlds != 1 {
		t.Fatal("template creation duplicated worlds", worlds, err)
	}
	_, err = app.AdmitFluctlight(WithInitialWorldTemplate(ctx, rid, "missing-version"), "template-owner", "missing-role", "缺失", "blank_slate", "", nil, nil, nil, "Asia/Shanghai")
	var surface *SurfaceError
	if !errors.As(err, &surface) || surface.Code != "initial_world_template_not_found" {
		t.Fatal("unpublished template version was not rejected", err)
	}
	_, err = app.AdmitFluctlight(WithInitialDefaultWorld(WithInitialWorld(ctx, first), true), "template-owner", "double-role", "双选", "blank_slate", "", nil, nil, nil, "Asia/Shanghai")
	if !errors.As(err, &surface) || surface.Code != "initial_world_choice_invalid" {
		t.Fatal("two world choices were accepted", err)
	}
}

// A replay belongs to a committed character. A joined world removed after
// commit must never turn that replay into a "not found" failure, or the
// browser would forget the character and invite a duplicate creation.
func TestAdmissionReplayToleratesJoinedWorldRemovedAfterCommit(t *testing.T) {
	ctx, app, scan := seedCreationWorldOwners(t, "replay-owner")
	if _, err := app.DB.Pool().Exec(ctx, `INSERT INTO public.life_worlds(id,owner_actor_id,timezone,name,background,rules) VALUES('gone-world','replay-owner','Asia/Shanghai','将被移除','','')`); err != nil {
		t.Fatal(err)
	}
	joining := WithInitialWorld(ctx, "gone-world")
	if _, err := app.AdmitFluctlight(joining, "replay-owner", "replay-role", "重放", "blank_slate", "", nil, nil, nil, "Asia/Shanghai"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DB.Pool().Exec(ctx, `DELETE FROM public.fluctlight_world_bindings WHERE fluctlight_id='replay-role'`); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DB.Pool().Exec(ctx, `DELETE FROM public.life_worlds WHERE id='gone-world'`); err != nil {
		t.Fatal(err)
	}
	if _, err := app.AdmitFluctlight(joining, "replay-owner", "replay-role", "重放", "blank_slate", "", nil, nil, nil, "Asia/Shanghai"); err != nil {
		t.Fatal("replay of a committed creation failed", err)
	}
	var exists bool
	if err := scan(`SELECT EXISTS(SELECT 1 FROM public.fluctlights WHERE id='replay-role')`, &exists); err != nil || !exists {
		t.Fatal(exists, err)
	}
}
