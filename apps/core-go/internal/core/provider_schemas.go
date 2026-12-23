package core

// The Provider boundary uses operation-specific JSON Schemas. A single model
// role can serve several domain operations (for example cognitive_assessment
// also generates a daily schedule), so role-only schemas are too permissive
// and allow the model to echo unrelated context.

func conversationSummaryProviderSchema() map[string]any {
	return objectSchema(map[string]any{
		"schema_version": enumStringSchema(conversationSummarySchemaVersion),
		"summary":        map[string]any{"type": "string", "minLength": 1, "maxLength": conversationSummaryMaxRunes},
	}, []string{"schema_version", "summary"}, false)
}

func conversationSegmentProviderSchema() map[string]any {
	return objectSchema(map[string]any{
		"schema_version": enumStringSchema(conversationSegmentSchemaVersion),
		"summary":        map[string]any{"type": "string", "minLength": 1, "maxLength": conversationSummaryMaxRunes},
		"ending_state":   map[string]any{"type": "string", "minLength": 1, "maxLength": 1000},
		"open_threads":   arraySchema(map[string]any{"type": "string", "minLength": 1, "maxLength": 500}),
		"core_events":    arraySchema(map[string]any{"type": "string", "minLength": 1, "maxLength": 500}),
		"memories": map[string]any{"type": "array", "maxItems": conversationSegmentMaxMemories, "items": objectSchema(map[string]any{
			"type":       enumStringSchema("episodic", "semantic", "relationship", "autobiographical"),
			"content":    map[string]any{"type": "string", "minLength": 1, "maxLength": 500},
			"importance": unitNumberSchema(),
		}, []string{"type", "content", "importance"}, false)},
	}, []string{"schema_version", "summary", "ending_state", "open_threads", "core_events", "memories"}, false)
}

func conversationDailyEpisodeProviderSchema() map[string]any {
	return objectSchema(map[string]any{
		"schema_version": enumStringSchema(conversationDailyMemorySchemaVersion),
		"episode":        map[string]any{"type": "string", "minLength": 1, "maxLength": conversationSummaryMaxRunes},
	}, []string{"schema_version", "episode"}, false)
}

func objectSchema(properties map[string]any, required []string, additionalProperties bool) map[string]any {
	if properties == nil {
		// Preserve an explicit empty object through Eino's typed schema
		// conversion; nil becomes null and is omitted on the Provider wire.
		properties = map[string]any{}
	}
	result := map[string]any{"type": "object", "properties": properties, "additionalProperties": additionalProperties}
	if len(required) > 0 {
		values := make([]any, len(required))
		for index, value := range required {
			values[index] = value
		}
		result["required"] = values
	}
	return result
}

func stringSchema() map[string]any  { return map[string]any{"type": "string"} }
func numberSchema() map[string]any  { return map[string]any{"type": "number"} }
func integerSchema() map[string]any { return map[string]any{"type": "integer", "minimum": 0} }
func booleanSchema() map[string]any { return map[string]any{"type": "boolean"} }

func enumStringSchema(values ...string) map[string]any {
	enumValues := make([]any, len(values))
	for index, value := range values {
		enumValues[index] = value
	}
	return map[string]any{"type": "string", "enum": enumValues}
}

func unitNumberSchema() map[string]any {
	// The description carries the range to providers whose strict wire
	// schema drops minimum/maximum.
	return map[string]any{"type": "number", "minimum": 0, "maximum": 1, "description": "0 to 1"}
}

func arraySchema(items map[string]any) map[string]any {
	return map[string]any{"type": "array", "items": items}
}

func decisionInfluenceSchema() map[string]any {
	return objectSchema(map[string]any{
		"ref": map[string]any{
			"type": "string", "minLength": 1, "maxLength": maxContextReferenceRunes,
		},
		"role":       enumStringSchema("grounds", "motivates", "constrains", "conflicts", "satisfies"),
		"confidence": unitNumberSchema(),
		"note":       map[string]any{"type": "string", "minLength": 1, "maxLength": maxDecisionInfluenceNoteRunes},
	}, []string{"ref", "role", "confidence", "note"}, false)
}

func decisionInfluencesSchema() map[string]any {
	result := arraySchema(decisionInfluenceSchema())
	result["maxItems"] = maxDecisionInfluences
	return result
}

func driveSignalsSchema() map[string]any {
	item := objectSchema(map[string]any{
		"ref": map[string]any{
			"type": "string", "minLength": 1, "maxLength": maxContextReferenceRunes,
		},
		"direction":     enumStringSchema("increase", "decrease"),
		"strength":      unitNumberSchema(),
		"confidence":    unitNumberSchema(),
		"evidence_refs": arraySchema(map[string]any{"type": "string", "minLength": 1, "maxLength": maxContextReferenceRunes}),
	}, []string{"ref", "direction", "strength", "confidence", "evidence_refs"}, false)
	result := arraySchema(item)
	result["maxItems"] = 16
	return result
}

func openObjectSchema() map[string]any {
	return map[string]any{"type": "object", "additionalProperties": true}
}

func nullableStringSchema() map[string]any {
	return map[string]any{"anyOf": []any{stringSchema(), map[string]any{"type": "null"}}}
}

func nullableNumberSchema() map[string]any {
	return map[string]any{"anyOf": []any{numberSchema(), map[string]any{"type": "null"}}}
}

func jsonValueSchema() map[string]any {
	return map[string]any{"anyOf": []any{stringSchema(), numberSchema(), booleanSchema(), map[string]any{"type": "null"}, openObjectSchema(), arraySchema(openObjectSchema())}}
}

