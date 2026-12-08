---
paths:
    - apps/core-go/cmd/setup-token
    - apps/core-go/internal/core/crypto.go
    - apps/core-go/internal/httpapi/browser/auth.go
    - apps/core-go/internal/httpapi/domain.go
---

# Fluctlight Auth Contract

One Owner Human account per deployment. Go Core owns accounts, sessions and
authorization; the in-process browser boundary only carries the opaque session
cookie and CSRF token (transport rules: [Browser boundary](browser-boundary-contract.md)).
The Actor/Participant schema may represent more Humans later; multi-account
behaviour is out of scope.

## Surface

```text
POST /auth/setup          setupToken + password -> Owner + session
POST /auth/login          password -> session
POST /auth/logout         revoke current session (cookie cleared even if revoke fails)
POST /auth/revoke-all     revoke every session of the Owner
POST /auth/password       change password; revokes all sessions
GET  /auth/session        {authenticated, actorId}
GET  /auth/setup-status   whether setup is still available

go run ./cmd/setup-token [-expires-minutes N]   (1..1440, default 30)
```

Records: `owner_accounts` (human_actor_id, Argon2id credential_hash, parameters,
credential_revision), `auth_sessions` (id, token_hash, human_actor_id,
expires_at, last_seen_at, revoked_at), `owner_setup_tokens` (token_hash,
expires_at, consumed_at). Auth actions write an audit row (`authAudit`).

## Invariants

- No default username/password. `cmd/setup-token` is the only way to mint a
  setup token: it prints the plaintext once and stores only its SHA-256 digest.
- Setup runs in one transaction that locks `owner_accounts`, re-checks that no
  Owner exists, consumes the token with `FOR UPDATE`, creates the Human Actor,
  account and first session. Any failure creates nothing.
- Passwords are hashed with Argon2id (`golang.org/x/crypto/argon2`, PHC string
  format). Plaintext passwords, setup tokens and session tokens are never
  logged or persisted; sessions are stored as token hashes.
- Sessions are random opaque tokens, expire after 14 days, and are revocable.
  Login always creates a new session (no fixation).
- Password change rotates `credential_revision` and revokes all sessions in the
  same transaction.
- Core resolves the session to the Human Actor and authorizes every
  command, query and media grant from that Actor. A browser-supplied Actor ID is
  never authority.
- `/internal/*` HTTP handlers additionally require the service key header
  (`X-Fluctlight-Service-Key`); the service key never replaces the Human session.
- No anonymous mode, automatic Owner, default credential or localhost trust.
- Session resolution has a 3 s lookup deadline. The `last_seen_at` touch is
  non-authoritative: 150 ms deadline, at most once per 5 minutes per session,
  and its failure never fails the read.
- A Core/DB failure during `GET /auth/session` returns 503
  `session_service_unavailable` and keeps the cookie; only a real
  unauthorized result clears it. There is no boundary-local session cache.

## Error matrix

| Condition | Result |
| --- | --- |
| Setup token missing/invalid/expired/consumed, or Owner exists | `setup_unavailable`; nothing created. |
| Password shorter than 6 or wrong | Generic 401 `authenticated:false`; no account/hash detail. |
| Session absent/expired/revoked | Unauthenticated; cookie cleared. |
| Mutation without valid CSRF + trusted Origin | 403 `invalid_origin` before Core is called. |
| Password change fails | 403 `password_change_failed`. |
| Revoke-all fails | 403 `revoke_failed`. |

## Tests

Cover one-time setup (including concurrent double submit), expiry, Argon2id
verify/hash, session revoke/revoke-all, password change revoking sessions,
Actor-spoofing rejection and cookie/CSRF flags. Browser route matrix:
`internal/httpapi/browser/route_matrix_test.go`.

## Related

- [Browser boundary](browser-boundary-contract.md) — cookies, CSRF, origin.
- [Configuration](fluctlight-configuration-contract.md) — trusted origins, secure cookies, service key.
