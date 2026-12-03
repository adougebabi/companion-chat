package core

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeChestCupAndAdapter(t *testing.T) {
	for _, test := range []struct {
		input  string
		cup    string
		weight float64
	}{
		{input: " a ", cup: "A", weight: -5},
		{input: "B", cup: "B", weight: -3},
		{input: "c", cup: "C", weight: -1},
		{input: "D", cup: "D", weight: 1},
	} {
		cup, err := NormalizeChestCup(test.input)
		if err != nil || cup != test.cup {
			t.Fatalf("NormalizeChestCup(%q) = %q, %v", test.input, cup, err)
		}
		weight, version, err := chestCupToLoRAWeight(test.input)
		if err != nil || weight != test.weight || version != visualIdentityAdapterVersion {
			t.Fatalf("chestCupToLoRAWeight(%q) = %v, %q, %v", test.input, weight, version, err)
		}
	}
	for _, input := range []string{"", "AA", "E", "unknown"} {
		if _, _, err := chestCupToLoRAWeight(input); err == nil {
			t.Fatalf("chestCupToLoRAWeight(%q) accepted unsupported value", input)
		}
	}
}

func TestChestRendererConstraintsPreserveSemanticAndResolvedValues(t *testing.T) {
	constraints, err := chestRendererConstraints(map[string]any{"appearance": map[string]any{"chest_cup": "B"}})
	if err != nil {
		t.Fatal(err)
	}
	if constraints["chest_cup"] != "B" || constraints["chest_lora_weight"] != float64(-3) {
		t.Fatalf("constraints = %#v", constraints)
	}
	if _, err := chestRendererConstraints(map[string]any{"appearance": map[string]any{"chest_cup": "E"}}); err == nil {
		t.Fatal("unsupported cup should fail")
	}
}

func TestRendererConstraintsReadIdentityAppearanceAndHandleMale(t *testing.T) {
	constraints, err := rendererConstraintsForCorePersona(map[string]any{
		"identity":     map[string]any{"gender": "female", "appearance": map[string]any{"bust": "B cup"}},
		"life_profile": map[string]any{"appearance": map[string]any{}},
	})
	if err != nil || constraints["chest_cup"] != "B" || constraints["chest_lora_weight"] != float64(-3) {
		t.Fatalf("identity appearance constraints = %#v, %v", constraints, err)
	}
	male, err := rendererConstraintsForCorePersona(map[string]any{
		"identity":     map[string]any{"gender": "男"},
		"life_profile": map[string]any{"appearance": map[string]any{"chest_cup": "B"}},
	})
	if err != nil || male["chest_cup"] != "not_applicable" || male["chest_lora_weight"] != float64(0) || male["chest_lora_applicable"] != false {
		t.Fatalf("male constraints = %#v, %v", male, err)
	}
	bodyType, err := rendererConstraintsForCorePersona(map[string]any{
		"identity":     map[string]any{"gender": "female", "body_type": "A cup"},
		"life_profile": map[string]any{"appearance": map[string]any{}},
	})
	if err != nil || bodyType["chest_cup"] != "A" || bodyType["chest_lora_weight"] != float64(-5) {
		t.Fatalf("body_type constraints = %#v, %v", bodyType, err)
	}
	chest, err := rendererConstraintsForCorePersona(map[string]any{
		"identity":     map[string]any{"gender": "female", "chest": "A cup"},
		"life_profile": map[string]any{"appearance": map[string]any{}},
	})
	if err != nil || chest["chest_cup"] != "A" || chest["chest_lora_weight"] != float64(-5) {
		t.Fatalf("chest constraints = %#v, %v", chest, err)
	}
}

func TestNormalizeVisualIdentityFoundationUsesCanonicalAppearancePath(t *testing.T) {
	persona := map[string]any{
		"identity": map[string]any{
			"gender":     "女性",
			"appearance": map[string]any{"chest": "A cup"},
		},
		"life_profile": map[string]any{
			"physical_traits": map[string]any{"bust_size": "B cup"},
		},
	}
	normalizeVisualIdentityFoundation(persona)
	appearance := mapValue(mapValue(persona["life_profile"])["appearance"])
	if appearance["chest_cup"] != "B" {
		t.Fatalf("canonical chest_cup = %#v", appearance["chest_cup"])
	}
	constraints, err := rendererConstraintsForCorePersona(persona)
	if err != nil || constraints["chest_cup"] != "B" || constraints["chest_lora_weight"] != float64(-3) {
		t.Fatalf("canonical renderer constraints = %#v, %v", constraints, err)
	}
}