// MLX strict-json-schema rejects an unconstrained `{}` schema by hanging while
// compiling the response grammar. Persona values are intentionally rendered
// as open JSON objects for the first slice, which preserves arbitrary nested
// fields without relying on an unsupported empty schema.
func anyJSONSchema() map[string]any { return openObjectSchema() }

func appraisalResponseSchema() map[string]any {
	properties := map[string]any{}
	for _, field := range []string{"relevance", "goal_congruence", "reward", "loss", "social_threat", "controllability", "responsibility", "relationship_significance", "expected_effect"} {
		properties[field] = numberSchema()
	}
	properties["evidence_refs"] = arraySchema(map[string]any{
		"type": "string", "minLength": 1, "maxLength": maxContextReferenceRunes,
	})
	properties["event_kind"] = stringSchema()
	properties["direction"] = stringSchema()
	properties["drive_signals"] = driveSignalsSchema()
	return objectSchema(properties, []string{"relevance", "goal_congruence", "reward", "loss", "social_threat", "controllability", "responsibility", "relationship_significance", "expected_effect", "evidence_refs", "event_kind", "direction"}, false)
}

func cognitiveStageSchema() map[string]any {
	return map[string]any{"anyOf": []any{stringSchema(), openObjectSchema()}}
}

func outputPreferenceDecisionSchema() map[string]any {
	return objectSchema(map[string]any{
		"matched":    booleanSchema(),
		"channel":    enumStringSchema("text", "image", "voice", "moment", "none"),
		"profile_id": stringSchema(),
		"trigger_id": stringSchema(),
		"reason":     stringSchema(),
		"confidence": unitNumberSchema(),
	}, []string{"matched", "channel", "profile_id", "trigger_id", "reason", "confidence"}, false)
}

func claimSchema() map[string]any {
	// Claims are persisted by the cognition layer, so this is intentionally a
	// closed contract rather than an open provider extension point. The legacy
	// `claim` alias is normalized at the application boundary for providers that
	// still emit it, but new responses must use kind/content.
	return objectSchema(map[string]any{
		"kind":           enumStringSchema("confirmed_fact", "observed_fact", "supported_hypothesis", "uncertain_hypothesis", "unsupported_self_claim"),
		"content":        stringSchema(),
		"confidence":     unitNumberSchema(),
		"evidence_refs":  arraySchema(stringSchema()),
		"repetition_key": stringSchema(),
	}, []string{"kind", "content", "confidence", "evidence_refs"}, false)
}

func toolCallSchema() map[string]any {
	return openObjectSchema()
}

func selfEvaluationSchema() map[string]any {
	return objectSchema(map[string]any{
		"mode":         enumStringSchema("accepted", "uncertain", "omit", "deferred"),
		"reason_codes": arraySchema(stringSchema()),
		"confidence":   unitNumberSchema(),
		"note":         stringSchema(),
	}, nil, false)
}

func responsePlanSchema() map[string]any {
	return objectSchema(map[string]any{
		"profile_id":       stringSchema(),
		"action_type":      enumStringSchema("reply"),
		"answer_mode":      stringSchema(),
		"response_outline": arraySchema(stringSchema()),
		"tone":             stringSchema(),
		"strategy":         stringSchema(),
		"length":           stringSchema(),
	}, nil, false)
}

func coreAlignmentSchema() map[string]any {
	return objectSchema(map[string]any{
		"aligned": booleanSchema(),
		"note":    stringSchema(),
	}, nil, false)
}

func stateExpressionSchema() map[string]any {
	return objectSchema(map[string]any{
		"body": stringSchema(),
		"mood": stringSchema(),
	}, nil, false)
}

// cognitiveTurnResponseSchema is the authorized variant of the Main turn
// contract: the scenario may propose a persistent dominant-profile switch, so
// the field is offered.
func cognitiveTurnResponseSchema() map[string]any {
	return cognitiveTurnResponseSchemaForGrant(persistentSwitchGrant{Allowed: true, Scenario: persistentSwitchGrantScenarioMain})
}

// cognitiveTurnResponseSchemaForGrant makes the response contract conditional on
// the authorization of THIS call (F01). A scenario that may not write the
// persistent dominant profile is not offered the field at all, instead of being
// filtered after the model already produced it.
func cognitiveTurnResponseSchemaForGrant(grant persistentSwitchGrant) map[string]any {
	properties := cognitiveTurnResponseProperties()
	if !grant.Allowed {
		delete(properties, "personality_decision")
	}
	return objectSchema(properties, []string{"action_type", "response_intent", "influences"}, false)
}

// cognitiveTurnResponseProperties is the shared property table. It is rebuilt per
// call so the grant-aware variant can remove a field without affecting others.
func cognitiveTurnResponseProperties() map[string]any {
	personalityDecision := objectSchema(map[string]any{
		"decision":          enumStringSchema("keep", "switch"),
		"from_profile_id":   stringSchema(),
		"target_profile_id": stringSchema(),
		"trigger_id":        stringSchema(),
		"reason":            stringSchema(),
		"confidence":        unitNumberSchema(),
		"evidence_refs":     arraySchema(stringSchema()),
	}, []string{"decision", "from_profile_id", "target_profile_id", "trigger_id", "reason", "confidence", "evidence_refs"}, false)
	return map[string]any{
		"goal_event_candidates":      goalEventCandidatesSchema(),
		"action_type":                enumStringSchema("reply"),
		"response_intent":            stringSchema(),
		"internal_intent":            map[string]any{"type": "string", "maxLength": 120},
		"response_plan":              responsePlanSchema(),
		"personality_decision":       personalityDecision,
		"output_preference_decision": outputPreferenceDecisionSchema(),
		"core_alignment":             coreAlignmentSchema(),
		"state_expression":           stateExpressionSchema(),
		"claims":                     arraySchema(claimSchema()),
		"appraisal":                  appraisalResponseSchema(),
		"attention":                  cognitiveStageSchema(),
		"thought":                    cognitiveStageSchema(),
		"desire":                     cognitiveStageSchema(),
		"agency":                     cognitiveStageSchema(),
		"self_evaluation":            selfEvaluationSchema(),
		"evidence_refs":              arraySchema(stringSchema()),
		"influences":                 decisionInfluencesSchema(),
	}
}

