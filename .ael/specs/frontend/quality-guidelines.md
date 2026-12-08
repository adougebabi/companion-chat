---
paths:
    - apps/web/scripts
    - apps/web/test
    - apps/web/e2e
    - apps/web/nginx.conf
    - apps/web/vite.config.ts
    - apps/web/src/main.tsx
    - apps/web/src/random-id.mjs
    - apps/web/src/random-id.ts
    - apps/web/src/react-app/shared/ChunkLoadBoundary.tsx
    - apps/web/src/approved-ui/technical-entry-policy.mjs
    - apps/web/src/v3/scenarios
---

# Frontend quality guidelines

## Gates

Run from the repo root (or `node apps/web/scripts/...` when pnpm cannot chown):

| Command | What it proves |
| --- | --- |
| `pnpm --filter @fluctlight/web typecheck` | `tsc --noEmit` for the app (`allowJs`) and `tsconfig.ui.json` (src/ui-lab/e2e TS/TSX) |
| `pnpm --filter @fluctlight/web test` | Full jsdom suite (`scripts/unit-test.mjs`). `test:changed` (`unit-scope.mjs`) is a fast loop only, never acceptance |
| `pnpm --filter @fluctlight/web build` | `vite build` + `verify-product-build.mjs` (no fixture/QA markers in `dist/assets`) + `verify-react-stack.mjs` (no Vue deps/SFCs/retired paths, exactly one HTML entry and one `src/main.tsx` module, every product import resolves) |
| `pnpm --filter @fluctlight/web ui:gate` | Real-Chromium layout, interaction and approved visual baselines for the changed area (`scripts/ui-gate.mjs`, `e2e/impact-map.json`) |
| `node apps/web/scripts/check-technical-entry-policy.mjs` | Technical-detail entry inventory matches `approved-ui/technical-entry-policy.mjs` |

UI acceptance may be reported only when `ui:gate` returns `pass` (or
`not-applicable` with no UI change). `fail` and `unverified` (no browser, no
approved baseline, changed UI file without browser coverage) are reported as
not passed. `ui:gate:failed` results count at most as `unverified`. Visual
baselines live under the repo-root `.ui-baselines/` (not committed) and change
only through `ui:baselines approve --reason ...` after design review; never
re-record, loosen thresholds or delete assertions to go green. Details:
`docs/frontend-ui-quality.md`.

`scripts/verify-r9-controls.mjs` and `verify-r10-controls.mjs` are production
build Chrome audits (real Tab focus, icon geometry, transparent mobile hit
areas, 10px-outside probes) against fresh dist, an existing tab, or captured
GET replay; they never proxy writes and write evidence outside Git.

## Evidence rules

- **Fixture, jsdom, controlled-HTTP and UI-gate results do not prove live
  Core, PostgreSQL, Temporal, model, media or NAS behaviour.** Label such
  evidence as controlled; it never certifies a live run or an unopened page.
  (Backend equivalent: [backend quality](../backend/quality-guidelines.md).)
- jsdom class/CSS-text checks cannot certify geometry, computed borders,
  portaled menu placement or hit areas; measure in Chrome on the production
  dist. A zero-overflow page can still clip a child: measure the element.
- A successful build or a source regex is not behaviour coverage. Use DOM
  interaction tests on real controls and consumers: exact values, retained
  input, late responses, focus after step change, dialog close (Escape, X,
  Cancel), async failure/cancel, removed-route rejection.
- When an audit screenshot contradicts a prior fix, first rebuild current HEAD
  and reproduce the same route/state through `main.tsx`/`App.tsx`; record what
  already passes. A deployed-tab audit must identify the loaded hashed CSS/JS:
  an open SPA tab can run a previous release.
- Do not commit images (screenshots, baselines, generated art, SVG); the
  pre-commit hook `scripts/check-no-images-in-commit.mjs` enforces this.
  Reports carry text and geometry only.

## Fixtures and mock modes

`v3/scenarios` installs an API interceptor only when `VITE_API_SCENARIOS=1`
(`dev:mock`); `dev:mobile-mock` serves Vite and an HTTP fixture on loopback.
Neither proxies to Core, models or image services. Production builds must not
contain fixture stores, seeds, debug writers or QA pages; an unimplemented
fixture API fails a browser check rather than passing as empty data.

## Forbidden patterns

- Restoring Vue/Pinia/Reka, a second HTML/QA entry, or the deleted root `src/`
  entry as a fallback.
- Unescaped HTML interpolation of user/provider/diagnostic text; raw objects
  rendered implicitly instead of through an explicit bounded JSON disclosure.
- Polling while the page is hidden or a send is active.
- Browser-side provider calls or anything exposing model keys or ComfyUI
  configuration.
- Direct `crypto.randomUUID()` outside `random-id.mjs`.
- Technical entries (raw record downloads, per-turn run details, unpublished
  candidates) on ordinary business pages beyond the inventory in
  `technical-entry-policy.mjs`; removed template factories stay deleted
  (no flags, CSS hiding or empty compatibility exports).
- Renaming compatibility identifiers (storage keys, env vars, payload fields,
  test hooks, static filenames) as part of a copy change. Product copy uses
  `摇光（Fluctlight）`, `摇光实例` and the instance's own name; identity copy
  never claims subjective consciousness.

## Random IDs

All browser code obtains UUIDs from `src/random-id.mjs` (`random-id.ts`
re-exports). Native `randomUUID` is secure-context only; on HTTP LAN
deployments the adapter builds a v4 UUID from `crypto.getRandomValues`, keeping
the Crypto receiver. Missing secure randomness is an explicit error; never
`Math.random` or a fixed fallback. Pending command/draft/turn identities are
preserved across retries. A client ID grants no domain authority.
`test/random-id.test.mjs` scans every browser source extension.

## Deployment caching and lazy-chunk recovery

- `nginx.conf`: `/index.html` and SPA fallbacks send `Cache-Control: no-cache`;
  successful `/assets/` responses send `public, max-age=31536000, immutable`;
  a missing asset stays 404 without the immutable header.
- `main.tsx` wraps the whole App, including the unauthenticated AuthPage and
  nested lazy routes, in `ChunkLoadBoundary`.
- `reloadChunkOnce` writes `sessionStorage['fluctlight:chunk-reload-attempted']`
  before reloading on a recognised lazy JS/CSS load error. A repeat failure
  shows a shadcn Alert with a working manual reload; storage denial shows it
  immediately. Ordinary render errors never auto-reload. Never clear the
  marker on every boot (reload loop). Covered by `test/r4-ui-fixes.test.mjs`.

| Condition | Behaviour |
| --- | --- |
| HTML entry / deep link | Revalidated before chunk references are reused |
| First lazy import failure | Marker written, one reload |
| Same failure after reload | Manual prompt, no loop |
| Storage denied | Manual prompt immediately |
| Ordinary render error | Fallback, no reload |

## Related

- [Component guidelines](component-guidelines.md)
- [React shadcn contract](react-shadcn-contract.md)
- [Feedback UX](feedback-ux-contract.md)