func TestNormalizeVisualIdentityFoundationNormalizesCanonicalDecoratedCup(t *testing.T) {
	persona := map[string]any{
		"identity":     map[string]any{"gender": "female"},
		"life_profile": map[string]any{"appearance": map[string]any{"chest_cup": "A cup"}},
	}
	normalizeVisualIdentityFoundation(persona)
	if got := mapValue(mapValue(persona["life_profile"])["appearance"])["chest_cup"]; got != "A" {
		t.Fatalf("normalized canonical chest_cup = %#v", got)
	}
}

func TestRendererConstraintsPreferCanonicalAppearanceOverLegacyAliases(t *testing.T) {
	constraints, err := rendererConstraintsForCorePersona(map[string]any{
		"identity": map[string]any{
			"gender":     "female",
			"appearance": map[string]any{"chest": "A cup"},
		},
		"life_profile": map[string]any{
			"appearance":      map[string]any{"chest_cup": "B"},
			"physical_traits": map[string]any{"bust_size": "C cup"},
		},
	})
	if err != nil || constraints["chest_cup"] != "B" || constraints["chest_lora_weight"] != float64(-3) {
		t.Fatalf("canonical precedence constraints = %#v, %v", constraints, err)
	}
}

func TestInitializationSchemaDeclaresCanonicalChestCupPath(t *testing.T) {
	schema := initializationResponseSchema()
	corePersona := mapValue(mapValue(schema["properties"])["core_persona"])
	lifeProfile := mapValue(mapValue(corePersona["properties"])["life_profile"])
	appearance := mapValue(mapValue(lifeProfile["properties"])["appearance"])
	chestCup := mapValue(mapValue(appearance["properties"])["chest_cup"])
	if chestCup["type"] != "string" || len(arrayValue(chestCup["enum"])) != 4 {
		t.Fatalf("canonical chest_cup schema = %#v", chestCup)
	}
}

func TestInitializationSchemaAllowsSparsePersonalityProfile(t *testing.T) {
	schema := initializationResponseSchema()
	rootRequired := arrayValue(schema["required"])
	if len(rootRequired) != 1 || stringValue(rootRequired[0]) != "core_persona" {
		t.Fatalf("initialization root should require only core_persona: %#v", rootRequired)
	}
	corePersona := mapValue(mapValue(schema["properties"])["core_persona"])
	system := mapValue(mapValue(corePersona["properties"])["personality_system"])
	profiles := mapValue(mapValue(system["properties"])["profiles"])
	profile := mapValue(profiles["items"])
	required := arrayValue(profile["required"])
	if len(required) != 1 || stringValue(required[0]) != "id" {
		t.Fatalf("personality profile should require only stable id: %#v", required)
	}
	if profile["additionalProperties"] != false {
		t.Fatalf("personality profile must reserve unknown fields under extensions: %#v", profile)
	}
}

func TestVisualIdentityStageOrder(t *testing.T) {
	if visualIdentityStageOrder(visualIdentityStageSeedReady) >= visualIdentityStageOrder(visualIdentityStageImageRequested) {
		t.Fatal("seed_ready must sort before image_requested")
	}
	if visualIdentityStageOrder(visualIdentityStageVisionReady) >= visualIdentityStageOrder(visualIdentityStagePatchRequested) {
		t.Fatal("vision_ready must sort before patch_requested")
	}
}

func TestVisualIdentityJSONEmptyTreatsDatabaseDefaultAsEmpty(t *testing.T) {
	for _, raw := range []string{"", "{}", " {} ", "null"} {
		if !visualIdentityJSONEmpty([]byte(raw)) {
			t.Fatalf("visualIdentityJSONEmpty(%q) = false", raw)
		}
	}
	if visualIdentityJSONEmpty([]byte(`{"summary":"ok"}`)) {
		t.Fatal("non-empty vision result was treated as empty")
	}
}