func dailyReviewResponseSchema() map[string]any {
	return objectSchema(map[string]any{
		"action_type":                enumStringSchema("proactive_message", "moment", "no_op"),
		"response_intent":            stringSchema(),
		"output_preference_decision": outputPreferenceDecisionSchema(),
		"influences":                 decisionInfluencesSchema(),
	}, []string{"action_type", "response_intent", "influences"}, false)
}

func wakeUpResponseSchema() map[string]any {
	return objectSchema(map[string]any{
		"action_type":                map[string]any{"type": "string", "enum": []any{"no_op", "proactive_message", "moment", "capability"}, "description": "Receipt-truth summary: no_op without an authoritative effect; proactive_message for a completed conversation message; moment for a completed Moment; capability for another completed or durably accepted capability. Never message text."},
		"response_intent":            map[string]any{"type": "string", "maxLength": 4000, "description": "Internal decision or silence reason retained in WakeUp diagnostics only. For no_op, explain why no contact/action is needed; do not call conversation.reply to report this."},
		"evidence_refs":              arraySchema(stringSchema()),
		"output_preference_decision": outputPreferenceDecisionSchema(),
		"influences":                 decisionInfluencesSchema(),
		"next_wake":                  wakeUpNextWakeSchema(),
	}, []string{"action_type", "response_intent", "evidence_refs", "influences"}, false)
}

// wakeUpNextWakeSchema lets one WakeUp declare its short-term need. Core
// bounds a requested time and otherwise runs the 30-minute routine check.
func wakeUpNextWakeSchema() map[string]any {
	return objectSchema(map[string]any{
		"need":   map[string]any{"type": "string", "enum": []any{wakeUpNextNeedNone, wakeUpNextNeedInterval, wakeUpNextNeedAt}, "description": "none: no short-term wake needed (routine check in 30 minutes); every_10_minutes: check again every 10 minutes while something is imminent; at: wake at the given time."},
		"at":     map[string]any{"type": "string", "description": "Only for need=at: RFC3339 time with offset, between 5 minutes and 24 hours from now."},
		"reason": map[string]any{"type": "string", "maxLength": 200, "description": "Short private reason, kept in diagnostics."},
	}, []string{"need"}, false)
}

func mediaQualityAcceptanceResponseSchema() map[string]any {
	violation := objectSchema(map[string]any{
		"code":     stringSchema(),
		"severity": enumStringSchema("hard"),
		"detail":   stringSchema(),
	}, []string{"code", "severity", "detail"}, false)
	observedFacts := objectSchema(map[string]any{
		"subject_matches":    booleanSchema(),
		"appearance_matches": booleanSchema(),
		"scene_matches":      booleanSchema(),
		"capture_matches":    booleanSchema(),
		"framing_matches":    booleanSchema(),
	}, []string{"subject_matches", "appearance_matches", "scene_matches", "capture_matches", "framing_matches"}, false)
	return objectSchema(map[string]any{
		"schema_version": integerSchema(),
		"verdict":        enumStringSchema("pass", "retry", "reject"),
		"violations":     arraySchema(violation),
		"observed_facts": observedFacts,
		"retry_guidance": stringSchema(),
	}, []string{"schema_version", "verdict", "violations", "observed_facts", "retry_guidance"}, false)
}

func nativeCognitionResponseSchema() map[string]any {
	return objectSchema(map[string]any{
		"goal_event_candidates": goalEventCandidatesSchema(),
		"appraisal":             appraisalResponseSchema(),
		"attention":             cognitiveStageSchema(),
		"thought":               cognitiveStageSchema(),
		"desire":                cognitiveStageSchema(),
		"agency":                cognitiveStageSchema(),
		"influences":            decisionInfluencesSchema(),
	}, []string{"appraisal", "attention", "thought", "desire", "agency", "influences"}, false)
}

func scheduleResponseSchema() map[string]any {
	item := objectSchema(map[string]any{
		"start_at":          stringSchema(),
		"end_at":            stringSchema(),
		"activity":          stringSchema(),
		"scene":             stringSchema(),
		"location":          stringSchema(),
		"place_id":          stringSchema(),
		"place_ref":         stringSchema(),
		"location_kind":     enumStringSchema("place", "transit", "unknown"),
		"item_type":         stringSchema(),
		"status":            stringSchema(),
		"priority":          unitNumberSchema(),
		"flexibility":       unitNumberSchema(),
		"interruption_cost": unitNumberSchema(),
	}, []string{"start_at", "end_at", "activity", "scene", "item_type", "status", "priority", "flexibility", "interruption_cost"}, false)
	return objectSchema(map[string]any{
		"items":             arraySchema(item),
		"reschedule_policy": openObjectSchema(),
		"new_places":        scheduleNewPlacesSchema(),
	}, []string{"items", "reschedule_policy"}, false)
}

