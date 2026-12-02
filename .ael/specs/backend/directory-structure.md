---
paths:
    - apps/core-go
    - packages/core-client
    - packages/browser-client
    - infra
---

# 迁移审阅说明

目录示意中的 Vue/Vite 是旧宿主称谓。apps/web 的现行框架由 React shadcn 契约和 frontend/index 定义；Go Core 与唯一浏览器边界的分层规则继续有效。

依据：.trellis/spec/frontend/react-shadcn-contract.md#sha256=77662cf4db25cc6778e20da2caf45d4dbacb476506361fcb5db51518dde13eea; .trellis/spec/frontend/index.md#sha256=f44520b6da12d7178e0eaf5ac5b68fc734a8436bd0dd9702c3915ce44b889b66

## 保留的原文

# Backend Directory And Module Structure

## Actual Layout

```text
apps/core-go/internal/httpapi/browser/
  auth.go                         Cookie/CSRF/CORS transport
  routes.go                       browser routes and request validation
  dto.go                          explicit browser DTO mapping
  ndjson.go                       incremental stream translation
apps/core-go/internal/httpapi/
  browser_backend.go              direct App/Repository operation adapter
apps/core-go/
  cmd/api/                       Go Core API composition root
  cmd/worker/                    Go Temporal Worker composition root
  cmd/migrate/                   Go PostgreSQL migration runner
  internal/config/               startup and service identity
  internal/core/                 PostgreSQL repository and Core wire models
  internal/httpapi/               snake_case internal HTTP handlers
packages/core-client/            generated/reference Core contract client
packages/browser-client/         Browser OpenAPI artifact and generated client
apps/web/                        Vue/Vite static assets served by Nginx
infra/compose/                   Core, Worker, browser boundary and middleware deployment
infra/acceptance/                disposable Compose and public-boundary checks
```

`apps/core-go/internal/httpapi/browser` is the only public browser boundary runtime. The former Node browser boundary tree,
its Dockerfile, tests, package importer, and generator entrypoint are deleted;
do not restore them as a compatibility entrypoint or rollback service.

## Module Boundaries

- Go browser boundary packages may depend on the standard library and transport-neutral
helpers only. They must not import PostgreSQL, Redis, S3, Temporal, Core
  internals, domain repositories, or semantic policy modules.
- Go Core owns domain state, authorization, persistence, provider calls, and
  Worker activities. Its transport adapters map HTTP DTOs to application
  interfaces and never expose raw database rows.
- Browser OpenAPI is generated beside its committed artifact in
  `packages/browser-client/scripts`; root generation updates the artifact and
  generated client together.
- The Web service is the only public container entry; Nginx proxies public browser
  paths to Core and no standalone browser-boundary service/image exists.
- `apps/core-go` is the sole Core/Worker runtime and the only writer for the
  PostgreSQL domain tables.

## Adding Backend Behavior

- Put browser validation, status selection, and DTO mapping in the explicit Go
  route that owns the operation; do not add a generic Core path proxy.
- Put domain rules and durable writes in the owning Go Core module; do not
  duplicate them in the browser boundary.
- Keep external provider/storage/workflow calls behind their existing Core
  adapters and preserve cancellation and bounded error mapping at transport
  boundaries.
- When adding a browser operation, update the OpenAPI artifact, generated
  client, Go route inventory, and public acceptance coverage in one change.

## Naming And Boundaries

Use Go `camelCase` identifiers for local values, browser JSON camelCase, Core
JSON snake_case, opaque session cookies, and explicit `internal/*` endpoints.
Public browser requests must never receive credentials, raw provider payloads,
database rows, workflow internals, or unbounded error details.
