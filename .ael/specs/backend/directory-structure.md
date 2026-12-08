---
paths:
    - apps/core-go
    - packages/core-client
    - packages/browser-client
    - infra
---

# Backend Directory Structure

```text
apps/core-go/
  cmd/api/                 API composition root (Core HTTP + in-process browser boundary)
  cmd/worker/              Temporal Worker, dispatcher, outbox publisher/consumers
  cmd/migrate/             explicit schema migration
  cmd/setup-token/, cmd/backupctl/, cmd/system-one-config/, ...   one-shot operator tools
  internal/core/           domain App, repositories, capabilities, Provider adapters
  internal/workflow/       Temporal workflows/activities, dispatch, reconciliation
  internal/httpapi/        /internal/* handlers + browser_backend.go adapter
  internal/httpapi/browser/  the only public browser boundary (routes, auth, DTO, NDJSON)
  internal/migrations/     embedded schema installers and ledger runner
  internal/ai/, capability/, conversation/, config/, platform/, ...  shared packages
  test/                    cross-package integration tests
packages/core-client/      Core OpenAPI artifact + generated client
packages/browser-client/   browser OpenAPI artifact + generated client
apps/web/                  React/shadcn web app (served by its own container)
infra/compose/             deployment (Core, Worker, Web, PostgreSQL, Redis, MinIO, Temporal)
infra/acceptance/, infra/backup/, infra/release/   checks, backup drills, image release
```

## Boundaries

- `apps/core-go` is the only Core/Worker runtime and the only writer of the
  PostgreSQL domain tables. Do not restore a Node/Python runtime, a standalone
  gateway or a second public entry.
- `internal/httpapi/browser` imports only the standard library and
  transport-neutral helpers — never PostgreSQL, Redis, S3, Temporal, Core
  internals or repositories ([Browser boundary](browser-boundary-contract.md)).
- Domain rules and durable writes go in `internal/core` (or the owning
  package); transport layers map DTOs and never expose rows.
- External Provider/storage/workflow calls stay behind existing Core adapters.

## Adding backend behaviour

- Browser operation: explicit Go route + OpenAPI artifact + generated client +
  route inventory/matrix test, in one change. No generic `/internal/*` proxy.
- Naming: Go identifiers camelCase, browser JSON camelCase, Core JSON
  snake_case, explicit `/internal/*` endpoints.
- Background work: committed intent + workflow on the right queue
  ([Workflow](fluctlight-workflow-contract.md)).
- Schema change: new installer in `internal/migrations`
  ([Persistence](fluctlight-persistence-contract.md)).
