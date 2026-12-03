---
paths:
    - apps/core-go
    - packages/core-client
    - packages/browser-client
---

# Backend Quality Guidelines

Cross-cutting rules for every backend change. Topic rules live in their own
specs; this file says once what applies everywhere.

## Before you change code

- Decide whether the change touches persisted state, an API/stream contract,
  a background workflow, or model input — then read that spec
  ([Persistence](fluctlight-persistence-contract.md),
  [API](fluctlight-api-contract.md) / [Browser boundary](browser-boundary-contract.md),
  [Workflow](fluctlight-workflow-contract.md),
  [Prompt composition](prompt-composition-contract.md)).
- Read the route and its web consumer before changing a payload.
- Keep the env defaults in `infra/compose/fluctlight.env.example` and
  `internal/config` in step ([Configuration](fluctlight-configuration-contract.md)).
- Design the failure path as carefully as the success path.

## Required

- Validate input at the boundary; map fields explicitly; authorize from the
  resolved session Actor, never a browser-supplied ID.
- Go Core is the only domain writer; no external I/O inside a transaction.
- Internal Tool calls follow [Tool availability](tool-availability-contract.md):
  ordinary domain preconditions become truthful handled receipts; real
  transaction/Provider/cancel/ownership failures stay errors.
- Capacity thresholds on internal reference/frozen context are advisories:
  keep complete valid data through every copy/codec/settlement path. Removing a
  front-door check alone can leave a silent truncation elsewhere. Keep
  authorization, integrity and schema validation separate.
- No app-level token caps on model input
  ([Prompt composition](prompt-composition-contract.md)).
- Diagnostics are best-effort and outside business transactions
  ([Diagnostics](fluctlight-diagnostics-contract.md)).

## Forbidden

- Restoring a Node browser gateway, a second public entry, a second database,
  queue or workflow runtime.
- Model, ComfyUI, PostgreSQL, Redis, MinIO or Temporal calls from browser code
  or browser route handlers.
- Completing a job/event with an expired or foreign lease owner.
- Changing browser event names or JSON fields without the OpenAPI artifact,
  generated client and Go route tests in the same change.
- Logging passwords, setup/session tokens, service keys or Provider secrets;
  committing private deployment data.
- **Committing images** of any kind (screenshots, fixtures, baselines), including
  edits to existing ones. Screenshots, logs, runtime libraries and backups stay
  outside the repository; never bypass `scripts/check-no-images-in-commit.mjs`.

## Verification

```bash
gofmt -l apps/core-go
go -C apps/core-go vet ./...
go -C apps/core-go test -race ./internal/httpapi/browser/... ./<changed packages>/...
pnpm generate && pnpm typecheck && pnpm test   # when a browser contract changed
```

- PostgreSQL-backed tests run only against an isolated disposable database;
  never a shared or production one unless a task explicitly authorizes a real
  regression run and records the records it created. A skipped DB test is not
  evidence.
- **Fixture, unit and mocked-Provider tests do not prove live model or live
  Core behaviour.** Do not claim real-model, real-Temporal or deployed
  acceptance from them; say what was and was not run.
- Review the whole browser → boundary → Core path for API changes: normal and
  failure responses, stable codes, cookie/CSRF, stream terminal errors, media
  Range, cancellation.
- For Goal Agent recovery, test actual Agent admission and native-loop
  progress, not only timers or prompts; a stalled cycle must close even if the
  Provider ignores an empty Tool catalog.

## Related

- [Directory structure](directory-structure.md), [Release](release-contract.md)
- [Frontend quality](../frontend/quality-guidelines.md)