func TestVisualIdentityProviderPendingRecognizesCurrentGenericBinding(t *testing.T) {
	for _, message := range []string{
		"provider role generic_llm unavailable: no rows in result set",
		"provider role visual_identity_vision unavailable: no rows in result set",
	} {
		if !visualIdentityProviderPending(errors.New(message)) {
			t.Fatalf("provider pending error was not recognized: %s", message)
		}
	}
	if visualIdentityProviderPending(errors.New("provider request failed: timeout")) {
		t.Fatal("runtime Provider failure was incorrectly downgraded to configuration pending")
	}
}

func TestVisualIdentityAgentCheckpointIdentityIsStableAndAdvancesWithDurableState(t *testing.T) {
	generate := visualIdentityAgentState{SessionID: "session-1", Attempt: 1, ActionRequired: visualIdentityGenerateCandidateCapabilityName}
	if first, replay := visualIdentityAgentCheckpointOperationID(generate), visualIdentityAgentCheckpointOperationID(generate); first == "" || first != replay {
		t.Fatalf("same durable checkpoint is not stable: first=%q replay=%q", first, replay)
	}
	if got := visualIdentityAgentCheckpointOperationID(generate); !strings.Contains(got, ":"+visualIdentityAgentProtocolVersion+":") || got == "visual_identity_agent:session-1:attempt-1:"+visualIdentityGenerateCandidateCapabilityName {
		t.Fatalf("checkpoint does not provide deterministic protocol recovery from the legacy identity: %q", got)
	}
	review := generate
	review.ActionRequired = visualIdentityCommitReviewCapabilityName
	if visualIdentityAgentCheckpointOperationID(review) == visualIdentityAgentCheckpointOperationID(generate) {
		t.Fatal("candidate-ready review checkpoint reused the generation run identity")
	}
	nextAttempt := generate
	nextAttempt.Attempt = 2
	if visualIdentityAgentCheckpointOperationID(nextAttempt) == visualIdentityAgentCheckpointOperationID(generate) {
		t.Fatal("regenerated attempt reused the prior attempt run identity")
	}
	finalize := review
	finalize.ActionRequired = visualIdentityFinalizeCapabilityName
	if visualIdentityAgentCheckpointOperationID(finalize) == visualIdentityAgentCheckpointOperationID(review) {
		t.Fatal("character-sheet-ready checkpoint reused the review run identity")
	}
}

func TestVisualIdentityStageCatalogExposesOnlyExpectedCanonicalTool(t *testing.T) {
	app := &App{}
	registry := app.capabilityRegistry()
	full := capabilityCatalog(registry, CapabilitySurfaceVisualIdentity)
	if len(full) != 3 {
		t.Fatalf("canonical Visual Identity catalog size=%d", len(full))
	}
	for _, action := range []string{
		visualIdentityGenerateCandidateCapabilityName,
		visualIdentityCommitReviewCapabilityName,
		visualIdentityFinalizeCapabilityName,
	} {
		stage := visualIdentityStageDefinitions(full, action)
		if len(stage) != 1 || stage[0].Name != action {
			t.Fatalf("stage catalog for %q = %#v", action, stage)
		}
		if err := validateADKCapabilityDefinitions(app, stage, CapabilitySurfaceVisualIdentity); err != nil {
			t.Fatalf("stage %q is not the registered canonical tool: %v", action, err)
		}
	}
	if stage := visualIdentityStageDefinitions(full, "system_one.decide"); len(stage) != 0 {
		t.Fatalf("foreign Tool entered Visual Identity stage catalog: %#v", stage)
	}
}