// Generation specifies each boundary once. Core derives interval starts from
// the ordered preceding end, removing duplicate timestamp/date arithmetic from
// the model contract. Stored schedules and replan/direct APIs keep timestamps.
func scheduleGenerationResponseSchema() map[string]any {
	result := scheduleResponseSchema()
	item := mapValue(mapValue(mapValue(result["properties"])["items"])["items"])
	properties := mapValue(item["properties"])
	delete(properties, "start_at")
	delete(properties, "end_at")
	delete(properties, "status")
	properties["end_minute"] = map[string]any{"type": "integer", "minimum": 1, "maximum": 1440, "description": "Local clock minute after midnight: 08:00=480, 09:00=540, 24:00=1440. Must increase in item order; final item ends at 1440."}
	required := []string{"end_minute"}
	for _, raw := range arrayValue(item["required"]) {
		if field := stringValue(raw); field != "start_at" && field != "end_at" && field != "status" {
			required = append(required, field)
		}
	}
	item["required"] = required
	return result
}

func reflectionCandidateVariant(properties map[string]any, operation map[string]any, allowed, required []string) map[string]any {
	variantProperties := make(map[string]any, len(allowed))
	for _, field := range allowed {
		if field == "operation" {
			variantProperties[field] = operation
			continue
		}
		variantProperties[field] = properties[field]
	}
	return objectSchema(variantProperties, required, false)
}

