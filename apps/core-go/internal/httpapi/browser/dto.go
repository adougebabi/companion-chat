package browser

import (
	"bytes"
	"encoding/json"
)

// Browser DTO mapping is intentionally explicit.  Core's snake_case records
// are not recursively converted: most Core responses are already part of the
// browser contract, while conversation/diagnostic/provider responses have
// documented, route-specific mappings.

func browserPage(page map[string]any) map[string]any {
	conversation := object(page["conversation"])
	conversationOut := map[string]any{
		"id":               conversation["id"],
		"createdByActorId": conversation["created_by_actor_id"],
		"title":            conversation["title"],

		"revision":  conversation["revision"],
		"createdAt": conversation["created_at"],
		"updatedAt": conversation["updated_at"],
	}
	participants := make([]any, 0)
	for _, value := range array(page["participants"]) {
		item := object(value)
		mapped := map[string]any{
			"conversationId": item["conversation_id"],
			"actorId":        item["actor_id"],
			"role":           item["role"],
			"status":         item["status"],
			"joinedAt":       item["joined_at"],
		}
		if leftAt, exists := item["left_at"]; exists {
			mapped["leftAt"] = leftAt
		}
		participants = append(participants, mapped)
	}
	messages := make([]any, 0)
	for _, value := range array(page["messages"]) {
		messages = append(messages, browserMessage(object(value)))
	}
	pendingMedia := make([]any, 0)
	for _, value := range array(page["pending_media"]) {
		item := object(value)
		pendingMedia = append(pendingMedia, map[string]any{
			"id":           item["id"],
			"fluctlightId": item["fluctlight_id"],
			"status":       item["status"],
			"createdAt":    item["created_at"],
		})
	}
	next := page["next_before_sequence"]
	if next == nil {
		next = nil
	}
	return map[string]any{
		"conversation":       conversationOut,
		"participants":       participants,
		"messages":           messages,
		"nextBeforeSequence": next,
		"pendingMedia":       pendingMedia,
	}
}

func browserMessage(message map[string]any) map[string]any {
	attachments := message["attachment_refs"]
	if _, ok := attachments.([]any); !ok {
		attachments = []any{}
	}
	result := map[string]any{
		"id":                     message["id"],
		"sourceRef":              "message:" + stringValue(message["id"]),
		"conversationId":         message["conversation_id"],
		"sequence":               message["sequence"],
		"authorActorId":          message["author_actor_id"],
		"kind":                   message["kind"],
		"text":                   message["text"],
		"attachmentRefs":         attachments,
		"createdAt":              message["created_at"],
		"senderTimezone":         message["sender_timezone"],
		"senderUtcOffsetMinutes": message["sender_utc_offset_minutes"],
		"senderSentAt":           message["sender_sent_at"],
	}
	for coreName, browserName := range map[string]string{"turn_id": "turnId", "idempotency_key": "idempotencyKey", "turn_status": "turnStatus", "turn_error_code": "turnErrorCode"} {
		if value := stringValue(message[coreName]); value != "" {
			result[browserName] = value
		}
	}
	for coreName, browserName := range map[string]string{"identity": "identity", "actor": "actor", "recall": "recall", "memory_ref": "memoryRef", "goal_ref": "goalRef", "action_id": "actionId", "link": "link"} {
		if value, exists := message[coreName]; exists {
			result[browserName] = value
		}
	}
	if status := stringValue(message["turn_status"]); status == "failed" || status == "cancelled" {
		result["turnRetryable"] = message["turn_retryable"]
		if message["turn_reply_retryable"] == true {
			result["turnReplyRetryable"] = true
		}
	}
	return result
}

func browserDiagnostic(event map[string]any) map[string]any {
	result := map[string]any{
		"id":            stringValue(first(event, "id")),
		"eventType":     stringValue(first(event, "event_type")),
		"severity":      stringValue(first(event, "severity")),
		"correlationId": stringValue(first(event, "correlation_id")),
		"payload":       objectValue(event["payload"]),
	}
	if value, exists := event["fluctlight_id"]; exists {
		result["fluctlightId"] = value
	}
	if value, exists := event["causation_id"]; exists {
		result["causationId"] = value
	}
	if value, exists := event["created_at"]; exists {
		result["createdAt"] = value
	}
	return result
}

