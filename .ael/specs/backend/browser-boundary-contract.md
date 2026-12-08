---
paths:
    - apps/core-go/internal/httpapi/browser
    - apps/core-go/internal/httpapi/browser_backend.go
    - apps/core-go/internal/httpapi/browser_media_upload.go
    - packages/browser-client
---

# Browser Boundary Contract

`apps/core-go/internal/httpapi/browser` is the only public browser boundary. It
runs in the Core API process (`browser.New(browser.Options{Backend,
TrustedOrigin, SecureCookies})`) and calls the Core App through the in-process
`browser.Backend` (`browser_backend.go`). It owns browser transport, cookies,
CSRF, validation and DTO mapping — never domain state, persistence, workflows or
semantic policy. This is the single home for the NDJSON stream rules,
disconnect-vs-cancel and cookie/CSRF/origin rules; other specs link here.

## Structure

- `Backend` exposes direct operations (`DoJSON`, `DoAny`, `DoValue`,
  `StreamTurn`, `Media`, ...). It never exposes URLs or HTTP clients, and no
  browser request is turned into a second HTTP request. Architecture tests
  reject `http.Client`, `http.NewRequest` and Core URL forwarding
  (`browser_backend_architecture_test.go`).
- The `browser` package imports no PostgreSQL, Redis, Temporal, S3, Core
  internals, repositories or semantic modules.
- Public paths: `/health/live`, `/health/ready`, `/auth/*`, `/api/*`.
  `/internal/*` stays behind the service key and is not a browser path.
- Browser JSON is camelCase, Core JSON snake_case. Each route maps fields
  explicitly (`dto.go` and the route); no recursive field guessing, no generic
  `/internal/*` proxy, no hand-written duplicate DTOs in the web app.
- `packages/browser-client/openapi.json` and its generated client change in the
  same commit as the Go route. `openapi_inventory_test.go` and the route matrix
  tests keep the artifact and the Go route inventory in parity.

## Request validation

- Validate IDs, required text, cursor/query shape, body JSON types and lengths
  in the owning route before calling Core. Invalid input returns a stable 400
  (or the route's documented 422) and Core is not called.
- Unknown fields are rejected, including null-valued ones; subject/Actor
  identity is always server-owned. Example: the Owner background editor
  (`PUT /api/fluctlights/:id/actor-user-background`) accepts exactly the 19
  keys Core supports (`routes.go` field list), all nullable;
  `meeting_confirmed` is boolean, others 1–1024 code-point strings; reason
  1–500 code points; operation `correct|change`; CAS by
  `expectedCurrentFactsRevision` (the Actor-context `expectedContextVersion`
  never substitutes for it).

## Cookies, CSRF, origin

- Session cookie `fluctlight_session`: opaque, `HttpOnly`, `SameSite=Lax`,
  `Secure` per configuration. CSRF cookie `fluctlight_csrf`: random 32 bytes,
  readable by JS, 24 h, re-issued on any response that lacks it and rotated on
  login, logout and password change.
- Every state-changing request needs an Origin that is an exact member of the
  trusted list **and** `X-CSRF-Token` equal to the CSRF cookie (constant-time).
  Missing/`null` Origin, any other origin or a missing token → 403
  `invalid_origin`, before Core is called.
- CORS and preflight echo only the matched request origin, with credentials;
  never the configured list. Origin list rules:
  [Configuration](fluctlight-configuration-contract.md). Session semantics:
  [Auth](fluctlight-auth-contract.md).

## NDJSON turn stream

`POST /api/conversations/:conversationId/turn` responds with
`application/x-ndjson`. Browser frame: `{type, turnId, sequence, payload}`,
types `candidate_preview | token | message | media | completed | error |
heartbeat` (Core `action_result` becomes `message`/`media`).

- The translator (`ndjson.go`) reads Core frames incrementally across arbitrary
  byte/UTF-8 boundaries (frame cap 4 MiB), validates each envelope, and emits
  one turn ID with a gap-free consecutive sequence and exactly one terminal (`completed` or
  `error`). Nothing is written after the terminal.
- Invalid JSON/schema, a skipped/repeated sequence or foreign turn ID, hidden payload keys or an
  incomplete stream become one bounded `error` frame (codes such as
  `core_stream_invalid`, `core_sequence_invalid`, `hidden_core_payload`,
  `core_stream_incomplete`). Application error codes pass through an
  allowlist; unknown codes fall back to a generic message.
- Never forwarded: perception/appraisal, hidden reasoning, raw Provider chunks,
  credentials, DB rows, workflow/media-intent IDs. `completed` carries only
  browser-visible message IDs.
- Heartbeats change no state.

### Disconnect vs cancel

- Browser abort/disconnect only stops the in-process observer and suppresses
  further writes. The accepted turn keeps running in the Worker, and the
  request context never reaches the Worker or Provider.
- Only the authenticated, CSRF-checked
  `POST /api/conversations/:conversationId/turn/:turnId/cancel` requests
  Provider/Temporal cancellation. Core semantics: [API](fluctlight-api-contract.md).

## Errors and media

- Map Core errors by code/status table, never by message text. Responses carry
  a stable code and message, never stacks or Provider bodies.
- Core error `details` are untrusted: `error_safety.go` keeps bounded JSON
  (depth 4, 32 entries, 1024-char strings) and drops credential, secret,
  token, password, prompt, reasoning, stack and raw-response keys.
- Media is streamed from the Core grant only for the granted
  object/version/range, with allow-listed headers and `no-store` caching. No
  bucket/object keys or credentials leave Core. A grant failure or a successful
  status with no body is a bounded `media_unavailable`; bad ranges return 416.
  An expired grant is never silently re-minted.

## Tests

`internal/httpapi/browser/*_test.go`: route matrix, OpenAPI inventory,
`ndjson_test.go` (split frames, UTF-8, sequence, single terminal, hidden
payloads, abort), `trusted_origins_test.go`, `error_safety` via route failure
tests, media header/nil-body tests. Run `go test -race` for the package and
regenerate the browser client (`pnpm generate`) when routes change.

## Related

- [API](fluctlight-api-contract.md) — Core-side turn, cancel, retry, workflow controls.
- [Auth](fluctlight-auth-contract.md), [Configuration](fluctlight-configuration-contract.md)
- [Media](fluctlight-media-contract.md) — grants and object storage.
- [Command receipt / draft recovery (web)](../frontend/command-receipt-draft-recovery.md), [State management (web)](../frontend/state-management.md)