func reflectionProposalV2ProviderSchema() map[string]any {
	evidenceRefs := map[string]any{"type": "array", "minItems": 1, "maxItems": 64, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 256}}
	contextRef := map[string]any{"type": "string", "minLength": 1, "maxLength": maxContextReferenceRunes}
	activeMemoryProperties := map[string]any{
		"operation": enumStringSchema("create", "confirm", "revise", "complete", "expire", "supersede"), "target_ref": contextRef,
		"kind": enumStringSchema("future_event", "commitment", "temporary_context"), "content": stringSchema(),
		"confidence": unitNumberSchema(), "importance": unitNumberSchema(), "original_time_expression": stringSchema(),
		"valid_from": stringSchema(), "valid_until": stringSchema(), "time_precision": enumStringSchema("exact", "part_of_day", "date", "range", "unknown"),
		"evidence_refs": evidenceRefs, "semantic_reason": stringSchema(),
	}
	activeMemoryCandidate := objectSchema(activeMemoryProperties, []string{"operation", "evidence_refs", "semantic_reason"}, false)
	activeSemanticFields := []string{"operation", "target_ref", "kind", "content", "confidence", "importance", "original_time_expression", "valid_from", "valid_until", "time_precision", "evidence_refs", "semantic_reason"}
	activeMemoryCandidate["anyOf"] = []any{
		reflectionCandidateVariant(activeMemoryProperties, enumStringSchema("create"), []string{"operation", "kind", "content", "confidence", "importance", "original_time_expression", "valid_from", "valid_until", "time_precision", "evidence_refs", "semantic_reason"}, []string{"operation", "kind", "content", "confidence", "importance", "evidence_refs", "semantic_reason"}),
		reflectionCandidateVariant(activeMemoryProperties, enumStringSchema("revise", "supersede"), activeSemanticFields, []string{"operation", "target_ref", "kind", "content", "confidence", "importance", "evidence_refs", "semantic_reason"}),
		reflectionCandidateVariant(activeMemoryProperties, enumStringSchema("confirm", "complete", "expire"), []string{"operation", "target_ref", "evidence_refs", "semantic_reason"}, []string{"operation", "target_ref", "evidence_refs", "semantic_reason"}),
	}
	memoryProperties := map[string]any{
		"operation": enumStringSchema("create", "confirm", "revise", "merge", "supersede", "deprecate"), "target_ref": contextRef,
		"merge_refs": arraySchema(contextRef), "type": enumStringSchema("episodic", "semantic", "relationship", "autobiographical"),
		"content": stringSchema(), "confidence": unitNumberSchema(), "importance": unitNumberSchema(), "emotional_significance": unitNumberSchema(),
		"evidence_refs": evidenceRefs, "semantic_reason": stringSchema(),
	}
	memoryCandidate := objectSchema(memoryProperties, []string{"operation", "evidence_refs", "semantic_reason"}, false)
	memorySemanticFields := []string{"operation", "target_ref", "type", "content", "confidence", "importance", "emotional_significance", "evidence_refs", "semantic_reason"}
	memoryCandidate["anyOf"] = []any{
		reflectionCandidateVariant(memoryProperties, enumStringSchema("create"), []string{"operation", "type", "content", "confidence", "importance", "emotional_significance", "evidence_refs", "semantic_reason"}, []string{"operation", "type", "content", "confidence", "importance", "emotional_significance", "evidence_refs", "semantic_reason"}),
		reflectionCandidateVariant(memoryProperties, enumStringSchema("revise", "supersede"), memorySemanticFields, []string{"operation", "target_ref", "type", "content", "confidence", "importance", "emotional_significance", "evidence_refs", "semantic_reason"}),
		reflectionCandidateVariant(memoryProperties, enumStringSchema("merge"), append(append([]string(nil), memorySemanticFields...), "merge_refs"), []string{"operation", "target_ref", "merge_refs", "type", "content", "confidence", "importance", "emotional_significance", "evidence_refs", "semantic_reason"}),
		reflectionCandidateVariant(memoryProperties, enumStringSchema("confirm", "deprecate"), []string{"operation", "target_ref", "evidence_refs", "semantic_reason"}, []string{"operation", "target_ref", "evidence_refs", "semantic_reason"}),
	}
	relationshipObservation := objectSchema(map[string]any{
		"target_ref": contextRef, "observation": stringSchema(), "direction": stringSchema(), "strength": unitNumberSchema(),
		"confidence": unitNumberSchema(), "evidence_refs": evidenceRefs, "semantic_reason": stringSchema(),
	}, []string{"target_ref", "observation", "direction", "strength", "confidence", "evidence_refs", "semantic_reason"}, false)
	goalCandidate := objectSchema(map[string]any{
		"operation": enumStringSchema("create", "update", "pause", "resume", "complete", "abandon", "cancel"), "target_ref": contextRef,
		"desired_outcome": stringSchema(), "success_criteria": arraySchema(stringSchema()), "motivation": stringSchema(), "direction": stringSchema(),
		"strength": unitNumberSchema(), "confidence": unitNumberSchema(), "outcome_refs": arraySchema(contextRef),
		"criterion_indexes": map[string]any{"type": "array", "maxItems": 16, "items": map[string]any{"type": "integer", "minimum": 0}}, "complete": map[string]any{"type": "boolean"},
		"evidence_refs": evidenceRefs, "semantic_reason": stringSchema(),
	}, []string{"operation", "strength", "confidence", "evidence_refs", "semantic_reason"}, false)
	typedTrigger := objectSchema(map[string]any{"type": enumStringSchema("time", "event", "semantic"), "due_at": stringSchema(), "event_type": stringSchema(), "event_ref": contextRef}, []string{"type"}, false)
	intentionCandidate := objectSchema(map[string]any{
		"operation": enumStringSchema("create", "update", "qualify", "pause", "resume", "complete", "expire", "cancel"), "target_ref": contextRef, "goal_ref": contextRef,
		"action_intent": stringSchema(), "expected_outcome": stringSchema(), "capability_constraints": arraySchema(stringSchema()), "typed_trigger": typedTrigger,
		"preferred_time": stringSchema(), "expiration": stringSchema(),
		"confidence": unitNumberSchema(), "evidence_refs": evidenceRefs, "semantic_reason": stringSchema(),
	}, []string{"operation", "goal_ref", "confidence", "evidence_refs", "semantic_reason"}, false)
	emotionalSummary := objectSchema(map[string]any{
		"dominant_patterns": arraySchema(stringSchema()), "triggers": arraySchema(stringSchema()), "recovery_patterns": arraySchema(stringSchema()),
		"conflicts": arraySchema(stringSchema()), "evidence_refs": arraySchema(stringSchema()),
	}, []string{"dominant_patterns", "triggers", "recovery_patterns", "conflicts", "evidence_refs"}, false)
	affectCandidate := objectSchema(map[string]any{
		"target": enumStringSchema("baseline.pleasure", "baseline.arousal", "baseline.dominance", "decay.pad_half_life_seconds", "decay.momentum_half_life_seconds", "decay.mood_half_life_seconds", "decay.drive_half_life_seconds", "regulation.strength"), "direction": enumStringSchema("increase", "decrease", "strengthen", "weaken", "toward", "away", "maintain"), "strength": unitNumberSchema(),
		"confidence": unitNumberSchema(), "evidence_refs": evidenceRefs, "semantic_reason": stringSchema(),
	}, []string{"target", "direction", "strength", "confidence", "evidence_refs", "semantic_reason"}, false)
	slotCandidate := objectSchema(map[string]any{
		"operation": stringSchema(), "target_ref": contextRef, "key": stringSchema(), "semantic_value": stringSchema(), "direction": stringSchema(),
		"strength": unitNumberSchema(), "confidence": unitNumberSchema(), "evidence_refs": evidenceRefs, "semantic_reason": stringSchema(),
	}, []string{"operation", "key", "semantic_value", "direction", "strength", "confidence", "evidence_refs", "semantic_reason"}, false)
	selfCandidate := objectSchema(map[string]any{
		"operation": stringSchema(), "target_ref": contextRef, "category": stringSchema(), "claim": stringSchema(), "confidence": unitNumberSchema(),
		"evidence_refs": evidenceRefs, "semantic_reason": stringSchema(),
	}, []string{"operation", "category", "claim", "confidence", "evidence_refs", "semantic_reason"}, false)
	overlayCandidate := objectSchema(map[string]any{
		"field_path": stringSchema(), "direction": stringSchema(), "semantic_value": stringSchema(), "strength": unitNumberSchema(),
		"confidence": unitNumberSchema(), "evidence_refs": evidenceRefs, "semantic_reason": stringSchema(),
	}, []string{"field_path", "direction", "strength", "confidence", "evidence_refs", "semantic_reason"}, false)
	return objectSchema(map[string]any{
		"schema_version": stringSchema(), "summary": stringSchema(), "active_memory_candidates": arraySchema(activeMemoryCandidate), "memory_candidates": arraySchema(memoryCandidate),
		"relationship_observations": arraySchema(relationshipObservation), "goal_candidates": arraySchema(goalCandidate), "intention_candidates": arraySchema(intentionCandidate),
		"emotional_summary": emotionalSummary, "affect_recalibration_candidates": arraySchema(affectCandidate), "drive_candidates": arraySchema(slotCandidate),
		"preference_candidates": arraySchema(slotCandidate), "trigger_candidates": arraySchema(slotCandidate), "developing_self_candidates": arraySchema(selfCandidate),
		"personality_evolution_candidates": arraySchema(overlayCandidate), "behavior_policy_evolution_candidates": arraySchema(overlayCandidate),
	}, []string{"schema_version", "summary", "active_memory_candidates", "memory_candidates", "relationship_observations", "goal_candidates", "intention_candidates", "emotional_summary", "affect_recalibration_candidates", "drive_candidates", "preference_candidates", "trigger_candidates", "developing_self_candidates", "personality_evolution_candidates", "behavior_policy_evolution_candidates"}, false)
}

