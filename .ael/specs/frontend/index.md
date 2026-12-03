---
paths:
    - apps/web
    - packages/browser-client
---

# Frontend Guidelines

The active client is **React + TypeScript/JSX, shadcn/ui (Radix base), Tailwind
CSS 4 and lucide-react** under `apps/web/`. `index.html` loads `src/main.tsx`;
`react-app/App.tsx` owns the shell and explicit hash routes. Vite builds to
`apps/web/dist/`, served by Nginx. Local preview is not another implementation.

The Owner explicitly required removal of Vue and old UI entry points on
2026-10-26. Do not restore Vue/Pinia/Reka, SFCs, compiled Vue render bodies,
`LegacySurface`, `mountProduct`, the old proto page/module router or QA HTML.
Every `legacy=1` route is rejected before page dispatch, including duplicate
query values. It is not redirected to another old interface.

The supplied 2026-10-27 workspace Demo is the visual baseline for migrated pages;
read [Workspace Replica Contract](legacy-97cd1715a4521ead426fc469.md). Existing domain
behavior remains authoritative.
Read [Approved Demo Contract](legacy-31398abb573f22003edc6b54.md) together with the
current [React shadcn Contract](legacy-b98cb585876a94318684c053.md).

## Guides

| Guide | Use it for |
| --- | --- |
| [Workspace Replica Contract](legacy-97cd1715a4521ead426fc469.md) | Current Demo source, page sequence, layout and state verification |
| [React shadcn Contract](legacy-b98cb585876a94318684c053.md) | Required stack, real adoption, retired route gate, controller and primitive contracts |
| [Directory Structure](legacy-06ee604f35703db92034f4c1.md) | Page, view, state, service and UI ownership |
| [Component Guidelines](legacy-5d25ca7e3d2e577dbe8e453e.md) | React events, composition, forms and accessibility |
| [State Management](legacy-2f8bba785897aa4cc4029a3a.md) | Domain state, request identity and readback fences |
| [Product UI Contracts](legacy-b67d1a8d520771fd1be03cd9.md) | Fields, errors, guided configuration and diagnostic drafts |
| [Confirmed Interactions](legacy-e520759f460237a5f3d354e8.md) | Reading state, drafts and independent configuration slots |
| [Goal / Actor Governance](legacy-8aab7b7fa7d31265f44af775.md) | Versions, dependencies, Actor CAS and source review |
| [Command Receipt / Draft Recovery](legacy-3db1e40a6981da3372a3aec8.md) | Goal/World acknowledgements, late receipts, GET-only recovery and native event timing |
| [Feedback UX](legacy-b2a35cfc8572ec340d29ce72.md) | Six semantic kinds, field errors, diagnostics, event lifetime and real recovery actions |
| [Quality Guidelines](legacy-84db67c88ef5cb22d2135e4d.md) | Production/browser and contract verification |

## Pre-Development Checklist

- Find the owning React page/view and domain controller before editing.
- Reuse the local `components/ui/*.tsx` primitive; add from the official shadcn
  **Radix** registry when absent. Installing a package alone is not adoption.
- Follow generated BrowserClient payloads and existing providers; no component
  may invent an API or persist a second authoritative business snapshot.
- Separate immutable render snapshots, editable drafts and frozen commands.
- Render external text through JSX. Keep raw records in explicit disclosures.
- Read the specific contracts relevant to the page, not only this index.

## Quality Check

Run Web typecheck, tests and build. Build runs both the production fixture guard
and `verify-react-stack.mjs`, which verifies dependency/import/HTML entry rules.
Use the actual production dist with the isolated UI fixture for browser checks.
Exercise relevant desktop/narrow layouts, input/IME, focus, route changes,
role switching, errors and original-request recovery. Fixture evidence cannot
certify live PostgreSQL, Temporal, model or NAS deployment behavior.
