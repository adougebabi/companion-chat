---
paths:
    - apps/core-go/internal/capability
    - apps/core-go/internal/core/tool_recovery.go
    - apps/core-go/internal/core/tool_business_recovery.go
    - apps/core-go/internal/core/tool_semantic_recovery.go
    - apps/core-go/internal/core/tool_execution.go
    - apps/core-go/internal/core/tool_execution_ledger.go
    - apps/core-go/internal/core/kev_tools.go
    - apps/core-go/internal/core/capability_catalog_purposes.go
    - apps/core-go/internal/core/domain_plugins.go
    - apps/core-go/internal/core/conversation_publication_policy.go
---

# Tool Availability Contract

## Scope

Every installed Tool (built-ins listed in `formalToolAdapterInventory`, plus
the private Writer `reply.image.request`), called directly or natively, in
both capability runtimes. A Tool call must always produce a usable receipt;
program-recoverable input/state conditions become warnings, not failures.

## Signatures

- `capability.NormalizeInvocation(ctx, inv, definition)` — validates the
  trusted envelope, repairs fresh model argument representation, freezes a
  no-effect marker for unresolved semantic input. Prepared invocations keep
  their frozen argument identity.
- `handledCapabilityResult(inv, code, disposition, output)`,
  `withHandledCapabilityPreparation(...)`.
- `recoverToolBusinessResult(inv, result, err)` — classifies typed domain
  sentinels and the closed exact-code tree in `tool_semantic_recovery.go`.
- `capability.catalog({names?: string[]})`.

## Disclosure: baseline, preselection and catalog

Current code (`kev_tools.go`):

- The executor table is always the Agent's full authorized installation
  (plus `capability.catalog` on utility surfaces). Disclosure is a separate
  run-local state applied to prompt assembly, diagnostics and every physical
  request through per-call `model.WithTools`.