func initializationResponseSchema() map[string]any {
	identity := objectSchema(map[string]any{
		"name":             stringSchema(),
		"nickname":         nullableStringSchema(),
		"age":              map[string]any{"anyOf": []any{numberSchema(), stringSchema(), map[string]any{"type": "null"}}},
		"gender":           nullableStringSchema(),
		"occupation":       nullableStringSchema(),
		"height":           nullableStringSchema(),
		"height_cm":        map[string]any{"anyOf": []any{numberSchema(), stringSchema(), map[string]any{"type": "null"}}},
		"blood_type":       nullableStringSchema(),
		"birthplace":       nullableStringSchema(),
		"residence":        nullableStringSchema(),
		"timezone":         nullableStringSchema(),
		"birthday":         nullableStringSchema(),
		"background":       nullableStringSchema(),
		"biography":        nullableStringSchema(),
		"background_story": nullableStringSchema(),
		"core_values":      arraySchema(jsonValueSchema()),
		"worldview":        nullableStringSchema(),
		"notes":            nullableStringSchema(),
	}, nil, true)
	personality := objectSchema(map[string]any{
		"openness":          unitNumberSchema(),
		"conscientiousness": unitNumberSchema(),
		"extraversion":      unitNumberSchema(),
		"agreeableness":     unitNumberSchema(),
		"neuroticism":       unitNumberSchema(),
		"curiosity":         unitNumberSchema(),
		"independence":      unitNumberSchema(),
		"patience":          unitNumberSchema(),
		"empathy":           unitNumberSchema(),
		"assertiveness":     unitNumberSchema(),
		"humor":             unitNumberSchema(),
		"sociability":       unitNumberSchema(),
		"risk_tolerance":    unitNumberSchema(),
		"update_policy":     openObjectSchema(),
	}, nil, true)
	behavioralPolicy := objectSchema(map[string]any{
		"response_style":       stringSchema(),
		"message_length":       stringSchema(),
		"emoji_frequency":      unitNumberSchema(),
		"punctuation_style":    stringSchema(),
		"humor_style":          stringSchema(),
		"sarcasm_tendency":     unitNumberSchema(),
		"directness":           unitNumberSchema(),
		"initiative":           unitNumberSchema(),
		"topic_initiation":     unitNumberSchema(),
		"silence_tolerance":    unitNumberSchema(),
		"response_delay":       numberSchema(),
		"emotional_expression": unitNumberSchema(),
		"conflict_style":       stringSchema(),
		"refusal_style":        stringSchema(),
		"intimacy_expression":  stringSchema(),
	}, nil, true)
	appearance := objectSchema(map[string]any{
		"description": nullableStringSchema(), "physical_features": openObjectSchema(),
		"daily_outfit_preferences": arraySchema(jsonValueSchema()), "style_preferences": openObjectSchema(),
		"hair_style": nullableStringSchema(), "injuries": arraySchema(jsonValueSchema()),
		"wardrobe_items": arraySchema(objectSchema(map[string]any{
			"category": stringSchema(), "slot": stringSchema(), "description": stringSchema(),
			"ownership": enumStringSchema("owned", "borrowed", "unknown"),
			"available": map[string]any{"type": "boolean"}, "currently_worn": map[string]any{"type": "boolean"},
		}, []string{"category", "slot", "description", "ownership", "available", "currently_worn"}, false)),
		"chest_cup": enumStringSchema("A", "B", "C", "D"),
	}, nil, true)
	lifeProfile := objectSchema(map[string]any{
		"appearance":            appearance,
		"social_background":     openObjectSchema(),
		"preferences":           openObjectSchema(),
		"life_habits":           arraySchema(jsonValueSchema()),
		"recurring_commitments": arraySchema(jsonValueSchema()),
		"relationship_seeds":    arraySchema(openObjectSchema()),
		"character_constraints": arraySchema(jsonValueSchema()),
		"media_preferences":     openObjectSchema(),
	}, nil, true)
	goal := objectSchema(map[string]any{
		"description":     stringSchema(),
		"profile_id":      stringSchema(),
		"importance":      unitNumberSchema(),
		"urgency":         unitNumberSchema(),
		"scope":           stringSchema(),
		"target_actor_id": stringSchema(),
	}, []string{"description"}, true)
	intention := objectSchema(map[string]any{
		"action":     stringSchema(),
		"profile_id": stringSchema(),
		"goal_index": integerSchema(),
		"confidence": unitNumberSchema(),
	}, []string{"action"}, true)
	relationship := objectSchema(map[string]any{
		"target_actor_id":       stringSchema(),
		"profile_id":            stringSchema(),
		"role":                  map[string]any{"anyOf": []any{openObjectSchema(), stringSchema(), map[string]any{"type": "null"}}},
		"metrics":               openObjectSchema(),
		"trend":                 stringSchema(),
		"summary":               stringSchema(),
		"emotional_association": openObjectSchema(),
		"evidence_refs":         arraySchema(stringSchema()),
	}, []string{"target_actor_id"}, true)
	personalityProfile := objectSchema(map[string]any{
		"id":                     stringSchema(),
		"name":                   stringSchema(),
		"identity":               openObjectSchema(),
		"personality":            openObjectSchema(),
		"behavioral_policy":      openObjectSchema(),
		"emotional_state":        personalityEmotionalStateSchema(),
		"voice":                  personalityVoiceSchema(),
		"body_language":          personalityBodyLanguageSchema(),
		"behavior_state_machine": personalityStateMachineSchema(),
		"behavior_loops":         personalityBehaviorLoopsSchema(),
		"scenario_behavior":      personalityScenarioBehaviorSchema(),
		"secrets":                personalitySecretsSchema(),
		"intimacy_progression":   personalityIntimacySchema(),
		"output_preferences":     personalityOutputPreferencesSchema(),
		"fears":                  arraySchema(jsonValueSchema()),
		"desires":                arraySchema(jsonValueSchema()),
		"extensions":             openObjectSchema(),
	}, []string{"id"}, false)
	personalitySystem := objectSchema(map[string]any{
		"mode":                   enumStringSchema("single", "multiple"),
		"profiles":               arraySchema(personalityProfile),
		"active_profile_id":      stringSchema(),
		"switching":              personalitySwitchingSchema(),
		"influence":              personalityInfluenceSchema(),
		"conflict_resolution":    personalityConflictResolutionSchema(),
		"integration":            personalityIntegrationSchema(),
		"behavior_state_machine": personalityStateMachineSchema(),
		"core_relationship":      nullableStringSchema(),
		"core_conflict":          nullableStringSchema(),
		"forced_activation":      openObjectSchema(),
		"takeover_rules":         arraySchema(personalityTakeoverRuleSchema()),
		"extensions":             openObjectSchema(),
	}, nil, true)
	claim := objectSchema(map[string]any{
		"category":      stringSchema(),
		"claim":         stringSchema(),
		"value":         anyJSONSchema(),
		"confidence":    unitNumberSchema(),
		"evidence_refs": arraySchema(stringSchema()),
		"provenance":    openObjectSchema(),
		"status":        stringSchema(),
	}, []string{"category", "claim"}, false)
	corePersona := objectSchema(map[string]any{
		"schema_version":     integerSchema(),
		"identity":           identity,
		"personality":        personality,
		"behavioral_policy":  behavioralPolicy,
		"life_profile":       lifeProfile,
		"personality_system": personalitySystem,
		"extensions":         openObjectSchema(),
	}, nil, true)
	developingSelf := objectSchema(map[string]any{"claims": arraySchema(claim)}, nil, true)
	return objectSchema(map[string]any{
		"schema_version":        integerSchema(),
		"core_persona":          corePersona,
		"actor_user":            actorUserSettingsSchema(),
		"developing_self":       developingSelf,
		"initial_goals":         arraySchema(goal),
		"initial_intentions":    arraySchema(intention),
		"initial_relationships": arraySchema(relationship),
		"extensions":            openObjectSchema(),
	}, []string{"core_persona"}, true)
}