func browserDiagnosticModelRun(row map[string]any) map[string]any {
	result := map[string]any{
		"id":                stringValue(first(row, "id")),
		"role":              stringValue(first(row, "role")),
		"bindingRole":       stringValue(first(row, "binding_role")),
		"scenario":          stringValue(first(row, "scenario")),
		"priority":          first(row, "priority"),
		"queuePendingCount": first(row, "queue_pending_count"),
		"queuePosition":     first(row, "queue_position"),
		"modelId":           stringValue(first(row, "model_id")),
		"prompt":            jsonValue(row["prompt"]),
		"status":            stringValue(first(row, "status")),
		"correlationId":     stringValue(first(row, "correlation_id")),
		"createdAt":         stringValue(first(row, "created_at")),
		"queuedAt":          stringValue(first(row, "queued_at")),
		"logicalRunId":      stringValue(first(row, "logical_run_id")),
		"parentRunId":       stringValue(row["parent_run_id"]),
		"modelCallId":       stringValue(first(row, "model_call_id")),
		"orderingKey":       stringValue(row["ordering_key"]),
		"roundCount":        first(row, "round_count"),
		"sequence":          first(row, "sequence"),
		"stage":             stringValue(first(row, "stage")),
		"toolSummaries":     browserDiagnosticToolSummaries(first(row, "tool_summaries")),
	}
	if value, exists := row["endpoint_id"]; exists {
		result["endpointId"] = value
	}
	if value, exists := row["goal_evaluation"]; exists {
		result["goalEvaluation"] = jsonValue(value)
	}
	if value, exists := row["response"]; exists && jsonPayloadPresent(value) {
		result["response"] = jsonValue(value)
	}
	if value, exists := row["tools"]; exists && value != nil {
		result["tools"] = jsonValue(value)
	} else if pMap, ok := row["prompt"].(map[string]any); ok && pMap["tools"] != nil {
		result["tools"] = jsonValue(pMap["tools"])
	}
	if value, exists := row["error_code"]; exists {
		result["errorCode"] = value
	}
	if value, exists := row["started_at"]; exists {
		result["startedAt"] = value
	}
	if value, exists := row["completed_at"]; exists {
		result["completedAt"] = value
	}
	return result
}

func browserDiagnosticAgentRun(row map[string]any) map[string]any {
	result := map[string]any{
		"fluctlightId":      stringValue(first(row, "fluctlight_id")),
		"agentId":           stringValue(first(row, "agent_id")),
		"runId":             stringValue(first(row, "run_id")),
		"correlationId":     stringValue(first(row, "correlation_id")),
		"associationStatus": stringValue(first(row, "association_status")),
		"status":            stringValue(first(row, "status")),
		"source":            stringValue(first(row, "source")),
		"orderingKey":       stringValue(row["ordering_key"]),
		"startedAt":         stringValue(first(row, "started_at")),
	}
	for _, field := range []struct{ source, target string }{
		{"finished_at", "finishedAt"}, {"failure_stage", "failureStage"},
		{"failure_code", "failureCode"}, {"safe_cause", "safeCause"},
	} {
		if value, exists := row[field.source]; exists {
			result[field.target] = value
		}
	}
	return result
}

func browserDiagnosticToolSummaries(value any) []map[string]any {
	items := make([]map[string]any, 0)
	for _, raw := range array(value) {
		if len(items) >= 32 {
			break
		}
		item := object(raw)
		items = append(items, map[string]any{
			"callId": stringValue(item["call_id"]), "capability": stringValue(item["capability"]),
			"status": stringValue(item["status"]), "errorCode": stringValue(item["error_code"]),
		})
	}
	return items
}

func jsonPayloadPresent(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case json.RawMessage:
		trimmed := bytes.TrimSpace(typed)
		return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
	case []byte:
		trimmed := bytes.TrimSpace(typed)
		return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
	default:
		return true
	}
}