func TestVisualIdentityAggregateRepairSQLUsesNullSafeBusinessFieldGuard(t *testing.T) {
	source := string(readSourceFile(t, "visual_identity.go"))
	ensure := sourceBetween(t, source, "func (a *App) ensureVisualIdentityInitializationTx", "func appendVisualIdentityTimelineTx")
	refresh := sourceBetween(t, source, "func (a *App) refreshVisualIdentityRendererConstraints", "func (a *App) promoteVisualIdentityCanonical")
	for name, body := range map[string]string{"ensure": ensure, "refresh": refresh} {
		if !strings.Contains(body, "(status,identity_snapshot,renderer_constraints,adapter_version) IS DISTINCT FROM") {
			t.Fatalf("%s aggregate repair lacks a NULL-safe business-field no-op guard", name)
		}
	}
}

func TestEnforceVisualIdentityPromptRequiresThreePanelLayout(t *testing.T) {
	prompt := enforceVisualIdentityTurnaroundPrompt("character description", "seed")
	for _, required := range []string{"角色设定卡", "character description", "正面/侧面/背面三视图", "六种不同表情", "禁止生成任何文字", "非动漫、非Q版"} {
		if !strings.Contains(prompt, required) {
			t.Fatalf("three-panel prompt missing %q: %q", required, prompt)
		}
	}
	conceptPrompt := visualIdentityPromptFromConcept(map[string]any{
		"purpose":         "visual_identity",
		"visual_identity": map[string]any{"identity_snapshot": map[string]any{"identity": map[string]any{"visible_text": "一位20岁女性"}}},
	})
	if !strings.Contains(conceptPrompt, "一位20岁女性") || !strings.Contains(conceptPrompt, "正面/侧面/背面三视图") || strings.Contains(conceptPrompt, "校服") || strings.Contains(conceptPrompt, "BASIC INFORMATION｜") || !strings.Contains(conceptPrompt, "禁止生成任何文字") {
		t.Fatalf("concept prompt = %q", conceptPrompt)
	}
	if got := enforceVisualIdentityTurnaroundPrompt("front view", "review"); got != "front view" {
		t.Fatalf("review prompt should not receive seed layout constraint: %s", got)
	}
}

func TestVisualIdentityAvatarUsesDedicatedCreativePrompt(t *testing.T) {
	snapshot := map[string]any{
		"identity":           map[string]any{"name": "测试姓名", "age": 29, "appearance": map[string]any{"description": "深棕色短发，琥珀色眼睛"}},
		"owner_visual_brief": map[string]any{"appearance": "柔和自然光"},
		"previous_review":    map[string]any{"feedback": "补齐三视图"},
	}
	concept := map[string]any{"purpose": "visual_identity", "stage": "seed", "visual_identity": map[string]any{"identity_snapshot": snapshot}}
	seed := visualIdentityPromptFromConcept(concept)
	concept["stage"] = "character_sheet"
	concept["visual_identity"] = snapshot
	sheet := visualIdentityPromptFromConcept(concept)
	if seed != sheet || !strings.Contains(seed, "正面/侧面/背面三视图") {
		t.Fatalf("reference and sheet must retain the shared card prompt: seed=%q sheet=%q", seed, sheet)
	}
	concept["stage"] = "avatar"
	if avatar := visualIdentityPromptFromConcept(concept); avatar != "" {
		t.Fatalf("card template must not be applied to an avatar: %s", avatar)
	}
	avatar := jsonString(avatarPromptMessages(mediaIntent{}, concept))
	for _, required := range []string{"主体由你自主决定", "如果头像包含本人", "正方形", "深棕色短发", "琥珀色眼睛", "柔和自然光", "英文AI绘画提示词"} {
		if !strings.Contains(avatar, required) {
			t.Fatalf("avatar design request missing %q: %s", required, avatar)
		}
	}
}

