---
paths:
    - apps/web/src/components/ui
    - apps/web/src/components/patterns
    - apps/web/src/react-app/controls.tsx
    - apps/web/src/styles/react.css
    - apps/web/src/styles/overlay.css
    - apps/web/src/styles/patterns.css
    - apps/web/ui-lab
---

# UI primitive and component rules

This is the single owner of rules for using UI primitives. Design tokens,
breakpoints and the pattern catalogue live in `.impeccable.md`; stack and
wrapper inventory in [React shadcn contract](react-shadcn-contract.md).

## Choosing a component

1. Use `@/components/patterns` first (PageContainer/PageSection, DetailSheet,
   EditSheet, ResponsiveSheet, ResponsiveTabs, FormSection/FormField/FormActions,
   AsyncTaskStatus, Feedback, DataState/RecordList/DetailFields, EmptyState,
   LoadingState, MobileNavigation).
2. Otherwise compose `components/ui/*` primitives: Button, Input, Textarea,
   Label, Select, Checkbox, Switch, RadioGroup, Card, Badge, Avatar, Tabs,
   Dialog, AlertDialog, Sheet, DropdownMenu, Popover, Collapsible, Accordion,
   Calendar, Pagination, Table.
3. A new component is added only when nothing fits, and first lands in UI Lab
   (`ui-lab/fixtures/gallery-catalog.ts` + `gallery.tsx`) with normal, long
   text, empty, loading, failed and disabled states at the three viewports.

Business wrappers may add semantic variants, exact domain value mapping or
request feedback. They compose the real primitive; they never re-implement its
look, keyboard or focus behaviour. Variants and lucide icons are explicit at
call sites; no class-to-variant or text-to-icon interpreter.

## Forms and values

- Button links use `asChild` with an anchor. Submit buttons are `type="submit"`;
  every other button in a form is `type="button"`. Never nest buttons.
- Select/Combobox preserve the exact value (empty string, null, boolean,
  number); UI choice keys never enter request bodies. Checkbox arrays and
  Switch booleans are separate contracts.
- Labels, hints and errors bind to the real control (`htmlFor`, `aria-invalid`,
  `aria-describedby`). Numeric Input keeps number semantics and constraints.
- Visible date/time pickers use Calendar/Popover or text time controls; native
  media, file and date/time inputs remain valid semantic exceptions.
- Render user/server text as JSX children. No `dangerouslySetInnerHTML` for
  untrusted text. Ordinary icons come from lucide-react; decorative domain SVG
  is allowed.

## Keyboard and IME

Enter sends, Shift+Enter inserts a newline. Before acting on Enter check
`nativeEvent.isComposing`, `isComposing` and keyCode 229 (composers and comment
boxes alike). Streams, polling or snapshot updates never remount or clear a
composer, its selection or focus.

## Overlays

- Every controlled Dialog/Sheet has a title, an `onClose`, a cancel path, and
  working Escape and built-in close. Radix owns portal, focus trap and
  dismissal; do not add handwritten focus handlers.
- Focus returns to a still-connected trigger (or a `returnFocus()` target),
  else to the current main/list heading. Nested content never duplicates the
  dialog role.
- Overlay width, height, padding, overflow and position are owned only by
  `styles/overlay.css`; component looks by `styles/patterns.css`.
  `test/overlay-geometry-ownership.test.mjs` rejects business CSS that rewrites
  them. Header/footer stay visible; the body is the single scroll owner.
- Read-only detail and edit/govern are different actions and surfaces;
  destructive actions appear only on the edit surface, behind confirmation.
- Confirmations are one labelled AlertDialog (Header/Footer/Action/Cancel).
  Async owners keep it open until success; Cancel never mutates.

## Layout and sizing

- Breakpoints: phone `<640px`, tablet `640-1023px`, desktop `>=1024px`. Do not
  add new 700/760/800px queries. No horizontal page scroll at any width.
- Page scroll belongs to `.workspace-page`; overlays scroll their body only.
- Icon-only actions use `Button size="icon"` (`size-9`, no padding); page CSS
  must not override icon width/height. Outline buttons keep the shared
  `focus-visible` ring; never set `box-shadow:none` on them.
- Phone hit areas reach `--touch-target` (44px) via transparent `::after`
  planes keyed on `data-size`/`data-slot`, keeping the visual box (e.g.
  `size-4` checkbox/radio). Calendar `[data-day]` cells keep their own grid.
- Badges hold labels, not edit buttons. Ordinary CTA buttons keep intrinsic
  width in flex cards; structural rows may fill their click target.
- Tab navigation uses `ResponsiveTabs`/`ResponsiveTabsList`: one row,
  horizontally scrollable, active tab kept visible. A TabsList that overrides
  height must also set `group-data-horizontal/tabs:h-auto` (the primitive's
  group height otherwise wins).
- Wide business tables style via `.table-wrap`, never every `table` (Calendar
  owns a semantic table).
- Switch visuals belong to the local Radix primitive; no `.switch::before` or
  root size/translate overrides.

## Styling

Tailwind and shadcn tokens load through `styles/react.css`; use only the
tokens listed in `.impeccable.md`. Merge classes with `cn` from `@/lib/utils`.
Do not fix a shared-component bug with a page-level CSS override; fix the
pattern or its usage and add a browser check.

## Related

- [React shadcn contract](react-shadcn-contract.md)
- [Feedback UX](feedback-ux-contract.md)
- [Quality guidelines](quality-guidelines.md)
