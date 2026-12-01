package core

import (
	"errors"
	"testing"
)

// A kept world with no remaining character must be joinable at creation, and
// the binding must exist as soon as admission commits so persona preparation
// is dispatchable without any later browser step.
func TestAdmissionJoinsKeptOwnerWorldInsideCreationTransaction(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	app := &App{DB: repository}
	for _, owner := range []string{"join-owner", "other-owner"} {
		if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.actors(id,actor_type,status) VALUES($1,'human','active')`, owner); err != nil {
			t.Fatal(err)
		}
		if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.owner_accounts(human_actor_id,credential_hash,credential_revision) VALUES($1,'hash','rev')`, owner); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.life_worlds(id,owner_actor_id,timezone,name,background,rules) VALUES('kept-world','join-owner','Asia/Shanghai','保留的城市','','')`); err != nil {
		t.Fatal(err)
	}
	directory, err := app.OwnerWorlds(ctx, "join-owner")
	if err != nil || len(arrayValue(directory["items"])) != 1 || len(arrayValue(mapValue(arrayValue(directory["items"])[0])["members"])) != 0 {
		t.Fatal("kept world without members is not listed", directory, err)
	}
	joining := WithInitialWorld(ctx, "kept-world")
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := app.AdmitFluctlight(joining, "join-owner", "joining-role", "新角色", "blank_slate", "", nil, nil, nil, "Asia/Shanghai"); err != nil {
			t.Fatal(attempt, err)
		}
	}
	var world string
	if err := repository.Pool().QueryRow(ctx, `SELECT world_id FROM public.fluctlight_world_bindings WHERE fluctlight_id='joining-role'`).Scan(&world); err != nil || world != "kept-world" {
		t.Fatal("creation did not bind the chosen world", world, err)
	}
	var intents int
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.platform_workflow_intents WHERE intent_type='persona.compile' AND payload->>'fluctlight_id'='joining-role'`).Scan(&intents); err != nil || intents != 1 {
		t.Fatal("replay duplicated persona preparation", intents, err)
	}
	// A later explicit choice is never overwritten by a replayed creation.
	if _, err := repository.Pool().Exec(ctx, `INSERT INTO public.life_worlds(id,owner_actor_id,timezone,name,background,rules) VALUES('later-world','join-owner','Asia/Shanghai','另一个世界','','')`); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Pool().Exec(ctx, `UPDATE public.fluctlight_world_bindings SET world_id='later-world',revision=revision+1 WHERE fluctlight_id='joining-role'`); err != nil {
		t.Fatal(err)
	}
	if _, err := app.AdmitFluctlight(joining, "join-owner", "joining-role", "新角色", "blank_slate", "", nil, nil, nil, "Asia/Shanghai"); err != nil {
		t.Fatal(err)
	}
	if err := repository.Pool().QueryRow(ctx, `SELECT world_id FROM public.fluctlight_world_bindings WHERE fluctlight_id='joining-role'`).Scan(&world); err != nil || world != "later-world" {
		t.Fatal("replay overwrote a later world choice", world, err)
	}
	// Another Owner's world can never be joined, and nothing is created.
	_, err = app.AdmitFluctlight(WithInitialWorld(ctx, "kept-world"), "other-owner", "foreign-role", "外来者", "blank_slate", "", nil, nil, nil, "Asia/Shanghai")
	var surface *SurfaceError
	if !errors.As(err, &surface) || surface.Code != "initial_world_not_found" {
		t.Fatal("foreign world join was not rejected", err)
	}
	var created bool
	if err := repository.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.fluctlights WHERE id='foreign-role')`).Scan(&created); err != nil || created {
		t.Fatal("rejected join left a partial character", created, err)
	}
	view, err := app.OwnerWorld(ctx, "join-owner", "kept-world")
	if err != nil || mapValue(view["world"])["name"] != "保留的城市" {
		t.Fatal(view, err)
	}
	if _, err := app.OwnerWorld(ctx, "other-owner", "kept-world"); !errors.Is(err, ErrNotFound) {
		t.Fatal("another Owner read a foreign world", err)
	}
}
