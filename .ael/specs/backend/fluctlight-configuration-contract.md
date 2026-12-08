---
paths:
    - apps/core-go/internal/config
    - apps/core-go/internal/platform/crypto
    - apps/core-go/internal/core/settings.go
    - apps/core-go/internal/core/configuration_catalog.go
    - apps/core-go/internal/core/configuration_commands.go
    - infra/compose/fluctlight.env.example
---

# Fluctlight Configuration Contract

Configuration has exactly two authorities: the startup environment (`.env` /
process env) and PostgreSQL system settings. There is no Vault/KMS, secrets
service, per-record data key or key ring.

## Startup environment (`internal/config`)

| Variable | Rule |
| --- | --- |
| `CORE_GO_DATABASE_URL` (fallback `DATABASE_URL`) | Required, `postgresql://` URL. |
| `FLUCTLIGHT_CORE_SERVICE_KEY` | Required; `/internal/*` service identity. |
| `FLUCTLIGHT_SETTINGS_KEY` | Required; the single AEAD key for sensitive settings. |
| `FLUCTLIGHT_TRUSTED_ORIGIN` | Comma list of exact browser origins (below). |
| `FLUCTLIGHT_SECURE_COOKIES` | Explicit bool wins; otherwise `false` if any trusted origin is `http://`. |
| `S3_ENDPOINT/REGION/BUCKET/ACCESS_KEY/USE_SSL` | Defaults `http://minio:9000`, `us-east-1`, `fluctlight-media`, `fluctlight`; `S3_SECRET_KEY` required. |
| `REDIS_URL`, `TEMPORAL_ADDRESS`, `TEMPORAL_NAMESPACE`, `CORE_GO_LISTEN_ADDRESS` (`:8080`), `FLUCTLIGHT_DIAGNOSTIC_DEBUG_READ` | Optional. |

Startup values are not editable through the browser and are never copied into
system settings. A missing/invalid required value fails startup with the
variable name only, never its value.

### Trusted origins

`config.ParseTrustedOrigins` trims each entry and validates it as an HTTP(S)
origin (localhost, IPv4, bracketed IPv6, optional port). Empty entries,
credentials, non-root paths, query/fragment, wildcards and bad hosts/ports fail
startup with the one-based entry index. Matching is exact membership (no
substring/suffix); CORS echoes only the matched request origin, never the list.
Enforcement: [Browser boundary](browser-boundary-contract.md).

## System settings

- Runtime-editable values — Provider endpoints/keys/models, role bindings,
  workflow/media/cognition policies, product options — live in PostgreSQL.
- Sensitive values are AES-GCM ciphertext + nonce with the purpose as AAD,
  keyed by `FLUCTLIGHT_SETTINGS_KEY`. No custom crypto. A missing or wrong key
  rejects the sensitive operation; there is never a plaintext or env fallback.
- Secrets are write-only: views expose `configured` and safe timestamps only.
  Omitted, empty or masked values never overwrite a secret; clearing is an
  explicit operation. Replace and clear in one request is rejected.
- Decrypted values exist only inside the Go Provider adapter call; they never
  reach the browser, prompts, diagnostics, logs, errors or DTOs.
- Changes are Owner-only and audited by purpose/field/time/result without
  secret content.
- Backup = application data + `.env`. Losing the settings key means
  re-entering Provider secrets; other data is unaffected.

## Versioned writes and submission recovery

- `PUT /api/settings` and Provider endpoint/role writes carry
  `expectedVersions` and an `idempotencyKey` (non-empty, untrimmed, <= 256 bytes).
  `configuration_revisions(resource_key, revision)` tracks `secret:<purpose>`,
  `endpoint:<id>`, `binding:<role>` and survives deletion. Status checks and
  timestamps do not bump revisions.
- Admission and effect are serialized by one advisory lock
  (`owner-configuration`). Check the Owner/key digest before CAS.
- An endpoint save CASes every binding it would delete, including one attached
  concurrently. Model discovery runs outside the transaction; binding
  admission re-checks role, endpoint and credential revisions.
- `GET /api/configuration-catalog` returns stored/effective values and their
  source. `GET /api/configuration-commands/by-key` returns only a safe committed
  receipt. `POST .../recover` resumes accepted post-save work (wake-up
  re-arming) without replaying credentials. `POST .../cancel-unaccepted`, under
  the same lock, returns `committed` for an existing receipt (never undone) or
  records a `cancelled` receipt so late admission and replay fail with
  `configuration_command_cancelled`. A by-key 404 alone never proves
  non-admission.
- Receipts and audits carry resource names and versions, never plaintext;
  an uncommitted secret must be re-entered by the user.
- Known Provider validation failures cross the browser boundary as 422, not a
  generic 502. Unconfigured and failed configuration are distinct states; a
  saved connectivity check does not claim that generation works.
- Model input has no app-level token cap — see
  [Prompt composition](prompt-composition-contract.md).

## Error matrix

| Condition | Result |
| --- | --- |
| Malformed key or versions | Reject before mutation. |
| Same key, different body | 409 `idempotency_conflict`. |
| Stale setting/secret/binding/endpoint version | 409 `revision_conflict`; client keeps draft. |
| Model directory returns an unknown envelope | Explicit error, not an empty list. |
| Settings committed, wake-up re-arm failed | `recover` finishes the original work; credentials not re-saved. |

## Related

- [Auth](fluctlight-auth-contract.md), [Browser boundary](browser-boundary-contract.md)
- [Persistence](fluctlight-persistence-contract.md) — transactions, idempotency ledger.
- [Command receipt / draft recovery (web)](../frontend/command-receipt-draft-recovery.md)