func TestVisualIdentityCardPromptUsesFrozenNewOrLegacyAspectRatio(t *testing.T) {
	newDimensions, err := imageDimensions("2:3")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name       string
		dimensions map[string]any
		want       string
	}{
		{"new", newDimensions, "2:3"},
		{"legacy frozen", legacyImageDimensions("3:4"), "3:4"},
		{"legacy without dimensions", nil, "3:4"},
	} {
		for _, stage := range []string{"seed", "character_sheet"} {
			t.Run(test.name+"/"+stage, func(t *testing.T) {
				concept := map[string]any{"stage": stage, "visual_identity": map[string]any{"identity_snapshot": map[string]any{"identity": map[string]any{"appearance": "黑色短发"}}}}
				if test.dimensions != nil {
					concept["image_dimensions"] = test.dimensions
				}
				if prompt := visualIdentityPromptFromConcept(concept); !strings.Contains(prompt, test.want+" 竖图") {
					t.Fatalf("card prompt did not use its frozen ratio: %s", prompt)
				}
			})
		}
	}
	for _, instruction := range []string{visualIdentityAgentInstruction, visualIdentityVisionTaskInstruction, visualIdentityPatchTaskInstruction} {
		if !strings.Contains(instruction, "2:3") || !strings.Contains(instruction, "3:4") {
			t.Fatalf("visual review does not allow both new and legacy card ratios: %s", instruction)
		}
	}
}

func TestVisualIdentityPromptUsesAppearanceWithoutNameOrAge(t *testing.T) {
	// Case 1: Chinese persona like Yaoguang with narrative appearance description
	concept := map[string]any{
		"purpose": "visual_identity",
		"visual_identity": map[string]any{
			"identity_snapshot": map[string]any{
				"identity": map[string]any{
					"name":   "摇光",
					"gender": "女性",
					"age":    22,
				},
				"life_profile": map[string]any{
					"appearance": map[string]any{
						"description":              "乌黑微卷的长发，眉目清秀，气质高冷清冽，身材高挑修长",
						"daily_outfit_preferences": []any{"深色长款风衣", "白色衬衫"},
						"chest_cup":                "B",
					},
				},
			},
		},
	}
	prompt := visualIdentityPromptFromConcept(concept)
	for _, expected := range []string{"角色设定卡", "女性", "乌黑微卷的长发", "深色长款风衣", "B"} {
		if !strings.Contains(prompt, expected) {
			t.Fatalf("expected prompt to contain %q, but got:\n%s", expected, prompt)
		}
	}
	for _, forbidden := range []string{"摇光", "22"} {
		if strings.Contains(prompt, forbidden) {
			t.Fatalf("image prompt contains identity metadata %q: %s", forbidden, prompt)
		}
	}

	// Case 2: String appearance in life_profile
	conceptStringApp := map[string]any{
		"purpose": "visual_identity",
		"visual_identity": map[string]any{
			"identity_snapshot": map[string]any{
				"identity": map[string]any{
					"name":   "摇光",
					"gender": "女性",
				},
				"life_profile": map[string]any{
					"appearance": "古典清秀，及肩黑发，素色长裙",
				},
			},
		},
	}
	prompt2 := visualIdentityPromptFromConcept(conceptStringApp)
	if strings.Contains(prompt2, "摇光") || !strings.Contains(prompt2, "古典清秀，及肩黑发，素色长裙") {
		t.Fatalf("expected appearance string without name metadata, got:\n%s", prompt2)
	}

	// Case 3: Enriching empty identitySnapshot from core_persona
	emptySnapshot := map[string]any{
		"identity": map[string]any{},
		"life_profile": map[string]any{
			"appearance": map[string]any{"chest_cup": "B"},
		},
	}
	corePersona := map[string]any{
		"identity": map[string]any{"name": "摇光", "gender": "女性", "age": 22},
		"life_profile": map[string]any{
			"appearance": map[string]any{
				"description":    "及腰黑发，眼神清冷，常穿白衬衫",
				"currently_worn": []any{map[string]any{"description": "黑色外套"}},
			},
		},
	}
	enrichIdentitySnapshotWithPersona(emptySnapshot, corePersona)
	if _, exists := mapValue(mapValue(emptySnapshot["life_profile"])["appearance"])["currently_worn"]; exists {
		t.Fatal("Foundation clothing was promoted to effective current wear")
	}
	desc := visualIdentityCharacterDescription(emptySnapshot)
	if strings.Contains(desc, "摇光") || strings.Contains(desc, "22") || !strings.Contains(desc, "及腰黑发，眼神清冷，常穿白衬衫") {
		t.Fatalf("enriched description failed: %q", desc)
	}
	if identity := mapValue(emptySnapshot["identity"]); identity["name"] != "摇光" || identity["age"] != 22 {
		t.Fatalf("image projection modified source identity: %#v", identity)
	}
}