// personalityProfileFieldNames is the complete known personality contract.
// Unknown future material belongs in extensions rather than becoming an
// accidental second protocol shape.
func personalityProfileFieldNames() []string {
	return []string{
		"id", "name", "identity", "personality", "behavioral_policy", "emotional_state",
		"voice", "body_language", "behavior_state_machine", "behavior_loops", "scenario_behavior",
		"secrets", "intimacy_progression", "output_preferences", "fears", "desires", "extensions",
	}
}

func personalityEmotionalStateSchema() map[string]any {
	return objectSchema(map[string]any{"baseline": jsonValueSchema(), "triggers": arraySchema(jsonValueSchema()), "expression": openObjectSchema(), "regulation": openObjectSchema(), "extensions": openObjectSchema()}, nil, false)
}

func personalityVoiceSchema() map[string]any {
	return objectSchema(map[string]any{"tone": stringSchema(), "pitch": stringSchema(), "speed": numberSchema(), "volume": numberSchema(), "timbre": stringSchema(), "speech_patterns": arraySchema(jsonValueSchema()), "sensory_features": arraySchema(jsonValueSchema()), "extensions": openObjectSchema()}, nil, false)
}

func personalityBodyLanguageSchema() map[string]any {
	return objectSchema(map[string]any{"posture": stringSchema(), "gestures": arraySchema(jsonValueSchema()), "movement_style": stringSchema(), "gaze": stringSchema(), "proximity": stringSchema(), "extensions": openObjectSchema()}, nil, false)
}

func personalityStateMachineSchema() map[string]any {
	return objectSchema(map[string]any{"initial_state": stringSchema(), "states": arraySchema(jsonValueSchema()), "transitions": arraySchema(jsonValueSchema()), "extensions": openObjectSchema()}, nil, false)
}

func personalityBehaviorLoopsSchema() map[string]any {
	return personalityStructuredValueSchema(map[string]any{"loops": arraySchema(jsonValueSchema()), "interruptions": arraySchema(jsonValueSchema()), "extensions": openObjectSchema()})
}

func personalityScenarioBehaviorSchema() map[string]any {
	return objectSchema(map[string]any{"default": jsonValueSchema(), "mappings": openObjectSchema(), "overrides": openObjectSchema(), "extensions": openObjectSchema()}, nil, false)
}

func personalitySecretsSchema() map[string]any {
	return personalityStructuredValueSchema(map[string]any{"items": arraySchema(jsonValueSchema()), "disclosures": arraySchema(jsonValueSchema()), "information_asymmetry": openObjectSchema(), "extensions": openObjectSchema()})
}

