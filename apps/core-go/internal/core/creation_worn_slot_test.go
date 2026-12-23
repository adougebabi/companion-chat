package core

import (
	"errors"
	"testing"
)

func layeredUpperBodyPersona(name string) map[string]any {
	persona := defaultCorePersona("", name)
	appearance := mapValue(mapValue(persona["life_profile"])["appearance"])
	appearance["wardrobe_items"] = []any{
		map[string]any{"category": "衬衫", "slot": "upper_body", "description": "白色棉衬衫", "ownership": "owned", "available": true, "currently_worn": true},
		map[string]any{"category": "外套", "slot": "upper_body", "description": "灰色针织开衫", "ownership": "owned", "available": true, "currently_worn": true},
		map[string]any{"category": "耳饰", "slot": "accessory", "description": "银色耳钉", "ownership": "owned", "available": true, "currently_worn": true},
		map[string]any{"category": "手链", "slot": "accessory", "description": "红绳手链", "ownership": "owned", "available": true, "currently_worn": true},
	}
	persona["life_profile"].(map[string]any)["appearance"] = appearance
	return persona
}

// T-392: a card wearing a shirt under a jacket must not make admission fail
// with an opaque persistence error that the browser can only replay forever.
func TestLayeredWornSlotIsResolvedInAnalysisAndAdmissionWhenJoiningWorld(t *testing.T) {
	ctx, repository := isolatedCoreTestRepository(t)
	owner := "worn-slot-owner"
	for _, sql := range []string{`INSERT INTO public.actors(id,actor_type,status) VALUES($1,'human','active')`, `INSERT INTO public.owner_accounts(human_actor_id,credential_hash,credential_revision) VALUES($1,'h','r')`} {
		if _, err := repository.Pool().Exec(ctx, sql, owner); err != nil {
			t.Fatal(err)
		}
	}
	app := newTestApp(t, repository, nil)
	if _, err := app.AdmitFluctlight(WithInitialDefaultWorld(ctx, true), owner, "first-role", "第一个", "blank_slate", "", nil, nil, nil, "Asia/Shanghai"); err != nil {
		t.Fatal(err)
	}
	var world string
	if err := repository.Pool().QueryRow(ctx, `SELECT world_id FROM public.fluctlight_world_bindings WHERE fluctlight_id='first-role'`).Scan(&world); err != nil {
		t.Fatal(err)
	}

	analysis, err := app.AnalyzeDescription(ctx, owner, jsonString(map[string]any{"core_persona": layeredUpperBodyPersona("苏星洛"), "initial_relationships": []any{}}))
	if err != nil {
		t.Fatal(err)
	}
	items := initialWardrobeItems(mapValue(analysis["core_persona"]))
	if len(items) != 4 || mapValue(items[0])["currently_worn"] != true || mapValue(items[1])["currently_worn"] != false || mapValue(items[2])["currently_worn"] != true || mapValue(items[3])["currently_worn"] != true {
		t.Fatal("analysis did not keep one worn item per body slot (accessories may stack)", items)
	}
	if _, kept := mapValue(mapValue(analysis["extensions"])["recovered_fields"])["core_persona.life_profile.appearance.wardrobe_items[1].currently_worn"]; !kept {
		t.Fatal("the resolved worn flag was not reported for review", analysis["extensions"])
	}
	source := stringValue(analysis["analysis_id"])
	delete(analysis, "analysis_id")
	delete(analysis, "correlation_id")

	// A body reviewed before this fix still carries both worn flags; its replay
	// must now create the character in the joined world.
	unresolved := cloneMap(analysis)
	persona := cloneMap(mapValue(analysis["core_persona"]))
	persona["life_profile"] = layeredUpperBodyPersona("苏星洛")["life_profile"]
	unresolved["core_persona"] = persona
	for attempt := 0; attempt < 2; attempt++ {
		if _, err := app.AdmitFluctlight(WithInitialWorld(ctx, world), owner, "layered-role", "苏星洛", "llm_defined", source, unresolved, nil, nil, "Asia/Shanghai"); err != nil {
			t.Fatal(attempt, err)
		}
	}
	var bound string
	var upper, accessories int
	if err := repository.Pool().QueryRow(ctx, `SELECT (SELECT world_id FROM public.fluctlight_world_bindings WHERE fluctlight_id='layered-role'),
		(SELECT count(*) FROM public.fluctlight_worn_items WHERE fluctlight_id='layered-role' AND slot='upper_body'),
		(SELECT count(*) FROM public.fluctlight_worn_items WHERE fluctlight_id='layered-role' AND slot='accessory')`).Scan(&bound, &upper, &accessories); err != nil {
		t.Fatal(err)
	}
	if bound != world || upper != 1 || accessories != 2 {
		t.Fatal("joined creation did not bind the world or keep one upper-body item worn", bound, upper, accessories)
	}
	var held int
	if err := repository.Pool().QueryRow(ctx, `SELECT count(*) FROM public.fluctlight_wardrobe_items WHERE fluctlight_id='layered-role'`).Scan(&held); err != nil || held != 4 {
		t.Fatal("the unworn layer was dropped from the wardrobe", held, err)
	}
}

func TestInvalidInitialWardrobeIsDeterministicRejection(t *testing.T) {
	var surface *SurfaceError
	err := initialWardrobeAdmissionError(errors.New("initial_wardrobe_item_0_fields_invalid"))
	if !errors.As(err, &surface) || surface.Status != 422 || surface.Code != "initialization_wardrobe_invalid" || surface.Details["retryable"] != false || surface.Details["cause"] != "initial_wardrobe_item_0_fields_invalid" {
		t.Fatal("invalid initial wardrobe is not a deterministic rejection", err)
	}
	other := errors.New("connection reset")
	if initialWardrobeAdmissionError(other) != other {
		t.Fatal("an infrastructure failure was turned into a rejection")
	}
}