func browserDiagnosticMediaPrompt(row map[string]any) map[string]any {
	result := map[string]any{
		"id":                stringValue(first(row, "id")),
		"mediaIntentId":     stringValue(first(row, "media_intent_id")),
		"fluctlightId":      stringValue(first(row, "fluctlight_id")),
		"kind":              stringValue(first(row, "kind")),
		"mimeType":          stringValue(first(row, "mime_type")),
		"prompt":            jsonValue(row["prompt"]),
		"providerPrompt":    stringValue(first(row, "provider_prompt")),
		"submittedPrompt":   stringValue(first(row, "submitted_prompt")),
		"providerRequestId": stringValue(first(row, "provider_request_id")),
		"providerJobId":     stringValue(first(row, "provider_job_id")),
		"workflowId":        stringValue(first(row, "workflow_id")),
		"status":            stringValue(first(row, "status")),
		"qualityVerdict":    stringValue(first(row, "quality_verdict")),
		"correlationId":     stringValue(first(row, "correlation_id")),
		"createdAt":         stringValue(first(row, "created_at")),
	}
	for _, field := range []struct{ from, to string }{{"submitted_event_id", "submittedEventId"}, {"submitted_at", "submittedAt"}} {
		if value, exists := row[field.from]; exists && stringValue(value) != "" {
			result[field.to] = value
		}
	}
	if value, exists := row["model_run"]; exists {
		if modelRun, ok := value.(map[string]any); ok {
			result["modelRun"] = browserDiagnosticModelRun(modelRun)
		}
	}
	if value, exists := row["request_payload"]; exists {
		result["requestPayload"] = jsonValue(value)
	}
	for _, field := range []struct{ from, to string }{{"error_message", "errorMessage"}, {"failure_stage", "failureStage"}, {"workflow_status", "workflowStatus"}} {
		if value, exists := row[field.from]; exists && stringValue(value) != "" {
			result[field.to] = value
		}
	}
	if value, exists := row["attempt_count"]; exists {
		result["attemptCount"] = value
	}
	return result
}

// jsonValue preserves diagnostic JSON values such as the provider message
// array. objectValue is intentionally stricter for DTOs that require an
// object, but Prompt/Response are documented as arbitrary JSON payloads.
func jsonValue(value any) any {
	if value == nil {
		return map[string]any{}
	}
	switch typed := value.(type) {
	case json.RawMessage:
		var decoded any
		if json.Unmarshal(typed, &decoded) == nil && decoded != nil {
			return decoded
		}
	case []byte:
		var decoded any
		if json.Unmarshal(typed, &decoded) == nil && decoded != nil {
			return decoded
		}
	}
	return value
}

func browserCapabilityRequests(value any) []any {
	result := make([]any, 0)
	for _, raw := range array(value) {
		item := object(raw)
		result = append(result, map[string]any{
			"id": item["id"], "capabilityKey": first(item, "capability_key"), "title": item["title"],
			"description": item["description"], "rationale": item["rationale"], "desiredContract": item["desired_contract"],
			"sideEffectClass": first(item, "side_effect_class"), "priority": item["priority"],
			"fluctlightId": first(item, "fluctlight_id"), "sourceFactId": first(item, "source_fact_id"),
			"evidenceRefs": first(item, "evidence_refs"), "status": item["status"], "reviewNote": first(item, "review_note"),
			"reviewerActorId": first(item, "reviewer_actor_id"), "capabilityVersion": first(item, "capability_version"),
			"revision": item["revision"], "aggregateCount": first(item, "aggregate_count"), "createdAt": first(item, "created_at"), "updatedAt": first(item, "updated_at"),
		})
	}
	return result
}

func browserProviderPreflight(value map[string]any) map[string]any {
	result := map[string]any{
		"role":      value["role"],
		"available": value["available"],
	}
	if version, exists := value["capability_version"]; exists {
		result["capabilityVersion"] = version
	}
	if value["cleared"] == true {
		result["cleared"] = true
	}
	return result
}