- First-call tools = public baseline (`conversation.reply`,
  `capability.catalog`, `moment.publish`, intersected with the installation)
  + the Agent's `MandatoryTools` + this turn's preselected tools (conversation
  cognition only; see
  [System One](system-one-decision-contract.md#toolsselect--chat-tool-preselection)).
  The baseline is established even when System One is disabled or failing.
- `capability.catalog` with `names` omitted/null/`[]` returns the full
  authorized directory `items:[{name, purpose}]` (purposes from
  `capabilityDirectoryPurposes`, custom tools use their Description), with no
  schemas and no loading. The model-facing instruction uses `{"names":[]}`.
- With names, the whole request is validated first; available names return
  full `parameters` and are loaded into the next native tools list,
  replacing the previous optional window (`tool_selection_window_replaced`).
  Unknown/foreign/private names come back as typed `unavailable`; disabled
  domain tools as `disabled/domain_plugin_disabled`; without a run context
  `tool_run_context_required`. Loading never executes anything.
- System One does not veto an explicitly named tool: named loads are admitted
  as `catalog_fallback/explicit_request`. A real config revision/enablement
  change after loading revokes the optional window (`tool_selection_changed`,
  sticky until a fresh named request); an unreadable settings snapshot is
  `settings_unavailable`, not a change.
- Private Goal/VisualIdentity tools, the Planner and the Writer
  (`conversation_reply`) bypass directory selection; tool-free tasks keep zero
  tools.
- Disclosure never gates execution: an installed current-scope Tool remains
  executable; only an uninstalled name is rejected. Installed scope and
  actor/resource authority are checked independently by `ExecuteTool`.

Planned (T-290): a query-all tool returns every authorized tool with its
schema (no window cap) while the first call still carries a preselected batch.
Code comments still mention "baseline + up to 8 requested", but no cap is
enforced in `kevRunSelection.load`.

### Discovery no-progress (private conversation)

The conversation physical-request policy watches the trace:
- two consecutive identical successful named loads with no unavailable entries
  → `capability.catalog` is excluded for the next physical request (loaded
  tools and reply stay available; any query/action restores discovery);
- three identical successful loads, or three identical discovery results
  (including unavailable-name or empty-directory results) → stop before the
  next physical call with non-retryable `tool_discovery_no_progress`.
This chooses no business action and forces no consent; an ignored tool-list
restriction must not run to the iteration limit.

## Domain plugins (`plugins.domains`)

Image and Moment default to enabled when the setting is absent. Installed but
disabled differs from uninstalled in directory and named results; disabled
schemas are not offered for new work. A run keeps the settings captured for
it. Accepted media intents still reconcile/retry and an accepted visual seed
may finish its derivatives; a durable receipt is replayed before a new
disabled call is rejected. Historical reads, hide/restore and committed
receipts remain available; new Owner posts/comments/reactions/suggestions and
Studio image jobs are gated. Moment text has no Image dependency. System One
cannot grant a disabled domain, and its own disabled state disables nothing.
Health is `not_checked` until a real service check exists.

## Handled (no-effect) receipts

- `handled` = processed with no committed requested effect. Output carries
  `handled=true`, `effect_applied=false`, `mutation_committed=false`,
  `warning_code`, `disposition`; ErrorCode empty, Go error nil. Never
  manufacture facts, judgments, media, delivered messages or success.
- Recover only during read-only/Prepare processing or after business
  savepoint rollback; `ExecuteTool` isolates linked-attempt admission and
  domain writes in that savepoint, then commits a technical ledger receipt. An
  attempt claimed before the Tool settles suppressed/requeue without a failure
  count; never left running, marked succeeded or newly created to explain a
  no-effect receipt.
- Both runtimes check the prepared marker before execution and after a fresh
  preparer returns; cancellation wins. Model arguments cannot supply identity,
  snapshot, prepared payload or private claims.
- Representation repair: explicit defaults, schema-matching JSON container
  decoding (never user-text rewriting), unambiguous scalar/enum forms,
  omission of null optional non-nullable fields and of extra fields on closed
  schemas. Missing meaning is never guessed. Required = key presence; nullable
  unions decide whether null is valid. The 64 KiB argument and ActionOutcome
  thresholds are advisory warnings; full valid values are kept.
- Stale-state recovery returns `awaiting_state` with `refresh_context` (and
  `refresh_reply` where relevant) so the next request sees current refs.
- Optional reply hints/draft pointers reconcile to Core-owned facts with
  `reply.evidence.reconciled` / `reply.draft.reconciled` diagnostics and a
  `reply_draft_hint_ignored` warning (see
  [Reply publication](reply-publication-contract.md)). Planner metadata binding
  and optional Goal Review handling are in
  [Goal planner](goal-planner-contract.md) and
  [Goal evaluation](goal-evaluation-contract.md).

## Error matrix

| Condition | Receipt / effect |
| --- | --- |
| Valid nullable null, default or unambiguous form | Normalize, warn, continue |
| Missing meaning, ambiguous target, no record, already achieved | handled needs_input/no_results/no_change |
| Domain CAS/source version changed | handled awaiting_state + refresh |
| Duplicate wear/use/habit, redundant removal | Deduped no-op |
| Foreign actor/resource, forged/expired private claim | Real refusal; never guess authority |
| Cancellation, real Provider/DB/network failure | Truthful failure, rollback |
| Committed failed media/action outcome | Real failure kept, never relabelled |
| Same command identity, conflicting payload | Original receipt; no second effect |
| Named catalog request with foreign/private name | Typed unavailable for it; valid names load |

Wrong: turn `failed` into `completed`, return empty success after a DB error,
or rely on a scripted ToolCall whose schema was never sent. Correct: recover
closed business conditions after rollback as handled, keep real errors, and
check the actual outgoing `tools` before a fixture returns a call.

## Tests

`capability/handled_test.go`, `capability/argument_normalization_test.go`,
`tool_availability_*_test.go`, `capability_catalog_listing_test.go`,
`capability_catalog_authority_test.go`, `kev_three_tool_test.go`,
`domain_plugins_test.go`, `domain_plugins_integration_test.go` (isolated PG),
`r6_wear_contract_test.go`, `r8_recovery_test.go` (discovery no-progress),
`formal_tool_adapter_e2e_test.go`. Label inventory, pure, controlled-Provider,
PG and live checks separately; see [quality guidelines](quality-guidelines.md).

## Related

- [System One decisions](system-one-decision-contract.md)
- [Provider](fluctlight-provider-contract.md)
- [Media capture plan](media-capture-plan-contract.md) — media subject references
- [Structured turn](structured-turn-contract.md) — `NormalizeModelArguments`
