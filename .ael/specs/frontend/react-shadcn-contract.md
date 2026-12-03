---
paths:
    - apps/web/components.json
    - apps/web/package.json
    - apps/web/src/components/ui
    - apps/web/src/react-app/controls.tsx
    - apps/web/src/react-app/page.tsx
    - apps/web/src/react-app/shared/DomainPrimitives.tsx
    - apps/web/src/react-app/shared/Combobox.tsx
    - apps/web/src/react-app/shared/CursorControls.tsx
    - apps/web/src/react-app/pages/DomainPage.tsx
    - apps/web/src/v3-domain
    - apps/web/src/approved-ui/routing.mjs
---

# React + shadcn/ui (Radix) contract

## Stack

The only client is **React 19 + TypeScript/JSX, shadcn/ui on the Radix base,
Tailwind CSS 4 and lucide-react**, built by Vite and served by Nginx. Domain
state uses Valtio vanilla stores read through `useSyncExternalStore`.

- Vue, Pinia, Reka UI, shadcn-vue, Lucide Vue, `@vueuse/*`, SFCs, compiled Vue
  render bodies, `LegacySurface`/`mountProduct` and the old proto page router
  are removed and must not return. `verify-react-stack.mjs` fails the build on
  those dependencies, any `.vue` file, an extra HTML entry or a retired path.
- Every `legacy=1` query (any duplicate value included) is rejected in
  `approved-ui/routing.mjs` before page dispatch; it is not redirected.

## components.json

`style: radix-nova`, `rsc: false`, `tsx: true`, `iconLibrary: lucide`,
`baseColor: neutral`, CSS variables on, CSS entry `src/styles/react.css`,
aliases `@/components`, `@/components/ui`, `@/lib`, `@/lib/utils`,
`@/react-app/hooks`. Current shadcn CLI defaults to Base UI: always add
components from the Radix registry. Do not re-init the workspace from a
starter template; lock generated dependencies.

## Adoption

An installed package or an unused generated file is not adoption. Trace the
production entry (`main.tsx` -> `App.tsx` -> page) to the real import. Do not
create one React root per control. Button/Input/Textarea may render native
tags as their official implementation; judge ownership by the component used,
not the DOM tag. Compound interactions (dialog, menu, popover, tabs, select,
radio, checkbox, switch, accordion) use the Radix primitive.

Generic UI components never own API calls, request identities or business
snapshots; those stay in `state/` and providers. A UI migration must not
change backend or prompt behaviour.

## External store contract

Long-lived controllers expose `subscribe(listener) => unsubscribe` and a cached
immutable `getSnapshot()`. A deep change publishes a new snapshot; an unchanged
read returns the same identity (no render loop). AbortController and DOM nodes
are untracked references. Simple new controls use plain React state, not a
controller. Callback refs stay stable and never write null/node into
observable state on every render. Use named bindings (`filteredMedia`,
`expandedMemoryId`), never compiler-style abbreviations or object-or-ID state;
selected-row state is an ID or null.

## Local wrappers

| Wrapper | Contract |
| --- | --- |
| `react-app/controls.tsx` (`ChoiceSelect`, `FieldInput`, `Badge`, `Disclosure`, `Surface`, `DialogFrame`, `DrawerFrame`) | Thin compositions over primitives. `ChoiceSelect` keeps typed-value mapping for short enums. `Surface` is a Card, not a Disclosure; rich titles belong to Disclosure children, never serialized into an HTML `title`. |
| `shared/Combobox.tsx` | Options are strings or `{value,label}`; search covers values and labels; selection sends the exact value including `""`; custom values only with `allowCustom`; Escape commits nothing. |
| `shared/CursorControls.tsx` | `page` mode = real previous/next cursors; `append` mode has no fake page index. A failed read keeps rows, cursor, options and mode and offers retry of the original read; read errors never replace command recovery errors. |
| `shared/EntityCardGrid.tsx` | Auto-fill grid with bounded cards; one item does not stretch; no placeholder data. |
| `components.tsx` `DetailDrawer` | Built on ResponsiveSheet; one labelled close button (default Sheet X disabled); header fixed, body scrolls; `returnFocus: () => HTMLElement \| null` across detail/edit remounts. |
| Menus | Inline "more" menus align `end` with collision padding; header switchers align `start`. |
| `components/ui/responsive-sheet.tsx`, `responsive-tabs.tsx` | Shared overlay/tab bases; see [Component guidelines](component-guidelines.md). |

Media previews use capitalized element variables for dynamic tags and render
real `img`/`video`/`audio`. Grids, counts and empty states use the filtered
list; detail lookup may use the full list. Tabs use stable machine values.

## Retained imperative tools (DomainPrimitives port)

`v3-domain/*.js` tools are mounted only by `DomainPage`'s `DomainToolHost`
for named routes; it owns Owner/epoch fencing, unmount cleanup, navigation
and accessible section naming, and passes the current store/service facade
(no retired `ctx.store`). They may not mount an app, router or shell.

`DomainPrimitives` upgrades explicit `data-domain-ui` markers to named shadcn
primitives, rendered in the app root. It is not a page-HTML interpreter.

- One nonvisual original form/event carrier stays the source of truth;
  visible controls never duplicate carrier names in FormData. Preserve
  listeners, checked/value, constraints, disabled/hidden and selection.
- Controllers that read focus use the port's `domainSource` to reach the
  original element; do not copy business attributes onto visible controls.
- Presentation ports (Card/Alert/Item/Empty) keep the original host node
  visible and apply `asChild` props in place; never move/clone form or list
  children. Attribute writes compare old/new to avoid MutationObserver loops.
- Replacing content releases old ports and restores focus to the new control.
- Change/blur timing (`FieldPort`) is owned by
  [Command receipt / draft recovery](command-receipt-draft-recovery.md).
- These are compatibility controls, not completed adoption; do not extend them
  for new features. New complex forms are native React.

## Error matrix

| Condition | Required outcome |
| --- | --- |
| Component generated but not imported by production | Not adopted |
| Component generated from Base UI or Reka | Wrong base; regenerate from Radix |
| Stream/background refresh while typing | Draft, focus, selection, composition kept |
| Dialog closes / component unmounts | Focus restored; portal, listeners, subscriptions released |
| Nested operation state changes | New snapshot published, UI updates |
| Unchanged snapshot read | Same identity returned |
| `legacy=1` or unknown old page | Unavailable page; no old renderer loaded |

## Related

- [Directory structure](directory-structure.md)
- [Component guidelines](component-guidelines.md)
- [State management](state-management.md)
- [Quality guidelines](quality-guidelines.md)
