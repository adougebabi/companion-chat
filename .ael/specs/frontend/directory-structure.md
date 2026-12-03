---
paths:
    - apps/web/index.html
    - apps/web/src/main.tsx
    - apps/web/src/app
    - apps/web/src/react-app/App.tsx
    - apps/web/scripts/verify-react-stack.mjs
---

# Frontend directory structure

```text
apps/web/index.html               Sole HTML entry (runtime-config.js + src/main.tsx)
apps/web/src/main.tsx             React root, bookmark normalization, ChunkLoadBoundary
apps/web/src/app/                 Navigation declarations (sections, isSettingsSection ...)
apps/web/src/react-app/App.tsx    Shell, role navigation, explicit hash-route dispatch
apps/web/src/react-app/pages/     Page/controller owners (one per route family)
apps/web/src/react-app/views/     Presentational views fed by named models
apps/web/src/react-app/shared/    Domain compositions (fields, records, sheets, recovery)
apps/web/src/react-app/hooks/     Shared hooks (use-domain-read, use-cursor-page, use-mobile)
apps/web/src/components/ui/       Official shadcn Radix primitives, locally themed
apps/web/src/components/patterns/ Business UI patterns; pick from here first
apps/web/src/components/chat/     Chat delivery-status helpers
apps/web/src/state/               Framework-independent domain state (Valtio vanilla)
apps/web/src/approved-ui/*.mjs    Pure routing, validation, projection and recovery helpers
apps/web/src/lib/                 Shared validation/presentation utilities
apps/web/src/v3/providers/        Typed BrowserClient domain adapters
apps/web/src/v3/proto/            Retained service/store facade and DOM helpers; no pages/modules/app
apps/web/src/v3/scenarios/        Dev-only API scenario interceptor (VITE_API_SCENARIOS=1)
apps/web/src/v3-domain/           Retained imperative domain tools, mounted only via DomainPage
apps/web/src/styles/              Tailwind entry (react.css), tokens, overlay/pattern geometry, page CSS
apps/web/src/random-id.mjs        Only browser UUID source
apps/web/ui-lab/                  Dev/test pattern gallery with fixed fixtures
apps/web/test/                    jsdom unit/DOM tests (node scripts/unit-test.mjs)
apps/web/e2e/                     Playwright layout/interaction/visual checks (ui-gate)
apps/web/scripts/                 Build guards, ui-gate, baselines, preview servers
apps/web/dist/                    Vite production output served by Nginx
```

## Rules

- API parsing stays at the generated `@fluctlight/browser-client` boundary;
  providers adapt it, `state/` owns request identity and async authority,
  components express user intent.
- A new page needs an explicit route in `App.tsx` and a real React component;
  unknown routes render an unavailable page. No second HTML entry, QA HTML, Vue
  SFC, compiled render body, legacy DOM page router or `v3/proto` pages/modules/app.
  `verify-react-stack.mjs` enforces this at build time.
- `v3-domain/*.js` is a bounded legacy area: do not add new imperative tools;
  migrate them to React pages when touched substantially.
- New UI goes into `components/patterns` (or a shared composition) only when no
  existing pattern fits, and is added to `ui-lab` first.

## Related

- [Component guidelines](component-guidelines.md)
- [React shadcn contract](react-shadcn-contract.md)
- [State management](state-management.md)
- [App shell navigation](app-shell-navigation-contract.md)