func personalityIntimacySchema() map[string]any {
	return personalityStructuredValueSchema(map[string]any{"stage": stringSchema(), "milestones": arraySchema(jsonValueSchema()), "next_steps": arraySchema(jsonValueSchema()), "boundaries": arraySchema(jsonValueSchema()), "extensions": openObjectSchema()})
}

func personalityOutputPreferencesSchema() map[string]any {
	return personalityStructuredValueSchema(map[string]any{"channels": arraySchema(stringSchema()), "image": openObjectSchema(), "voice": openObjectSchema(), "moment": openObjectSchema(), "triggers": arraySchema(jsonValueSchema()), "frequency": jsonValueSchema(), "extensions": openObjectSchema()})
}

func personalitySwitchingSchema() map[string]any {
	// kind=persistent_deterministic rules carry a clock window that Core
	// evaluates; persistent_semantic rules (entering a place, a mood of the
	// chat) are judged by System One.
	schedule := objectSchema(map[string]any{"start": stringSchema(), "end": stringSchema()}, []string{"start", "end"}, false)
	rule := objectSchema(map[string]any{"id": stringSchema(), "kind": enumStringSchema(string(switchRulePersistentDeterministic), string(switchRulePersistentSemantic)), "condition": stringSchema(), "schedule": schedule, "priority": numberSchema(), "source_profile_id": stringSchema(), "target_profile_id": stringSchema(), "cooldown_seconds": numberSchema(), "enabled": booleanSchema(), "evidence_refs": arraySchema(stringSchema()), "extensions": openObjectSchema()}, []string{"id", "condition", "target_profile_id"}, false)
	return objectSchema(map[string]any{"rules": arraySchema(rule), "cooldown_seconds": numberSchema(), "default_profile_id": stringSchema(), "extensions": openObjectSchema()}, nil, false)
}

// personalityTakeoverRuleSchema is the only formal declaration entry for a
// single-turn takeover: a bounded rule the Runtime can select deterministically
// and the Judge can accept or reject. forced_activation stays an open legacy
// object and is migrated by the normalizer instead of being extended here.
func personalityTakeoverRuleSchema() map[string]any {
	return objectSchema(map[string]any{
		"id":                stringSchema(),
		"kind":              enumStringSchema(string(switchRuleTurnTakeover)),
		"version":           enumStringSchema(personaTakeoverRuleVersion),
		"condition":         stringSchema(),
		"source_profile_id": stringSchema(),
		"target_profile_id": stringSchema(),
		"priority":          numberSchema(),
		"cooldown_seconds":  numberSchema(),
		"enabled":           booleanSchema(),
		"evidence_refs":     arraySchema(stringSchema()),
		"extensions":        openObjectSchema(),
	}, []string{"id", "kind", "version", "condition", "target_profile_id"}, false)
}

func personalityInfluenceSchema() map[string]any {
	edge := objectSchema(map[string]any{"from_profile_id": stringSchema(), "to_profile_id": stringSchema(), "strength": unitNumberSchema(), "direction": stringSchema(), "condition": stringSchema(), "extensions": openObjectSchema()}, []string{"from_profile_id", "to_profile_id", "strength", "direction"}, false)
	return objectSchema(map[string]any{"edges": arraySchema(edge), "extensions": openObjectSchema()}, nil, false)
}

func personalityConflictResolutionSchema() map[string]any {
	return objectSchema(map[string]any{"strategy": stringSchema(), "priority": arraySchema(stringSchema()), "dominant_profile_id": stringSchema(), "tie_breaker": stringSchema(), "extensions": openObjectSchema()}, nil, false)
}

func personalityIntegrationSchema() map[string]any {
	return objectSchema(map[string]any{"fusion_progress": unitNumberSchema(), "stage": stringSchema(), "shared_memory_policy": stringSchema(), "milestones": arraySchema(jsonValueSchema()), "extensions": openObjectSchema()}, nil, false)
}

func personalityStructuredValueSchema(properties map[string]any) map[string]any {
	return map[string]any{"anyOf": []any{objectSchema(properties, nil, false), arraySchema(openObjectSchema())}}
}

func visualIdentityVisionResponseSchema() map[string]any {
	return objectSchema(map[string]any{
		"summary":        stringSchema(),
		"observations":   openObjectSchema(),
		"identity_match": unitNumberSchema(),
		"confidence":     unitNumberSchema(),
	}, []string{"summary", "observations", "identity_match", "confidence"}, false)
}

func visualIdentityPatchResponseSchema() map[string]any {
	return objectSchema(map[string]any{
		"decision":             enumStringSchema("accepted", "regenerate"),
		"summary":              stringSchema(),
		"seed_prompt":          stringSchema(),
		"prompt_patch":         openObjectSchema(),
		"renderer_constraints": openObjectSchema(),
		"feedback":             stringSchema(),
		"confidence":           unitNumberSchema(),
	}, []string{"decision", "summary", "prompt_patch", "renderer_constraints", "feedback", "confidence"}, false)
}

func visualIdentitySeedResponseSchema() map[string]any {
	return objectSchema(map[string]any{
		"decision":             enumStringSchema("accepted", "regenerate"),
		"summary":              stringSchema(),
		"seed_prompt":          stringSchema(),
		"prompt_patch":         openObjectSchema(),
		"renderer_constraints": openObjectSchema(),
		"feedback":             stringSchema(),
		"confidence":           unitNumberSchema(),
	}, []string{"seed_prompt"}, false)
}
