---
paths:
    - apps/core-go/internal/core/wardrobe_preparation_failure.go
    - apps/core-go/internal/core/wardrobe_preparation.go
    - apps/core-go/internal/core/owner_inventory_requests.go
    - apps/core-go/internal/workflow/wardrobe.go
    - apps/core-go/internal/httpapi/browser/wardrobe_errors.go
---

# Wardrobe Failure Feedback Contract

Wardrobe preparation and Owner outfit failures must name the boundary that
actually failed. Task/attempt/command identity, committed inventory, recovery
and diagnostic ownership are unchanged by classification.

## Preparation failure classification

Signatures:

- `providerAssignmentLookupError(role, err)` (`provider.go`) wraps the
  assignment query; `providerRoleUnassignedError` marks only that query's
  `pgx.ErrNoRows`; `providerRoleLookupReadError` keeps other read failures.
- `wardrobeContextReadFailure(stage, err)` wraps fixed pre-model reads. Stages
  are code-owned labels: `resource`, `effective_profile`, `persona_detail`,
  `life_snapshot`, `wardrobe_items`, `wardrobe_revision`, `wardrobe_plans`.
- `wardrobePreparationFailure(err) (code, reason)` fills the persisted
  preparation `error_code` / `result.failure_reason`.

Rules:

- Wrappers preserve `Unwrap`, `errors.Is/As`, role and the bounded original
  cause. They never copy raw SQL, arbitrary IDs or secrets into failure prose.
- `wardrobe_provider_unconfigured` only for the exact missing role binding;
  `wardrobe_provider_assignment_unavailable` when the configuration read
  failed; `wardrobe_preparation_context_failed` names the actual read stage.
- Cancellation stays cancellation. Storage/read deadlines are not model
  timeouts. Real model timeout, truncation, missing plan, invalid schema and
  invalid JSON keep their own codes. Unknown causes (including bare historical
  `no rows`) get neutral guidance; never guess model setup.
- Recovery clears only the previous attempt's `result.failure_reason` on the
  current preparation; workflow/model history keeps the original failure.
  Committed inventory resumes with selection only; success must not keep a
  stale failure banner or regenerate committed items.
- Outcomes keep human/model prose in `reason` and machine identifiers in
  `reason_code`. The wardrobe Activity projects only `reason_code` to
  `LifecycleDiagnostic.ReasonCode` (historical results without it use
  `wardrobe_preparation_settled`). Prose never enters the machine field.

| Evidence | Product result |
| --- | --- |
| Typed missing role binding | configure that model purpose |
| Role query connection/deadline error | configuration read unavailable; no timeout claim |
| Typed persona/Life/wardrobe read error | that read step failed before the model |
| Plain/historical bare SQL or no-rows error | unknown preparation failure |
| Model timeout/schema/plan/JSON failure | specific owning code kept |

## Owner outfit conflicts

Owner outfit admission and execution revalidation report the actual failed
precondition with stable codes:

- `outfit_profile_not_found` (404) vs `outfit_profile_mismatch` (409);
  another profile's outfit → `outfit_scope_mismatch`; stale versions →
  `outfit_revision_conflict` / `wardrobe_revision_conflict`.
- Member checks distinguish archived, non-wearable, saved-slot mismatch,
  unavailable, not-held and unverified-source causes.
- Execution receipts keep the exact code and code-owned message; never
  relabel as a model failure.
- Shared outfits, borrowed items and already-worn items with unknown ownership
  remain eligible.
- Admission rejection creates no request or fact and changes neither the saved
  outfit nor current wearing.

## Tests

`r20_wardrobe_failure_test.go` (typed assignment vs ordinary DB errors, stages,
`Is/As`, deadlines, historical errors, terminal codes),
`owner_outfit_conflict_test.go` (each cause, unchanged state, eligible cases;
disposable PostgreSQL), browser `wardrobe_errors_test.go`, and web
`r20-failure-presentation.test.mjs` (stable codes and task identity first).
Skipped DB cases are not persistence acceptance
([Quality guidelines](quality-guidelines.md)).

## Related

- [Life & world](fluctlight-life-world-contract.md) (wardrobe domain)
- [Provider](fluctlight-provider-contract.md) (role assignment)
- [Diagnostics](fluctlight-diagnostics-contract.md)