func TestVisualIdentityPromptUsesCurrentWearBeforeHistoricalClothing(t *testing.T) {
	snapshot := map[string]any{
		"identity": map[string]any{"name": "摇光", "visible_text": "摇光穿黑色外套"},
		"life_profile": map[string]any{"appearance": map[string]any{
			"description":              "黑色长裙，短发",
			"outfit":                   "黑色长裙",
			"daily_outfit_preferences": []any{"黑色外套"},
			"wardrobe_items":           []any{map[string]any{"description": "黑色长裙"}},
			"currently_worn":           []any{map[string]any{"slot": "top", "category": "shirt", "description": "白色衬衫"}},
		}},
	}
	prompt := visualIdentityPromptFromConcept(map[string]any{"visual_identity": map[string]any{"identity_snapshot": snapshot}})
	if !strings.Contains(prompt, "当前穿着（服装及颜色必须保持一致）：白色衬衫") || strings.Contains(prompt, "黑色") {
		t.Fatalf("current wear did not override historical clothing: %s", prompt)
	}
	mapValue(mapValue(snapshot["life_profile"])["appearance"])["currently_worn"] = []any{}
	knownEmpty := visualIdentityPromptFromConcept(map[string]any{"visual_identity": map[string]any{"identity_snapshot": snapshot}})
	if strings.Contains(knownEmpty, "黑色") || strings.Contains(knownEmpty, "当前穿着") {
		t.Fatalf("known empty wear restored historical clothing: %s", knownEmpty)
	}

	delete(mapValue(mapValue(snapshot["life_profile"])["appearance"]), "currently_worn")
	withoutCurrent := visualIdentityPromptFromConcept(map[string]any{"visual_identity": map[string]any{"identity_snapshot": snapshot}})
	if strings.Contains(withoutCurrent, "当前穿着") {
		t.Fatalf("inventory alone was promoted to current wear: %s", withoutCurrent)
	}
}

func TestVisualIdentitySchemasExposeDecisionAndVisionStages(t *testing.T) {
	vision := visualIdentityVisionResponseSchema()
	if len(arrayValue(vision["required"])) != 4 {
		t.Fatalf("vision schema required = %#v", vision["required"])
	}
	patch := visualIdentityPatchResponseSchema()
	properties := mapValue(patch["properties"])
	for _, key := range []string{"decision", "seed_prompt", "prompt_patch", "renderer_constraints"} {
		if _, ok := properties[key]; !ok {
			t.Fatalf("patch schema missing %q", key)
		}
	}
}

func TestDefaultCapabilityRegistryIncludesVisualIdentityInitializer(t *testing.T) {
	registry := (&App{}).capabilityRegistry()
	if _, ok := registry.Lookup("visual_identity.initialize"); !ok {
		t.Fatal("default capability registry does not expose visual_identity.initialize")
	}
}

func TestVisualIdentityProductionEntryUsesCompleteFormalAgent(t *testing.T) {
	source := readSourceFile(t, "visual_identity.go")
	body := sourceBetween(t, string(source), "func (a *App) ProcessVisualIdentity", "func visualIdentityJSONEmpty")
	if !strings.Contains(body, "RunVisualIdentityAgent") || !strings.Contains(body, "VisualIdentityAgentInput{SessionID: sessionID}") {
		t.Fatalf("production Visual Identity entry does not use the complete formal Agent: %s", body)
	}
	for _, forbidden := range []string{"RunVisualIdentityVisionTask", "RunVisualIdentityPatchTask", "promoteVisualIdentityCanonical("} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("production Visual Identity entry still chooses model/persistence stage %q", forbidden)
		}
	}
	creation := sourceBetween(t, string(source), "func (a *App) ensureVisualIdentityInitializationTx", "func appendVisualIdentityTimelineTx")
	if !strings.Contains(creation, `"correlation_id": "visual_identity:" + sessionID`) {
		t.Fatal("Visual Identity intent does not carry its stable lifecycle correlation")
	}
}
