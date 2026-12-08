---
paths:
    - apps/web/src/main.tsx
    - apps/web/src/react-app/App.tsx
    - apps/web/src/react-app/pages/AuthPage.tsx
    - apps/web/src/react-app/pages/DomainPage.tsx
    - apps/web/src/react-app/shared/WorkspaceNavigation.tsx
    - apps/web/src/react-app/shared/WorkspaceQuickJump.tsx
    - apps/web/src/react-app/shared/WorkspaceBreadcrumb.tsx
    - apps/web/src/react-app/shared/WorkspacePageHeader.tsx
    - apps/web/src/react-app/shared/OverlayHost.tsx
    - apps/web/src/react-app/shared/DomainPrimitives.tsx
    - apps/web/src/react-app/shared/DateTimeField.tsx
    - apps/web/src/components/patterns/mobile-navigation.tsx
    - apps/web/src/approved-ui/routing.mjs
    - apps/web/src/approved-ui/feature-routes.mjs
    - apps/web/src/approved-ui/page-scroll.mjs
    - apps/web/src/lib/instant.ts
    - apps/web/src/v3/presentation-time.mjs
    - apps/web/src/v3/zoned-input.mjs
    - apps/web/src/v3/proto/components/instant-label.js
    - apps/web/src/v3/proto/components/durable-command-drawer.js
    - apps/web/src/styles/workspace-replica.css
    - apps/web/src/styles/overlay.css
---

# App shell, navigation and time presentation

One React workspace (`main.tsx` → `react-app/App.tsx`). There is no second
application, legacy shell or Demo runner; `legacy=1` routes resolve to "页面暂不可用".
The supplied Demo is the visual reference; current Core DTOs are the business
authority. Never fill missing data with Demo seeds (characters, worlds, times).

## Routing

- Hash routes. `approvedRoute(hash)` parses; `approvedHref(page, fid)` builds.
  Character pages live under `#/c/:fid/<module>` (`chat`, `life/now|schedule|goals|wardrobe|diary`,
  `growth`, `world`, `people`, `media`, `profile`). Globals: `/library`,
  `/library/create`, `/feed`, `/inbox`, `/studio`, `/media`, `/worlds`,
  `/settings`, `/diag`, `/data`, `/auth`.
- Compatibility aliases (`/instances`, `/moments`, `/diagnostics`, `/backup`,
  `/setup`, `/studio/media`, `/settings/<x>`, `/diag/pending`, old schedule
  `section`/`planning` URLs) rewrite to the canonical route with `replaceState`.
  `bookmarkedPath` maps a non-hash pathname to a hash route on boot.
- `feature-routes.mjs` is the single inventory of object-level routes. Native
  React pages are mounted directly; retained domain tools (`v3-domain/*`) mount
  through `DomainPage`, which owns Owner/generation fences and cleanup. Retained
  modules never install an app, router or shell. A route regex match is not
  proof the source object opened; pages must consume the query they are given.
- Unauthenticated App renders `AuthPage` before any private directory read.
  Auth: two panels, single column at <=900px; password >= 12 chars, setup token
  >= 16 chars, exact confirmation; passwords live only in the current form. No
  email/register/guest paths.
- An unknown `fid` shows "角色不存在"; a direct chat to a role outside the
  directory resolves it first (loading / missing / retryable error).

## Navigation and layout (follows code)

- Root `SidebarProvider mobileBreakpoint={640}`, `collapsible="icon"`.
  Widths via `--workspace-sidebar-width` (must reach the provider inline style):
  218px default, 240px >=1600, 198px <=1150, 185px <=900; icon rail 51px.
  At 640–1023px the sidebar is forced collapsed; at >=1024 the last desktop
  open/closed choice is restored. Below 640px it is a Sheet that restores focus
  to the connected trigger (`returnFocus`).
- `WorkspaceNavigation` owns three flat groups: 日常相处 (聊天 此刻 日程 目标 衣柜
  日记 记忆 角色档案), 世界与联系 (世界 动态 人物关系 媒体), 创作与管理 (角色库 创作中心
  通知与待处理 管理中心), plus role switcher and account menu. Character-scoped
  pages are disabled without a selected character; global tools stay usable.
  Collapsed icons keep accessible labels/tooltips; overflow shows a scroll hint.
- Topbar: sidebar trigger, `WorkspaceBreadcrumb`, `WorkspaceQuickJump`
  (Radix Dialog, Cmd/Ctrl+K, page/role filter, Escape) and the bell. The bell
  shows the Owner-scoped notification counter, never a count of one list page.
- Below 640px: mobile app bar, bottom `MobileNavigation` (聊天 / 动态 / 生活 /
  角色 / 更多), a "更多" `DetailSheet` listing the same groups, and horizontal life
  tabs (此刻 日程 目标 衣柜 日记 记忆). Focus pages (creation, auth) hide the bottom bar.
- Page headings (`.replica-page-heading`) stay visible and shrink on scroll
  (`is-scrolled`) only when the remaining scroll range exceeds the header height.
- Reading position is keyed by `workspaceReadingKey(owner, route)` (path, fid,
  sorted query). Different filters/sections never share a position; resizing
  across a scroll-owner change restores the stored offset.
- No document horizontal overflow at 390px; also check 320px controls.

## Overlays and retained tools

- `OverlayHost` is the single primitive host. `replica-overlay` is applied to
  the portaled content root as a theme, independent of Dialog vs Sheet geometry.
  Dialog: `replica-dialog` max 590px, `replica-dialog-wide` max 860px, body owns
  scrolling. Wide Sheet: `--overlay-sheet-width-wide` 860px.
- `durableCommandDrawer` keeps `execute(value, key)` as its only mutation and
  `onSaved(result)` as readback only; accepted results are checkpointed under
  `fluctlight-studio:${owner}:${slot}:command:accepted` before the pending record
  is released, and reopen/refresh retries `onSaved`, never `execute`.
  `destructive` only changes the button variant.
- Domain field bridge forwards a real `FocusEvent('focusout', {relatedTarget})`
  on its hidden carrier so Radix focus traps and Tab between fields work.
- Radix `asChild` may overwrite `data-slot="button"`; layout classes must not
  depend on that slot.

## Time presentation (single source)

- Ordinary instants render as `YYYY-MM-DD HH:mm (北京时间)` via
  `formatBeijingInstant` (`lib/instant.ts`); `userInstant`/`readingInstant`
  (`v3/presentation-time.mjs`) and `InstantLabel` delegate to it. Convert the
  actual instant to Asia/Shanghai; never relabel the original clock. Missing →
  "未记录", unparsable → "时间未知". A bare `YYYY-MM-DD` is a day key and is not shifted.
- Business local-day keys, IANA timezone settings, `datetime` attributes and
  diagnostic raw timestamps keep their own semantics and precision.
- Ordinary instant inputs (`DateTimeField`) edit Beijing wall time.
  `zonedInputInstant(local, zone, original)` returns the original string
  (seconds, ms, offset) when the displayed minute is unchanged; DST gaps/folds
  require explicit correction; end <= start focuses the end field and sends nothing.
- Frozen pending commands are never reformatted for presentation.

## Related

[State management](state-management.md) ·
[Command receipt and draft recovery](command-receipt-draft-recovery.md) ·
[Component guidelines](component-guidelines.md) ·
[React/shadcn contract](react-shadcn-contract.md) ·
[Quality guidelines](quality-guidelines.md)
