---
title: Fluctlight 项目 UI 规范
summary: 前端 UI 的唯一规范来源：设计 token、组件化、底线规则、控件选型和细节打磨，每条都能检查
paths:
    - apps/web
---

# Fluctlight 项目 UI 规范

版本：v1 草案 · 2026-12-23（从 AEL 迁到 Cadora 时整理，待 Owner 确认）
适用范围：`apps/web/` 下全部界面代码，包括 UI Lab 与 mock 场景。之后所有 UI 任务都按本文验收，验收时直接引用编号（如「违反 U-16」）。

**编号前缀**：T 设计 token · K 组件化 · U 基础规范 · A 去 AI 味 · C 控件选型 · P 细节打磨。

**优先级**：
- T、K、U、A 是底线，新增和修改的代码不得违反；
- C、P 是默认做法，要偏离必须在 PR 描述里写明编号和理由；
- 「暂缓」的条目当前不适用（例如只有亮色主题），条件变化时自动生效。

**存量与增量**：仓库里已有大量不符合本文的旧代码（见 §1.4）。**检查只针对本次改动新增或修改的行**；旧代码按 §1.4 的整改清单逐步迁移，不要求每个任务顺手全改，但**改到哪个文件，那个文件里被改动的部分就要符合本文**。

**检查方式**：每条规则末尾标一种主检查方式。
- `[diff]`：对本次新增行运行命令，命令无输出才算通过。新增行取法统一为
  `ADDED=$(git diff --merge-base origin/master -U0 -- apps/web/src apps/web/ui-lab apps/web/index.html | awk '/^\+\+\+ b\//{f=substr($0,7)} /^\+[^+]/{print f": "substr($0,2)}')`，每行形如「文件: 新增内容」，下文命令里的 `$ADDED` 都指它。
- `[命令]`：可执行的检查命令（单测、UI 门禁）。
- `[门禁]`：由 UI 门禁（`pnpm --filter @fluctlight/web ui:gate`）的浏览器用例覆盖；新功能没有对应用例时，门禁判为 `unverified`，按未通过处理。
- `[人工]`：给出具体核对动作和通过条件，在 UI Lab 或 mock 场景里做。

---

## 1. 产品语境与技术栈

### 1.1 产品语境

- **用户**：个人用户在桌面和手机上长期使用本地 AI 伴侣。核心工作是和独立人格私聊、看她们各自的生活动态，需要时创建或管理人格。界面服务于频繁、低摩擦的重复使用，不是一次性演示。
- **气质**：亲近、安静、可信。让人格的生活自然可读，不把用户放进养成游戏或日程监控的压力里。
- **视觉方向**：明亮、克制的鼠尾草绿（sage）体系：微暖米白底、深松绿主操作、浅绿中性面、细边框、几乎无阴影。**目前只有亮色主题**。不使用营销式首屏、深色霓虹、紫色渐变、毛玻璃或装饰性卡片堆叠。
- **设计原则**：
  1. 聊天和全局动态是并列的一等入口；人格详情承载私有动态、状态和治理信息。
  2. 先展示当前可行动的信息，人格设定、记忆、事件和调试细节渐进披露。
  3. 手机端以一个完整工作面为单位切换，文本和触控目标不得溢出。
  4. 自动事件、图片队列、屏蔽状态要有清晰但不打扰的反馈。
  5. 每位人格的颜色只作为识别线索，页面整体保持稳定、易扫描。
  6. 「查看详情」和「编辑与治理」是两个不同动作：查看用只读浮层；身份修订、记忆编辑、关系回滚、日程和运行状态的修改，只能从明确命名的「编辑与治理」入口进入。

### 1.2 技术栈（2026-12-23 核对）

| 项 | 现状 | 依据 |
|---|---|---|
| 框架 | React 19 + TypeScript 5.9，Vite 7 | `apps/web/package.json` |
| 路由 | 自写 hash 路由，路由键是中文页面名 | `src/approved-ui/routing.mjs`、`feature-routes.mjs` |
| 状态与数据 | valtio + `@fluctlight/browser-client` + 自写 store/hook；**没有** TanStack Query | `src/state/*`、`src/react-app/hooks/*` |
| 样式 | Tailwind v4（CSS-first，`@theme inline`，无 `tailwind.config`）+ 手写 CSS 类为主 | `src/styles/react.css` |
| 组件库 | shadcn（`radix-nova`，`cssVariables: true`），底层 **Radix**（`radix-ui` 统一包），不是 Base UI | `apps/web/components.json`、`src/components/ui/` |
| 图标 / 提示 | lucide-react；sonner（另有旧桥 `v3/proto/components/toast.js`） | `package.json`、`App.tsx` |
| 动效 | `tw-animate-css`；没有 framer-motion | `package.json` |
| 文案 | 没有 i18n 库，中文硬编码，`<html lang="zh-CN">` | `index.html` |
| 没有的东西 | 表单库、虚拟列表库、暗色主题 | `package.json` |

**不新增依赖**：本规范不要求引入任何依赖。确需新依赖时单独提出，写明理由。

### 1.3 视口与断点

- **断点只有两个**：手机 `< 640px`、平板 `640–1023px`、桌面 `≥ 1024px`。Tailwind 里对应 `sm:`（640）与 `lg:`（1024）。`md:`（768）只允许用于 `FormSection columns={2}` 已有的两列切换。
- **验收视口**：`phone-390`（390×844，触屏，DPR 2）、`tablet-768`（768×1024）、`desktop-1440`（1440×900），见 `e2e/playwright.config.ts`。
- **导航形态**：手机底部五项（聊天、动态、生活、角色、更多），平板紧凑图标侧栏，桌面完整侧栏；生活页次导航可横向滚动；创建和账户流程用专注工作面。
- **手机工作面**：全宽 `100dvh` 外壳，内容区是唯一滚动区，底部导航或输入栏固定并预留安全区；键盘弹起时聊天隐藏主底栏，工作面跟随 `visualViewport`。

### 1.4 现存问题与整改清单（第一批 UI 任务的输入）

| 编号 | 问题 | 现状 | 整改方向 |
|---|---|---|---|
| D-1 | 死样式文件 | `app.css`、`approved-ui.css`、`globals.css`、`sage.css`、`product.css`、10 个 `v3-*.css` 没有任何引用，约 8,160 行 | 确认无引用后直接删除 |
| D-2 | 旧别名 token 与 shadcn token 冲突 | `workspace-replica.css`、`react-layout.css`（L3451 起）、`domain-tools.css` 重新定义 `--ink`、`--teal`、`--page`、`--surface`、`--border` 等，值与 `react.css` 不一致（如 `--border` 有 `#e2e7de` 和 `#dbe3dd` 两个值） | 按 T-03 映射表替换为 shadcn token 后删除别名 |
| D-3 | 硬编码颜色 | live CSS 里 1,815 个十六进制颜色（`react-layout.css` 535 个）；tsx 里 136 个（多在 SVG 插画） | 改用 token；SVG 插画可保留自身配色，但要集中在插画组件内 |
| D-4 | 字号失控 | 1,075 处 px 字号，其中 9px×90、10px×123、11px×189 | 收敛到 T-05 的字阶 |
| D-5 | 圆角、阴影、层级失控 | 43 种圆角、108 处阴影、19 种 z-index、77 处 `!important` | 收敛到 T-06、T-07、T-08 |
| D-6 | 断点失控 | 约 20 种断点（700×39、800×13、1600、1200…） | 只留 640 / 1024 |
| D-7 | 未定义变量 | `--font-serif` 被引用 8 次但没有定义 | 定义或删除引用 |
| D-8 | 重复组件 | 空态 / 反馈 / 加载 / 弹窗 / 页头各有 3–10 种实现（见 K-03） | 按 K-03 收敛到唯一实现 |
| D-9 | 旧命令式 UI | 54 个子路由中 22 个仍由 `src/v3-domain/`、`src/v3/proto/components/` 拼 HTML 字符串渲染（193 处 `innerHTML`） | 冻结（K-06），按页面逐个迁到 React |
| D-10 | 禁止缩放 | `index.html` 的 viewport 带 `user-scalable=no`，与 U-23 冲突 | 待 Owner 裁定：保留应用式体验还是放开缩放 |

---

## 2. 设计 token（底线，T）

**T-01 token 唯一来源**　当需要颜色、圆角、阴影、层级、动效、字号或布局尺寸时，应只使用下列文件里定义的 token：颜色、圆角和字体在 `src/styles/react.css`（`:root` + `@theme inline`）；浮层、控件和表单尺寸在 `src/styles/overlay.css`；手机工作面尺寸在 `src/styles/patterns.css`。业务 CSS 和组件里禁止写近似的新值。新增 token 只能加在这三个文件里，并在本节登记。检查：[diff] `echo "$ADDED" | grep -nE '#[0-9a-fA-F]{3,8}\b|rgba?\(|hsla?\(' | grep -vE 'styles/(react|overlay|patterns)\.css'`

**T-02 颜色 token 表**（现有，2026-12-23）

| 用途 | token | 值 |
|---|---|---|
| 页面底色 | `--background` | `#f7f8f4` |
| 正文 | `--foreground` | `#2e3931` |
| 次要文字 | `--muted-foreground` | `#6e7b70` |
| 主操作 | `--primary` / `--primary-foreground` | `#295442` / 白 |
| 浅绿面 | `--secondary`、`--accent`、`--muted` | `#edf2ec` |
| 边框 / 输入边框 | `--border` / `--input` | `#e2e7de` / `#dce3d9` |
| 焦点环 | `--ring` | 见 `react.css` |
| 危险 | `--destructive` | `#b94d48` |
| 浮层面、卡片 | `--popover`、`--card` | `#fff` |
| 侧栏 | `--sidebar` 及 `--sidebar-*` | 见 `react.css` |
| 手机面 | `--mobile-surface`、`--mobile-muted`、`--mobile-chat-background`、`--mobile-chat-sent`、`--mobile-nav-active` | 见 `patterns.css` |

**新增的状态色**（第一批 UI 任务落地，用 OKLCH 定义，落地时用对比度检查确认文字色在白底和 soft 底上都 ≥ 4.5:1）：

| 用途 | token | 建议值 |
|---|---|---|
| 成功 | `--success` / `--success-soft` | `oklch(0.50 0.10 155)` / `oklch(0.96 0.025 155)` |
| 警告 | `--warning` / `--warning-soft` | `oklch(0.52 0.11 70)` / `oklch(0.96 0.03 80)` |
| 信息 | `--info` / `--info-soft` | `oklch(0.50 0.09 235)` / `oklch(0.96 0.02 235)` |
| 危险底色 | `--destructive-soft` | `oklch(0.96 0.02 25)` |

新增任何颜色都按 P-07（OKLCH 固定 L、C，只改 H），中性色按 P-08（带同一色相的轻微色调）。

**T-03 旧别名 token 禁用**　当写新代码或修改旧样式时，禁止使用 `--ink`、`--teal`、`--teal-hover`、`--teal-soft`、`--page`、`--surface`、`--copy-secondary`、`--copy-muted`、`--rule`、`--panel-shadow`、`--replica-page-*`，应按映射替换：`--ink`→`--foreground`，`--teal`→`--primary`，`--teal-soft`→`--secondary`，`--page`→`--background`，`--surface`→`--card`，`--copy-secondary`/`--copy-muted`→`--muted-foreground`，`--rule`→`--border`，`--panel-shadow`→`--shadow-overlay`。检查：[diff] `echo "$ADDED" | grep -nE 'var\(--(ink|teal|page|surface|copy-secondary|copy-muted|rule|panel-shadow|replica-page)'`

**T-04 圆角**　当设置圆角时，应只用 `rounded-sm/md/lg/xl`（由 `--radius: 0.6rem` 派生）、`rounded-full`（胶囊、头像），以及手机专用 `--mobile-control-radius`、`--mobile-card-radius`、`--mobile-card-radius-large`、`--mobile-dialog-radius`、`--mobile-sheet-radius`。嵌套圆角按 U-09 计算。禁止 `rounded-[Npx]` 和业务 CSS 里写 `border-radius: Npx`。检查：[diff] `echo "$ADDED" | grep -nE 'rounded-\[|border-radius:\s*[0-9]'`

**T-05 字阶**　当设置字号时，应只用以下五档，字重只用 400 / 500 / 600：

| 档 | token（新增） | 值 | 用途 |
|---|---|---|---|
| 说明 | `--text-caption` | 12px / 行高 1.5 | 辅助说明、时间、徽标 |
| 正文 | `--text-body` | 14px / 1.5 | 工作区基准正文、按钮 |
| 手机正文 | `--text-body-mobile` | 16px / 1.5 | 手机输入框（避免 iOS 聚焦放大）、手机正文 |
| 区块标题 | `--text-section` | 17px / 1.35 | 手机区块标题、卡片标题 |
| 页面 / 浮层标题 | `--text-title` | 20px / 1.3，600，字距 -0.025em | 浮层标题、页面标题 |

最小字号 12px；唯一例外是计数角标数字可用 11px。禁止 9px、10px，禁止 `text-[Npx]`。检查：[diff] `echo "$ADDED" | grep -nE 'text-\[[0-9]+px\]|font-size:\s*(8|9|10|11|13|15)px'`

**T-06 阴影**　当元素需要阴影时，应只用两档（新增 token）：`--shadow-sm: 0 1px 2px rgb(0 0 0 / 0.06)`（极少用，如悬浮按钮）；`--shadow-overlay: 0 1px 2px rgb(0 0 0 / 0.06), 0 10px 26px -6px rgb(0 0 0 / 0.12)`（下拉、Popover、弹窗、抽屉）。静止卡片和区块不加阴影（C-17）。检查：[diff] `echo "$ADDED" | grep -nE 'box-shadow:|shadow-\[' | grep -v 'var(--shadow-'`

**T-07 层级**　当需要 z-index 时，应只用以下层（新增 token）：`--z-sticky: 10`（区块内吸顶）、`--z-nav: 20`（全局顶栏、底栏、侧栏）、`--z-overlay: 50`（弹窗、抽屉、下拉，与 shadcn 默认 `z-50` 一致）、`--z-toast: 60`。禁止 `z-[N]`、`z-index: 9999` 之类加码。检查：[diff] `echo "$ADDED" | grep -nE 'z-\[|z-index:\s*[0-9]'`

**T-08 动效**　当写过渡或动画时，应只用以下 token（新增）：`--ease-out: cubic-bezier(0.32, 0.72, 0, 1)`（进场、展开、滑动）、`--ease-in: cubic-bezier(0.4, 0, 1, 1)`（退场）；`--duration-press: 80ms`、`--duration-fast: 150ms`（退场、悬停）、`--duration-base: 220ms`（进场、浮层）、`--duration-slow: 320ms`（高度、Tab 指示器）。只过渡 `transform`、`opacity` 和颜色；禁止 `linear`（跑马灯、进度条除外）、禁止 `transition: all`。检查：[diff] `echo "$ADDED" | grep -nE 'transition:\s*all|transition-all|ease-linear'`

**T-09 间距与尺寸**　当设置间距时，应用 Tailwind 的 4px 刻度（`gap-1`…`gap-6`、`p-4`、`p-5` 等）和 overlay token：`--control-height` 40px、`--control-height-primary` 44px、`--touch-target` 44px、`--form-gap` 12px、`--form-section-gap` 20px、`--overlay-pad-x` 24px / `--overlay-pad-x-compact` 20px、`--mobile-card-pad` 18px。禁止 `p-[13px]` 这类任意值。检查：[diff] `echo "$ADDED" | grep -nE '\b(p|px|py|pt|pb|pl|pr|m|mx|my|mt|mb|gap|space-[xy])-\[[0-9.]+px\]'`

**T-10 断点**　当写响应式样式时，应只用 §1.3 的 640 / 1024（`sm:` / `lg:` 或 `@media (width < 640px)` / `(width >= 1024px)`），组件随所在容器变化时用容器查询（P-09）。禁止新增 700、760、800、1200 等断点。检查：[diff] `echo "$ADDED" | grep -nP '@media[^{]*(max|min)-width:\s*(?!640px|1023px|1024px)\d+px|@media[^{]*width\s*[<>]=?\s*(?!640px|1024px)\d+px'`

**T-11 字体**　正文字体栈固定为 `Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif`，在 `react.css` 的 `:root` 定义一次，组件不另设 `font-family`（等宽场景用 `font-mono`）。检查：[diff] `echo "$ADDED" | grep -n 'font-family' | grep -v 'styles/react.css'`

---

## 3. 组件化（底线，K）

**K-01 三层结构**　当写界面时，应按三层取用，不跨层复制：
1. `src/components/ui/`：shadcn 生成的原语（Radix）。只做样式变体（cva）和无障碍修补，不放业务逻辑；用 shadcn CLI 生成，不手写同名原语。
2. `src/components/patterns/`：经确认的业务模式，统一从 `@/components/patterns` 引入。
3. 页面：`src/react-app/pages/`（控制器）与 `src/react-app/views/`（视图），只组合前两层，不写新的通用样式。
检查：[人工] 新增文件落在正确层；页面文件里没有新定义的可复用组件。

**K-02 先选模式**　当需要以下场景时，应使用对应组件，不另写：

| 场景 | 唯一实现 | 要点 |
|---|---|---|
| 页面容器与页头 | `PageContainer`、`PageSection` | `width` = default 960 / wide 1360 / full；页面不自写最大宽度和外边距 |
| 只读详情浮层 | `DetailSheet` | 只读；编辑是另一个动作 |
| 编辑浮层 | `EditSheet` | 原生 `<form>`，固定底部「取消 / 提交」；`busy` 时锁定提交且不可关闭；`error` 置顶并获得焦点 |
| 其他复杂浮层 | `ResponsiveSheet` | 手机 `mobileMode` = page（默认，全屏）/ sheet（底部，最高 88dvh）/ dialog（紧凑，最高 85dvh）；平板和桌面在右侧；header / body / footer，body 唯一滚动 |
| 居中短对话框 | `WorkspaceDialog` | 2–3 个字段的短决策、选择；同样支持 `mobileMode` |
| 破坏性确认 | `ConfirmationFrame`（基于 `AlertDialog`） | 标题写明对象和后果，按钮写动作（A-08） |
| 标签导航 | `ResponsiveTabs` / `ResponsiveTabsList` | 单行、可横向滚动、边缘渐隐、激活项自动可见 |
| 表单 | `FormSection`（`columns={2}`）、`FormField`（label / hint / error / required） | 字段 id 和 aria 自动关联 |
| 表单操作区 | `FormActions`（`status`、`sticky`）、`InlineForm` | 浮层内用 `EditSheet` 底栏 |
| 异步任务 | `AsyncTaskStatus` | queued / running / succeeded / failed / cancelled；受理不等于完成，失败给重试，技术详情折叠 |
| 页内提示 | `Feedback`（information / action-required / warning / error / success / progress） | 不再写近似提示框 |
| 列表、详情、空态、加载 | `DataState`、`RecordList` + `RecordListItem`、`DetailFields`、`EmptyState`、`LoadingState` | `DataState` 统一加载 / 失败 / 部分失败保留旧数据 / 空态 |
| 操作回执 | sonner `toast` | 见 C-06 |
| 手机底部导航 | `MobileNavigation` | 五项，64px + 安全区 |

检查：[diff] `echo "$ADDED" | grep -nE "from ['\"]@/components/ui/(sheet|dialog|empty)['\"]" | grep -v 'src/components/'`（页面直接用底层 sheet / dialog / empty 原语时，必须在 PR 里说明为什么上表不适用）

**K-03 重复组件收敛**　当遇到下列旧实现时，新代码不得再引用，改到相关页面时迁到右列：

| 旧实现 | 迁到 |
|---|---|
| `ui/empty`、`Presentation.ReadState`、`ReaderFeedback` | `EmptyState` / `DataState` |
| `InlineFeedback`、`components.ActionFeedback`、`ResultFeedback`、页面里直接用 `ui/alert` | `Feedback`（页内）或 `toast`（回执） |
| `PageSkeleton`、页面里直接用 `ui/spinner` | `LoadingState`、`DataState`；按钮内等待用 `Button` 的加载态 |
| `controls.DialogFrame`、`controls.DrawerFrame`、`components.DetailDrawer`、`TaskRecordDialog` 的自有外壳、`v3/proto/components/overlay.js` | `DetailSheet` / `EditSheet` / `ResponsiveSheet` / `WorkspaceDialog` |
| `WorkspacePageHeader`、`RecordPageHeader`、`RecordShell` | `PageContainer` 页头（第一批 UI 任务先把页头能力补进 `PageContainer`，再迁移） |
| `CommandDialog`、`WorkspaceQuickJump` | `WorkspaceCommandDialog` |
| `controls.ActionButton`、`controls.Badge`、`controls.Textarea`、`v3/proto/components/forms.js` | `ui/button`、`ui/badge`、`ui/textarea` |
| `v3/proto/components/toast.js`（`configureToast`） | sonner `toast` |

检查：[diff] `echo "$ADDED" | grep -nE '\b(InlineFeedback|ActionFeedback|ReadState|PageSkeleton|DialogFrame|DrawerFrame|DetailDrawer|RecordPageHeader|WorkspacePageHeader|ActionButton|configureToast|WorkspaceQuickJump)\b'`

**K-04 新组件准入**　当上表确实没有合适模式而要新增共享组件时，应：先放进 `src/components/patterns/` 并从 `index.ts` 导出；先加入 UI Lab（`ui-lab/fixtures/gallery-catalog.ts` + `gallery.tsx`），覆盖适用的正常 / 长文本 / 空态 / 加载 / 失败 / 禁用状态和三个视口；再接入页面；同时在 K-02 表里登记。检查：[人工] `pnpm --filter @fluctlight/web ui-lab` 打开 `/ui-lab/?fixture=gallery&component=<名称>`，每个状态都能切换；K-02 表已更新。

**K-05 几何归属**　当需要改浮层的宽、高、内边距、overflow、定位时，应只改 `styles/overlay.css` 或增加共享变体；组件样式在 `styles/patterns.css`。业务 CSS 不得覆盖共享组件的关键几何；修 UI Bug 要修共享模式或它的用法，并补上能复现问题的浏览器用例，不能只补一条覆盖样式。检查：[命令] `node scripts/unit-test.mjs test/overlay-geometry-ownership.test.mjs`（在 `apps/web` 下运行）

**K-06 旧命令式 UI 冻结**　当涉及 `src/v3/`、`src/v3-domain/`、`DomainPrimitives` 桥接或 `.ui-form-row` / `.ui-actions` / `.ui-stack` 旧布局类时，应只修 Bug，不新增页面、不扩展功能；要加功能的页面先迁成 React。禁止新增 `innerHTML`。检查：[diff] `echo "$ADDED" | grep -nE 'innerHTML|insertAdjacentHTML'`

**K-07 一个页面一种写法**　当写样式时，新代码优先用 Tailwind 工具类 + token；需要手写 CSS 时放进对应页面或模式的 CSS 文件，类名按页面前缀命名，不新增全局类。禁止 `!important`（覆盖第三方内联样式除外，需注释原因）。检查：[diff] `echo "$ADDED" | grep -n '!important'`

**K-08 状态与数据**　当页面读取数据时，应通过 `src/react-app/hooks/`（如 `use-domain-read`、`use-cursor-page`）和 `src/state/*` 的 store，组件里不直接 `fetch`；加载、失败、空态交给 `DataState`。检查：[diff] `echo "$ADDED" | grep -nE '\bfetch\(' | grep -vE 'src/(state|lib)/|browser-client'`

---

## 4. 基础规范（底线，U）

> 共 85 条，与参考库「基础规范」轨道一一对应，一条不删。写法是本仓库的落地方式。

### 4.1 布局与间距

**U-01 内边距大于组内间距**　当容器里有多个子项时，应满足 padding ≥ 1.25 × gap（`p-5` 配 `gap-4` 以内，`p-4` 配 `gap-3`）；标签与输入框间距 4–6px（`gap-1`/`gap-1.5`）；不同语义组之间 20–24px（`--form-section-gap`、`gap-5`/`gap-6`）。不靠逐行分割线补偿。检查：[人工] 关掉边框和分割线后，仅凭留白能分清容器、分组、单项。来源：`padding-gap-proximity`

**U-02 用留白代替分割线**　当排同级列表项时，应用 4–8px 间距或悬停浅底区分，禁止逐项 `border-bottom`；只在跨语义大区块之间用一条 `--border` 细线，上下留 16–24px；容器有边框时末项不留底边。检查：[人工] 列表里没有连续重复横线。来源：`divider-whitespace`

**U-03 多字号基线对齐**　当不同字号文字同行（数值配单位、标题配时间）时，应用 `items-baseline` + `gap-1`–`gap-2`；同行图标用 `self-center` 单独校准。检查：[人工] 同行大小字底部对齐。来源：`baseline-alignment`

**U-04 同排卡片对齐**　当同排多张结构一致的卡片时，应用 Grid `subgrid`（`grid-row: span N` 与子元素数一致）让标题、描述、操作区同行齐平，不写死卡片高度；不支持时底部操作区 `mt-auto`。检查：[人工] 同排卡片的按钮在一条线上。来源：`css-subgrid-cards`

**U-05 侧栏标题对齐图标**　当侧栏有分组标题时，应与菜单项共用同一水平内边距，标题左缘对齐下方图标左缘；折叠成图标栏时隐藏分组标题。检查：[人工] 桌面侧栏标题与图标左缘同一竖线。来源：`sidebar-header-alignment`

**U-06 同心圆角**　当圆角容器内嵌圆角元素时，内层圆角 = max(0, 外层圆角 − 内边距)；内层是胶囊或小按钮时可保留自身圆角。检查：[人工] 嵌套拐角处边壁厚度均匀。来源：`concentric-radius`

**U-07 少嵌套、细边框**　当做卡片和分组时，卡片嵌套最多一层，禁止带边框的卡片里再套带边框的卡片；外框用 1px `--border`，内部子区块只用底色差（`--secondary`/`--muted`）、圆角或间距区分。检查：[人工] 页面没有两层可见边框嵌套。来源：`nested-cards-hairline`

**U-08 头像叠层与角标**　当叠放人格头像时，相邻负边距约为直径的 25–30%，外环用 `box-shadow: 0 0 0 2px` + 所在容器底色变量（不写死白色），超过 4–5 个用同尺寸 `+N` 收尾；计数角标 `min-w-[18px] h-[18px] px-[5px] rounded-full tabular-nums`，超过 99 显示 99+。检查：[人工] 在 UI Lab 用 1、9、10、120 检查角标形状。来源：`avatar-stack-badge`

**U-09 吸顶与层叠隔离**　当列表上方有吸顶栏时，吸顶栏 `sticky top-0` + `--z-sticky` + 不透明底；列表里含定位角标或遮罩的卡片加 `isolate`；禁止加码 z-index 或 `translateZ(0)` 代替。检查：[门禁] 卡片滚过吸顶栏时角标在栏下。来源：`sticky-header-isolation`

**U-10 导航与正文共容器**　当页面有顶栏和正文时，顶栏通栏背景，内部内容与正文共用 `PageContainer` 的最大宽度和左右边距，禁止在导航里单独写一套 padding / max-width。检查：[人工] 页头左缘与正文左缘在一条竖线上。来源：`shared-navbar-container`

**U-11 预留滚动条槽位**　当滚动容器会动态增减内容或打开浮层锁滚动时，应在根滚动容器和动态列表上声明 `scrollbar-gutter: stable`，不手写 padding-right 补偿。检查：[门禁] 打开浮层前后正文横向偏移为 0。来源：`scrollbar-gutter-stable`

**U-12 树形缩进几何**　当出现多级树（如记忆分类、世界地点层级）时，缩进和引导线由 `--icon`、`--gap` 推导，引导线落在父图标中心，不逐层硬写像素。检查：[人工] 改 `--gap` 后全树对齐不乱。来源：`tree-sidebar-thread-geometry`

**U-13 Grid 侧栏吸顶**　当两栏 Grid 里侧栏要吸顶时，侧栏加 `self-start`，祖先不得有 `overflow: hidden/auto`，超高时 `max-h-[calc(100svh-32px)] overflow-y-auto`。检查：[人工] 桌面长页面滚动时侧栏吸顶。来源：`grid-sticky-align-start`

**U-14 Grid 用 minmax(0, 1fr)**　当写多列 Grid 时，用 `minmax(0,1fr)`（`grid-cols-[repeat(2,minmax(0,1fr))]` 或 Tailwind `grid-cols-2` 已是 minmax(0,1fr)），禁止裸 `1fr`。检查：[diff] `echo "$ADDED" | grep -nE 'grid-template-columns:[^;]*[^(,]\s1fr'`　来源：`grid-minmax-zero`

**U-15 auto-fill 与 auto-fit**　当做自适应卡片网格时，结果数可能很少且要保持统一卡宽（角色库、衣柜、媒体）用 `auto-fill`；概览指标卡要铺满用 `auto-fit`；最小列宽写 `min(220px, 100%)` 防窄屏溢出。检查：[人工] 只有 2 张卡时卡宽符合预期。来源：`grid-auto-fill-vs-fit`

### 4.2 排版与截断

**U-16 三级字阶、字重与字距**　当排定文字时，明度只用三档（`--foreground`、`--muted-foreground`，确需第三档时新增 token，不用 `text-foreground/70` 透明度）；同一卡片字号不超过三档；20px 标题 600 + `tracking-[-0.025em]`；≤14px 正文禁止 700 及以上。检查：[diff] `echo "$ADDED" | grep -nE 'text-foreground/[0-9]+|font-bold|font-extrabold|font-black'`　来源：`hierarchy-weight-tracking`

**U-17 等宽数字**　当显示会刷新的数值（计时、进度、计数、相对时间）或纵向对齐的数据列时，加 `tabular-nums`，数值列右对齐。检查：[人工] 改动中的计数、时间、百分比带 `tabular-nums`。来源：`tabular-numbers`

**U-18 Flex 截断**　当 Flex 行里有可能很长的文本（人格名、地点名、消息摘要）时，文本项 `min-w-0 flex-1` + `truncate` 或 `line-clamp-2`，右侧按钮、徽章、时间 `shrink-0`，无空格长串加 `break-all`/`[overflow-wrap:anywhere]`。检查：[门禁] 长文本 fixture 下不溢出、右侧元素完整。来源：`line-clamp-flex`

**U-19 中部截断**　当显示带扩展名或哈希尾的长串（文件名、任务 ID、请求号）时，用前后两段中部截断，保留尾部 6–8 字符，外层保留完整 `title` 和可复制文本；短于 12 字符退回尾部截断。检查：[人工] 诊断页长 ID 缩窄后仍能看到尾段。来源：`middle-truncation`

**U-20 键值双列对齐**　当展示属性列表（`DetailFields`、诊断详情）时，用 `<dl>` + Grid 双列（`minmax(88px,120px) minmax(0,1fr)`，列距 12px，行距 8px，`items-baseline`），标签用次级色、不加冒号；容器窄于 280px 时退为上下堆叠。检查：[人工] 详情面板标签列对齐。来源：`key-value-alignment`

**U-21 悬挂缩进**　当渲染多行有序列表或要点时，每项 `grid-cols-[20px_minmax(0,1fr)] items-baseline`，序号放左槽，两位数序号加宽到 26–28px，不用 `list-inside`。检查：[人工] 折行文字对齐同一竖线。来源：`hanging-indent`

**U-22 长文行宽**　当展示长段正文（日记、记忆正文、人格设定说明）时，段落 `max-w-[62ch]`，宽表、代码块、配图可占满容器。检查：[人工] 桌面 1440 下日记正文每行不超过约 40 个汉字。来源：`prose-measure-ch`

**U-23 200% 字号不截断**　当容器装文字时，不写固定像素高度配 `overflow-hidden`，改 `min-h` + rem/em 内边距；行高用无单位倍数（正文 1.5，标题 1.3）；按钮不写死宽度，按钮组 `flex-wrap`。viewport 应允许用户缩放（当前 `user-scalable=no` 与此冲突，见 D-10，裁定前不新增阻止缩放的写法）。检查：[人工] 浏览器默认字号调到 200% 时没有字被切或重叠。来源：`text-scaling-200`

**U-24 文案变长与方向**　当写含文案的控件时，用 `min-w` + `px` 而不是固定宽度，按钮组可换行；方向样式优先用逻辑属性（`ms-`/`me-`/`ps-`/`pe-`/`start-`/`end-`、`text-start`）。RTL 翻转暂缓（产品只有中文）。检查：[人工] 把按钮文案加长一倍不溢出。来源：`rtl-text-expansion`

### 4.3 颜色、层级与主题

**U-25 灰度明度与焦点预算**　当设计页面时，单视口至少一处明确主焦点，高对比焦点不超过 2–3 处；主强调色只给主焦点，侧栏图标、筛选器、装饰不同时高亮。检查：[人工] 截图转灰度后能一眼找到主操作。来源：`visual-density-skeleton-test`

**U-26 状态只标异常项**　当列出状态（任务列表、检查结果、配置校验）时，正常项用 `--muted-foreground` 中性文字，只有需要处理的异常项才用警示色徽标 + 图标 + 文字，并在同行给修复入口。检查：[人工] 多数正常时没有大片绿色胶囊。来源：`selective-status-signal`

**U-27 对比度底线**　当设置文字和控件颜色时，正文、说明、状态文字与背景对比度 ≥ 4.5:1；输入框边框、开关轨道、图标按钮边界 ≥ 3:1；不用透明度调浅文字。检查：[人工] 用 DevTools 对比度面板逐个检查新增配色。来源：`contrast-ratio-wcag`

**U-28 不只靠颜色**　当表达状态或错误时，同时用外形不同的图标（`CircleCheck`、`TriangleAlert`、`CircleX`）和文字；表单错误除红框外有图标和原因，并加 `aria-invalid` 与 `aria-describedby`。检查：[人工] 转灰度后仍能分辨状态。来源：`colorblind-redundant-signal`

**U-29 声明 color-scheme**　当前只有亮色，应在 `:root` 声明 `color-scheme: light`，`index.html` 配 `<meta name="color-scheme" content="light">`；将来加暗色时随主题切换。检查：[命令] `grep -n 'color-scheme' apps/web/src/styles/react.css apps/web/index.html` 有输出。来源：`dark-color-scheme-scrollbar`

**U-30 根节点底色**　当设置页面底色时，在 `html` 上声明 `background-color: var(--background)`，`body` 继承并 `min-h-dvh`；同步 `<meta name="theme-color">`。检查：[人工] 手机下拉回弹时不露白。来源：`root-canvas-background`

**U-31 主题同步切换（暂缓：仅亮色）**　将来加暗色主题时，切换前给根元素加禁用过渡的类，单帧同步切换或用 View Transitions 整屏淡变；不靠各组件各自的颜色过渡。来源：`clean-theme-switch`

**U-32 暗色层级（暂缓：仅亮色）**　将来加暗色主题时，层级越高底色越浅（每层亮度 +4–6%），浮层配 1px 半透明边框和顶边微亮线，不靠浓重黑阴影。来源：`dark-mode-elevation`

**U-33 毛玻璃不在父级淡入**　产品方向不用毛玻璃；如确需 `backdrop-filter`，它和 opacity 过渡必须挂在同一元素上，祖先全程 `opacity: 1`，并提供 `prefers-reduced-transparency` 降级。检查：[diff] `echo "$ADDED" | grep -n 'backdrop-filter\|backdrop-blur'`（有输出须在 PR 说明）　来源：`backdrop-fade-pitfall`

### 4.4 交互与反馈

**U-34 按钮层级**　当一个卡片、浮层底栏或工具栏有多个按钮时，最多 1 个实心 `default` 主按钮，其余用 `outline` / `secondary` / `ghost`；不可逆动作用 `destructive` 并与主按钮拉开距离；加载态 `aria-busy` 且宽度不塌（U-76）。检查：[人工] 每个操作组主按钮 ≤ 1。来源：`button-hierarchy`

**U-35 触控热区**　当做图标按钮时，图标保持 16–20px，热区在触屏 ≥ 44×44px、桌面 ≥ 32×32px（`--touch-target`，或透明 `::after` 扩展）；必须有 `aria-label`；相邻热区不重叠。检查：[门禁] phone-390 下图标按钮命中盒 ≥ 44px。来源：`touch-target`

**U-36 静态容器不加悬停**　当容器只做布局或展示时，保持默认光标，禁止 hover 抬升、阴影、边框高亮、变色；悬停和手型只给真正可点击的 `<button>`、`<a>` 或整卡交互根。检查：[人工] 悬停高亮的区域点任意处都有动作。来源：`static-hover-trap`

**U-37 悬停不推挤**　当做悬停或选中态时，禁止改字重、字号、字距、边框宽度、横向内边距；选中需加粗时用隐藏粗体副本占位。检查：[diff] `echo "$ADDED" | grep -nE 'hover:(font-|text-(xs|sm|base|lg)|px-|border-[0-9]|tracking-)'`　来源：`hover-layout-shift`

**U-38 交互控件禁选中文字**　当做按钮、Tab、步进器、可点切换行时，加 `select-none`；正文、ID、错误信息、日志保持可选可复制，禁止给 `body` 或整张详情卡加 `select-none`。检查：[人工] 连点 Tab 5 次不出现选区；诊断页 ID 可复制。来源：`interactive-user-select`

**U-39 禁用态去可点外观**　当控件禁用时，压平为中性底面，去掉阴影、悬停和按压反馈，`cursor-not-allowed`，并就近说明解锁条件；需要读屏读原因时用 `aria-disabled` + `aria-describedby`。检查：[人工] 禁用主按钮旁有原因说明。来源：`disabled-state-affordance`

**U-40 高频操作外露**　当列表行或卡片有操作时，最高频 1–2 个直接外露，其余放单层「…」菜单，菜单项写动宾短语；删除、归档放菜单底部并隔开。检查：[人工] 行内外露操作 ≤ 2。来源：`primary-action-scent`

**U-41 菜单按可用性分组**　当菜单里有因前置条件不可用的项时，可用项在上，不可用项归到分隔线后的底部分组并写明原因和解锁入口，用 `aria-disabled` 保持可读。检查：[人工] 打开菜单首组全部可执行。来源：`grouped-availability-menu`

**U-42 渐进披露限两层**　当做详情和设置时，第一层是工作区，第二层是一个浮层；禁止在浮层里再开第三层遮罩，子配置用行内分段控件、折叠区或跳整页。检查：[人工] 任何流程最多一层遮罩。来源：`max-two-level-disclosure`

**U-43 弹层栈逐层关闭**　当浮层嵌套（浮层里的下拉、Popover）时，Esc 和外部点击只关最上层；Esc 关闭后焦点回到触发器。Radix 已实现，自写浮层不得绕开。检查：[门禁] 浮层内打开下拉后按 Esc 只关下拉。来源：`layered-dismiss-stack`

**U-44 弹窗锁焦点与返还**　当打开浮层时，焦点进入浮层，Tab 只在浮层内循环，Esc 关闭，关闭后焦点回触发器；触发器已被删除时移到相邻项或区块标题。检查：[门禁] 键盘打开、Tab 一圈、Esc 后焦点回触发器。来源：`modal-focus-trap-return`

**U-45 删除后焦点恢复**　当删除持有焦点的列表项时，焦点按「顶替原位的项 → 新末项 → 空态控件」顺延，不掉回 `body`。检查：[人工] 键盘连续删除多项不丢焦点。来源：`focus-recovery`

**U-46 报错保留输入与重试**　当提交失败时，绝不清空已填内容；把技术错误码换成直白原因并说明内容已保留；主按钮切为「重试保存」，用户改动后恢复为「保存」；不可重复的请求带幂等键。检查：[门禁] 失败 fixture 下表单值保留。来源：`recoverable-error-state`

**U-47 流式消息底部锚点**　当聊天消息列表有新消息或流式输出时，用户在底部（距底 ≤ 24px）自动跟随，上滑后解除并在底部中间浮现「回到最新」按钮；消息容器 `role="log"`；图片撑高不算用户上滑。检查：[门禁] 上滑后新消息不抢位置，点回底按钮回到底部。来源：`streaming-scroll-anchor`

**U-48 悬停浮卡离开边界**　当列表单项有悬停预览时，enter/leave/focus/blur 绑在单项上，离开 80–100ms 后关闭，滚动和路由切换立即关闭。检查：[人工] 指针移到行尾空白 120ms 内收起。来源：`hover-leave-scope`

**U-49 安全多边形**　当有悬停展开的子菜单或宽触发器浮卡时，用带缓冲的安全多边形防误切，停顿 80ms 释放，保留 focus-within 与 Esc；优先改为点击展开以避开此问题。检查：[人工] 斜向移到子菜单不误关。来源：`submenu-safe-triangle`

**U-50 浮层方向与按压**　当下拉和弹出层展开时，`transform-origin` 对齐触发边，起始 `translateY(-6px) scale(0.96)`，进场 `--duration-base` + `--ease-out`，退场 `--duration-fast` + `--ease-in`；按钮按下 `active:scale-[0.97]`；列表错峰按 P-11 封顶。检查：[人工] 浮层从触发器方向展开。来源：`directional-origin-motion`

**U-51 状态连续滑动**　当 Tab 高亮、分段控件指示器、手风琴切换时，用单一指示元素连续滑动（`--duration-slow` + `--ease-out`），手风琴用 `grid-template-rows: 0fr→1fr`；减弱动效时直接切换。检查：[人工] 切换 Tab 指示器滑动而不是跳。来源：`snap-vs-slide`

**U-52 减弱动效**　当有位移、缩放、视差动画时，在 `prefers-reduced-motion: reduce` 下改成约 140ms 原地淡入；不一刀切关掉所有动画，加载和进度反馈保留。检查：[命令] `grep -n 'prefers-reduced-motion' apps/web/src/styles/react.css` 有输出，且新增动画在其中有降级。来源：`reduced-motion-fallback`

**U-53 移动端触控打磨**　当面向触屏时，交互控件 `-webkit-tap-highlight-color: transparent` 并给 `:active` 反馈；所有 hover 高亮包在 `@media (hover: hover) and (pointer: fine)` 里（Tailwind v4 的 `hover:` 已如此）；打开遮罩时同步 `theme-color` 与安全区底色。检查：[门禁] phone-390 点击后无粘滞悬停。来源：`mobile-web-polish`

**U-54 导航间隙无死区**　当导航项之间用 gap 留缝时，用透明伪元素覆盖间隙，滑过相邻项 hover 连续不闪。检查：[人工] 指针在侧栏项之间移动不闪断。来源：`nav-gap-dead-zone`

### 4.5 表单与输入

**U-55 失焦校验与即时消错**　当校验表单字段时，首次输入不报错，失焦或提交后才显示具体修正建议；已报错的字段一旦输入合法立即清除；`aria-invalid` + `aria-describedby`，提交失败焦点移到第一个错误字段；不清空输入。检查：[门禁] 输入→失焦报错→改对后错误消失。来源：`inline-validation`

**U-56 标签不用占位符代替**　当做表单字段时，每个字段都有可见 `<label>`（`FormField` 已提供），占位符只写格式示例，规则写在下方提示里；只有全局搜索框可用视觉隐藏标签。检查：[diff] `echo "$ADDED" | grep -nE 'placeholder=' `（逐条确认有对应 label）　来源：`label-vs-placeholder`

**U-57 自增高输入框**　当做多行输入（聊天输入栏、评论、留言）时，只有一层外框，`textarea` 无边框、`resize-none`，按内容增高到 120–180px 后内部滚动；发送按钮放底部独立栏，不压在文字上；Enter 发送（非输入法组合态）、Shift+Enter 换行；发送后高度复位。检查：[门禁] 输入 10 行文字不被按钮遮挡。来源：`unified-autogrow-composer`

**U-58 输入法组合态防误发**　当 Enter 触发发送或提交时，先判断 `e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229`，组合态不提交；组合态期间不改写受控值。检查：[diff] 新增的 `onKeyDown` 里处理 `Enter` 的位置都有 `isComposing` 判断（`echo "$ADDED" | grep -n "'Enter'"` 逐条确认）。来源：`ime-composition-guard`

**U-59 字数计数**　当字段有长度上限（人格设定、简介）时，不用 `maxLength` 硬截断，显示等宽剩余字数，超出部分标红并禁用提交。检查：[人工] 超限后草稿保留、提交禁用。来源：`character-counter`

**U-60 编号用文本输入**　当输入验证码、手机号、编号时，用 `type="text" inputMode="numeric"`，以字符串保存前导零；只有真正的数量才用数字输入。检查：[diff] `echo "$ADDED" | grep -n 'type="number"'`（逐条确认是数量）　来源：`inputmode-numeric`

**U-61 框宽按内容**　当表单有短字段（时间、日期、数量）时，宽度按预期字符数估算并同行配对，长字段占满一行；手机端自动换行。检查：[人工] 时间字段不被拉满整行。来源：`proportional-inputs`

**U-62 长数字分段**　当展示或输入长数字时，按自然节拍分段，复制和提交用纯数字，输入时保持光标位置。当前产品少见，出现时适用。来源：`digit-grouping`

**U-63 步进器边界**　当做数量步进器时，到达上下限禁用对应按钮，数值 `tabular-nums` 固定宽，按钮 `select-none touch-manipulation`，支持方向键和长按连步。检查：[人工] 到上限 + 按钮禁用。来源：`stepper-bounds`

**U-64 自动整理输入格式**　当输入网址、编号时，先去空格、补协议头、统一大小写再校验；不在打字中途改写输入框，可在下方预览整理结果。检查：[人工] 粘贴带空格的值不报错。来源：`forgiving-input-formats`

**U-65 原地编辑**　当标题类字段（人格名、世界名、分组名）支持原地编辑时，静止态与编辑态尺寸一致，点击或 Enter 进入并全选，Enter / 失焦提交，Esc 还原；空值回滚；处理输入法组合态；失败回退并行内提示。检查：[人工] 切换编辑态周围不位移。来源：`inline-edit`

**U-66 密钥掩码**　当展示 API Key、Token、Provider 密钥时，单行等宽，默认只露前缀与末 4 位，中间固定 12–16 个圆点；复制始终复制完整值，1800ms 内显示「已复制」；显隐按钮 `aria-pressed`。检查：[人工] 管理中心模型密钥默认掩码。来源：`secret-field`

### 4.6 键盘与焦点

**U-67 焦点环**　当交互元素获得键盘焦点时，用 `focus-visible:` 显示 ≥ 2px 焦点环（`--ring`），禁止无替代的 `outline-none`；贴边滚动列表内的行用内嵌焦点环（`outline-offset: -2px`）。检查：[diff] `echo "$ADDED" | grep -nE 'outline-none|outline:\s*none' | grep -v 'focus-visible'`　来源：`focus-ring-visible`

**U-68 Roving tabindex**　当做工具栏、标签栏、单选组等复合控件时，整组只占一个 Tab 停靠点，组内方向键和 Home/End 移动并记住位置（Radix 的 Tabs、ToggleGroup、RadioGroup 已实现）。检查：[门禁] Tab 进组一次，方向键切换。来源：`roving-tabindex`

**U-69 稳定列表 key**　当列表支持删除、插入、筛选、排序时，`key` 用稳定 id，禁止数组下标或渲染时现算随机值。检查：[diff] `echo "$ADDED" | grep -nE 'key=\{(i|idx|index)\}|key=\{[^}]*\$\{(i|idx|index)\}|key=\{(Math\.random|crypto\.randomUUID|Date\.now)'`　来源：`list-stable-key-id`

**U-70 筛选状态进地址栏**　当列表页有标签、筛选、排序、分页时，把值得刷新保留的条件写进 hash 路由的查询参数，后退能回到上一次筛选；搜索框连续输入用 `replaceState` 防抖。检查：[人工] 筛选后刷新条件不丢。来源：`url-state-back-behaviour`

### 4.7 移动端与视口

**U-71 稳态视口单位**　当设置全屏高度时，可滚动页面的首屏用 `min-h-svh`（并写 `100vh` 兜底）；不滚动的应用壳、浮层和抽屉用 `100dvh`；横向铺满用 `w-full` 不用 `100vw`。检查：[diff] `echo "$ADDED" | grep -nE '100vw|w-screen'`　来源：`stable-mobile-viewport-units`

**U-72 软键盘不顶飞布局**　当页面有底部输入栏时，viewport 保留 `interactive-widget=resizes-content`，外壳 `100dvh` 纵向 flex，消息区 `flex-1 min-h-0 overflow-y-auto`，顶栏和输入栏 `shrink-0`；iOS 用 `visualViewport` 兜底（`App.tsx` 已有）。检查：[人工] 真机弹出键盘时顶栏和最新消息可见（模拟器不能代替）。来源：`viewport-interactive-widget`

**U-73 切断弹层滚动链**　当做浮层内容区、抽屉、下拉列表时，加 `overscroll-contain`；页内嵌的局部滚动框不加；短浮层仍要锁背景滚动。检查：[人工] 浮层滚到底不带动背景。来源：`overscroll-contain`

**U-74 transform 困住菜单**　当卡片列表里的菜单被相邻卡片挡住时，不加大菜单 z-index，检查父卡片的 transform/filter/opacity，打开时抬升父卡片，或把菜单放进 Portal（Radix 默认 Portal）。检查：[人工] 末行卡片菜单不被遮挡。来源：`transform-stacking-trap`

**U-75 宽面板展开不重排**　当横向展开侧栏或面板时，外层裁切容器过渡宽度，内层锁定宽度，收起态加 `inert`。检查：[人工] 展开过程中文字不反复折行。来源：`width-reveal-no-reflow`

### 4.8 媒体、性能与稳定布局

**U-76 状态文案按钮防抖宽**　「保存 / 保存中 / 已保存」「复制 / 已复制」切换的按钮，用 `inline-grid` 叠放所有状态文案，非当前态 `invisible` + `aria-hidden`，按最长文案锁宽，不写固定 `min-width`。检查：[人工] 点击后相邻按钮横向偏移为 0。来源：`fixed-width-stateful-button`

**U-77 预留媒体尺寸**　当显示图片、视频、异步卡片（人格照片、动态配图、衣柜单品）时，容器先声明 `aspect-ratio` 或固定高度并有占位底色，`object-cover`/`object-contain`；可切换画板锁定 `min-h`。检查：[门禁] 图片加载前后下方元素位置不变。来源：`reserved-media-stage-cls`

**U-78 交互性能**　当做长列表、画廊、浮层时，全屏遮罩用纯半透明色不叠毛玻璃动画；超过 30 条带缩略图的列表考虑虚拟化或分页；不在 `onMouseEnter` 里调 `scrollIntoView`；滚动回调用 rAF。检查：[人工] DevTools Performance 录制交互无长任务。来源：`ui-perf-bottlenecks`

**U-79 批量读写布局**　当脚本测量布局（瀑布流、动态行高）时，先全部读再统一写，放进同一 rAF。检查：[人工] 代码评审时确认循环内无读写交替。来源：`layout-thrashing-batch`

**U-80 虚拟滚动边界**　当自写虚拟列表时，最大滚动值用 `el.scrollHeight - el.clientHeight`，写入后回读实际 `scrollTop`。当前无虚拟列表，出现时适用。来源：`virtual-scroll-clamp`

**U-81 字体指标匹配**　当引入网络字体时，配校准过的本地兜底字体（`size-adjust` 等）。当前使用系统字体栈，无网络字体，出现时适用。来源：`matched-font-fallback`

### 4.9 表格与数据

**U-82 宽表首列冻结**　当诊断、数据页有横向滚动宽表时，首列 `sticky left-0` + 不透明底，横向滚动后才显示接缝阴影，数值列右对齐 `tabular-nums`。检查：[人工] 横向滚动时首列不动。来源：`sticky-column`

**U-83 筛选表格斑马纹**　当表格可筛选且有斑马纹时，过滤行用 `hidden` 属性，选择器用 `:nth-child(even of :not([hidden]))`。检查：[人工] 筛选后相邻行不同色。来源：`filtered-zebra-striping`

**U-84 拖拽手柄防误选**　当有可拖拽分割条或滑块时，手柄 `select-none touch-none`，拖拽期间临时禁用正文选区，松手恢复。当前少见，出现时适用。来源：`drag-handle-user-select`

**U-85 按钮写清动作**　当写确认浮层时，标题写明操作和对象（「永久删除 3 条记忆？」），按钮写「动词 + 对象」（「保留」「删除 3 条记忆」），不写「确定 / 是 / 否」；按钮 `whitespace-nowrap`。检查：[diff] `echo "$ADDED" | grep -nE '>\s*(确定|是|否|确认)\s*<'`　来源：`action-led-button-copy`

---

## 5. 去 AI 味（底线，A）

**A-01 按钮按对齐边排序**　当一组按钮右对齐（浮层底栏、卡片右下）时，左轻右重，实心主按钮贴右缘；左对齐（长表单底部）时左重右轻；纵向堆叠（手机底部浮层）时上重下轻，主按钮全宽置顶。全产品统一，不混排；底栏里独立的危险操作推到最左。检查：[人工] 所有 `EditSheet` / `WorkspaceDialog` 底栏主按钮在右。来源：`button-weight-order`

**A-02 不用左侧高亮竖条**　当做提示块、卡片分区、列表 hover/active 态时，禁止单侧 3–4px 彩色竖条（`border-l-4`、左侧绝对定位竖条），改用全周 1px 细边、柔和底色和文字明度；只有 Markdown 引用块例外。检查：[diff] `echo "$ADDED" | grep -nE 'border-l-[2-8]|border-left:\s*[2-8]px'`　来源：`left-accent-bar-slop`

**A-03 删除套话**　当写界面文案时，删掉「此外」「值得注意的是」「赋能」「无缝」「开启……之旅」这类空转开场和模型套话。检查：[diff] `echo "$ADDED" | grep -nE '值得注意|此外，|赋能|无缝|之旅|一站式|全方位'`　来源：`writing-ui-copy`

**A-04 不卖萌、不叫喊**　当写提示和反馈时，不用感叹号轰炸、过度口语或拟人卖萌（「搞定啦！」「哎呀，开小差了」）。人格自己说的话不受此限，系统界面文案受限。检查：[diff] `echo "$ADDED" | grep -nE '！|啦[!！]|哎呀|呜呜'`　来源：`writing-ui-copy`

**A-05 动词直说动作**　当写按钮和操作说明时，动词直说，不名词化（「执行删除操作」→「删除」），不留内部黑话和模糊指代（界面上不出现 turn id、correlation id、英文键名、`model-runs` 之类内部值）。检查：[人工] 普通用户页面看不到内部标识和英文键名。来源：`writing-ui-copy`

**A-06 不用装饰 emoji 和凑数标题**　当写标题和提示时，禁止装饰性 emoji 和「重点掌握这三件事」式凑数结构。检查：[diff] `echo "$ADDED" | grep -nP '[\x{1F300}-\x{1FAFF}\x{2600}-\x{27BF}]'`　来源：`writing-ui-copy`

**A-07 短文案不加句号**　当写标题、按钮、标签、表单提示、单句 Toast、空态标题时，末尾不加「。」；两句以上的连续说明正常加句号。检查：[diff] `echo "$ADDED" | grep -nE "(title|label|placeholder|aria-label)=['\"][^'\"]*。['\"]"`　来源：`writing-ui-copy`

**A-08 按钮写具体动作**　当写按钮时，用具体动词或「动词 + 对象」（「保存设置」「重新生成」），不用空泛的「确定」「提交」。与 U-85 一起检查。来源：`writing-ui-copy`

**A-09 错误说清原因和下一步**　当写错误提示时，同时写客观原因和下一步（「请求超时，请检查网络后重试」），不写「操作失败」「出错了」；技术详情折叠在后面。检查：[diff] `echo "$ADDED" | grep -nE "['\"](操作失败|出错了|发生错误|未知错误)['\"]"`　来源：`writing-ui-copy`

**A-10 占位符不重复标签**　当标签已经说明字段时，占位符直接给格式示例，不重复标签或写「请输入……」。检查：[diff] `echo "$ADDED" | grep -nE "placeholder=['\"]请输入"`　来源：`writing-ui-copy`

**A-11 时间写给人看**　当显示时间时，不显示 ISO 字符串、UTC 时间或「北京时间」后缀；按 P-04 用相对时间和本地格式。检查：[diff] `echo "$ADDED" | grep -nE 'toISOString\(\)|北京时间' | grep -v 'dateTime='`　（来源：`relative-time`，本项目追加为底线）

---

## 6. 控件选型（C）

> 与参考库「组件用法」轨道 17 条一一对应，写成本项目的组件。

**C-01 转场语义**　同级视图切换（生活页次导航、Tab）用原位淡入（180ms，无位移）；列表进详情（手机上从列表进入详情页）用推进转场（240ms，新页从右进入）；卡片展开铺满暂不使用。减弱动效时都改 120ms 淡入。来源：`three-ai-transitions`

**C-02 Tooltip 与 Popover**　纯只读短说明用 `ui/tooltip`（悬停 / 聚焦触发，不放可交互内容，不藏必填说明和错误）；只要有按钮、链接、复制、输入，用点击触发的 `ui/popover`。来源：`popover-vs-tooltip`

**C-03 浮层选型**　破坏性确认用 `ConfirmationFrame`；2–3 个字段的短决策用 `WorkspaceDialog`（桌面宽 420–480px）；只读详情用 `DetailSheet`；编辑用 `EditSheet`；筛选、长面板用 `ResponsiveSheet`。手机上：长详情 / 编辑 `mobileMode="page"`，筛选 / 简短操作 `"sheet"`，紧凑确认 `"dialog"`。禁止把只读详情塞进居中对话框，禁止浮层里再嵌浮层（U-42）。来源：`modal-vs-drawer`

**C-04 Tabs 与分段控件**　2–5 个短词互斥选项（日 / 周 / 月、列表 / 网格）用 `ui/toggle-group`（单选）作为分段控件；超过 5 项、标签较长或切换整块内容用 `ResponsiveTabs`。禁止长标签折行塞进分段控件。来源：`tabs-vs-segmented`

**C-05 Switch 与 Checkbox**　拨动后立即生效并保存的偏好用 `ui/switch`（请求中 `aria-busy`，失败回滚并提示）；随表单点「保存」才生效的布尔项和多选用 `ui/checkbox`。禁止在 `EditSheet` 表单里放立即生效的 Switch。来源：`switch-vs-checkbox`

**C-06 Toast 与通知**　用户刚操作完的轻量回执（已保存、已删除附撤销）用 sonner `toast`，3–5 秒消失，原地更新不连弹；人格主动消息、异步任务完成、需要处理的事件进「通知与待处理」（`#/inbox`），持久保留；不可逆确认用 `ConfirmationFrame`；要对照字段修改的错误写在行内（`FormField` error）。来源：`toast-vs-notification`

**C-07 等待指示**　0.3–3 秒的按钮提交在按钮内原地显示加载并锁宽（<300ms 的延迟 250ms 再显示）；结构已知的区块首次加载用等高骨架（`DataState` / `LoadingState`）；>3 秒且可量化的任务（导入、生成图片）用确定型进度并显示 `tabular-nums` 百分比；异步任务用 `AsyncTaskStatus`。点赞类可逆操作用乐观更新（P-06）。来源：`loading-state-selection`

**C-08 空状态分级**　整页主视图空态：线框示意 + 标题 + 一句说明 + 唯一主操作；页内区块：40px 图标 + 标题 + 一句说明 + 操作；侧栏和小卡：单行迷你态（16px 图标 + 短标题 + 紧凑按钮）。区分「还没有数据」（引导新建）和「筛选无结果」（给「清除筛选」）。统一用 `EmptyState` 的变体实现。来源：`empty-state-tiers`

**C-09 Badge / Chip / Pill / Tag**　只读状态和计数用 `ui/badge`（无 hover、无手型、`tabular-nums`）；可切换的筛选条件用 `<button aria-pressed>` 芯片（`FilterChips`，迁入 patterns 后统一）；高频主动作的胶囊按钮用 `Button` 的 `rounded-full` 变体；可移除的分类标签内置独立删除按钮（带 `aria-label`）。来源：`badge-chip-pill-tag`

**C-10 Sticky 与 Fixed**　区块内吸顶（分组表头、页内目录）用 `sticky`，祖先需裁剪时用 `overflow: clip`；全局常驻的顶栏、底栏、悬浮入口用 `fixed`，并给正文预留对应边距和安全区。来源：`sticky-vs-fixed`

**C-11 截断位置**　会话名、摘要、人格名用尾部截断；带扩展名或尾号的文件名、任务 ID 用中部截断（U-19）；深层路径用头部截断（`direction: rtl` + `<bdi dir="ltr">`）。三种都补完整 `title`。来源：`truncation-strategy-choice`

**C-12 分页与加载更多**　诊断记录、任务列表、数据修订用分页（页码进地址栏）；动态、聊天历史、日记这类连续阅读用「加载更多」（写明已加载条数）或向上加载历史；不做无限滚动。从详情返回时恢复滚动位置和已加载条数。来源：`pagination-loadmore-infinite`

**C-13 窄屏宽表**　诊断与数据页的宽表在手机上：要跨行对比数值时冻结首列横向滚动（U-82）；以逐条阅读为主时转成键值卡片（`RecordListItem` + `DetailFields`）；主字段足以辨认时隐藏次要列并给展开按钮。来源：`responsive-table-strategies`

**C-14 导航结构**　按 §1.3：手机底栏五项，平板图标侧栏，桌面完整侧栏（入口超过 6 个且需分组）。三端核心入口的顺序和名称一致。来源：`nav-structure-choice`

**C-15 列表详情的展示方式**　聊天会话、通知收件箱这类连续切换的场景，桌面用左右分栏、手机退化为两步；偶尔查看单条用 `DetailSheet`；详情复杂、有多个 Tab 或需要独立链接（角色详情、世界、诊断任务）用整页，顶部有返回。来源：`master-detail-drawer-page`

**C-16 单页表单与多步向导**　3–8 个互不依赖的字段用单页表单（`FormSection` 分组）；后续选项依赖前面选择或流程很长（初始化角色）用多步向导：顶部写清共几步、第几步，已完成的步骤可点回修改且不清空，切换步骤高度过渡平滑。来源：`single-form-vs-stepper`

**C-17 底色、边框、阴影分工**　大块区域靠底色深浅分组（`--background` / `--card` / `--secondary`）；并排卡片、表格、输入框用 1px `--border`；阴影只给浮在上面的下拉、Popover、浮层（`--shadow-overlay`）。来源：`border-shadow-surface`

---

## 7. 细节打磨（P）

### 7.1 适用的规则

**P-01 行高与均衡折行**　展示标题和区块标题加 `text-wrap: balance`（6 行以内），正文段落 `text-wrap: pretty`；行高按 T-05。来源：`line-height-balance`

**P-02 按钮光学内边距**　纯文字按钮水平内边距约为垂直的 2 倍；带单侧图标的按钮，图标侧内边距减 2–4px（用 `ps-`/`pe-`），图标与文字间距 6–8px。改 `ui/button` 变体时统一处理，不在页面里逐个调。来源：`optical-button-padding`

**P-03 非对称进退场**　浮层进场 `--duration-base` + `--ease-out`，退场 `--duration-fast` + `--ease-in`；通过 Radix 的 `data-state="open|closed"` 分别声明，纯 CSS 完成，不加动画库。来源：`easing-asymmetric-exit`、`easeful-zero-js`

**P-04 相对时间**　动态、消息、通知、任务记录的时间默认显示相对时间（「3 分钟前」「昨天」），超过 30 天显示简短本地日期；用 `<time dateTime>` 包裹，悬停或聚焦显示完整本地时间。诊断页的审计时间可直接显示绝对时间，但用本地格式，不用 ISO。来源：`relative-time`

**P-05 筛选时保留旧列表**　切换筛选、排序、分页时，不把已有列表清成加载圈；保留旧行，容器 `aria-busy` + 降低不透明度 + 顶部 2px 细进度条，数据到达后原地替换。切换人格时清空旧数据，避免串号。来源：`keep-previous-data-refetch`

**P-06 乐观更新与回滚**　点赞、收藏、已读这类可逆的高频操作先翻转界面，失败立即回滚并平滑展开原因和重试；发布、删除、扣费类禁止乐观更新。来源：`optimistic-update`

**P-07 OKLCH 等亮配色**　新增状态色、人格识别色、图表色时，在 OKLCH 里固定 L 与 C（C 约 0.11–0.14），只改 H，并检查文字对比度；禁止用 HSL 或 Tailwind 原始色板取色。来源：`oklch-perceptual-uniformity`

**P-08 带色调的中性灰**　新增背景、边框、次要文字的中性色时，沿用 sage 色相（H≈140°），色度 C 在 0.004–0.025 之间，不用纯黑白灰。现有 token 已符合。来源：`tinted-neutrals`

**P-09 容器查询**　同一卡片会出现在主栏、侧栏、浮层里（人格卡、动态卡、单品卡）时，用 `@container` 按自身宽度切换排版，不用视口断点。来源：`container-queries-card`

**P-10 高度过渡**　折叠区、多步向导、动态高度浮层的高度变化用 `grid-template-rows: 0fr→1fr`（或 `interpolate-size: allow-keywords` 渐进增强），`--duration-slow` + `--ease-out`；新内容 6–8px 微位移入场；减弱动效时直接切换。来源：`continuity-accordion-steps`、`interpolate-size-auto`

**P-11 错峰入场封顶**　列表、卡片网格首次挂载做错峰时，步长 30–40ms，延迟 `min(var(--i), 6) * 40ms` 封顶；筛选微调时不重放。来源：`capped-stagger-sibling-index`

**P-12 可打断动效**　抽屉、浮层、折叠区的动画随时可打断：用 CSS transition 而不是两段 keyframes，动画期间不拦截点击。来源：`interruptible-motion`

**P-13 骨架统一扫光**　骨架屏所有块共享同一束扫光（`background-attachment: fixed`），减弱动效时只保留静态底色。来源：`unified-skeleton-shimmer`

**P-14 折叠低频选项**　设置和创建表单首屏只放大多数场景需要的字段，低频高级项收进折叠区（`aria-expanded`），收起时内容 `inert`；提交校验发现折叠区内有错时自动展开并聚焦。来源：`progressive-disclosure`

**P-15 滚动感知边缘渐隐**　横向滚动的 Tab、芯片行和纵向滚动区只在还有未显示内容的一侧显示渐隐，到端点取消；焦点环写在未加遮罩的外层。`ResponsiveTabsList` 已实现，其他滚动区沿用。来源：`edge-fade-scroll`

**P-16 悬停显现行内操作**　会话列表、记录列表每行重复的次级操作在桌面静止态隐藏、让位给时间，悬停或 `focus-within` 时显示，保持在 Tab 序列里；触屏下常驻精简入口或「…」菜单。来源：`hover-reveal`

**P-17 悬停延时分级**　按钮 Tooltip 冷启动 300–400ms，同组按钮间切换 0ms，移出缓冲 200–250ms；键盘聚焦 0ms 立即显示，Esc 收起。用 Radix `TooltipProvider` 的 `delayDuration` / `skipDelayDuration` 统一配置。来源：`hover-intent-delay`

**P-18 图片叠字遮罩**　图片上叠文字（动态配图标题、人格封面）时，底部 45–55% 用至少 4 个停靠点的非线性渐变遮罩，文字对比度 ≥ 4.5:1，遮罩 `pointer-events-none`。浮层阴影用 `--shadow-overlay` 的双层写法。来源：`layered-shadow-scrim`

**P-19 Intl.ListFormat**　展示人名、地点等动态名单时，用 `new Intl.ListFormat('zh-CN', { style: 'long', type: 'conjunction' })`（得到「A、B和C」），不手写 `join(', ')`；超出上限时末项写「另外 N 人」。来源：`intl-list-format`

**P-20 侧栏收起图标不动**　桌面侧栏收起成图标栏时，收起宽度 = 行高 + 两侧内边距，图标保持左对齐不切居中，文字先淡出再收窄；收起态保留 `aria-label` 和 Tooltip。来源：`collapsible-sidebar-geometry`

**P-21 图标光学居中**　圆形播放按钮（视频、语音）里的三角图标向右偏移约按钮尺寸的 3–4%（48px 按钮偏 1.5–2px）；暂停图标不偏移。来源：`optical-alignment`

**P-22 拖拽上传区**　有文件上传的位置（附件、导入配置包、参考图）用虚线圆角拖拽区，同时支持拖入和点击，前置写明格式和大小上限，拖入时高亮；保留隐藏的原生 `<input type="file">` 和键盘触发。来源：`file-upload-dropzone`

**P-23 文字首尾行盒裁切**　卡片、徽章、按钮四边等距却显得上下偏松时，对首行和末行文字用 `text-box: trim-both cap alphabetic` 渐进增强，不用负 margin。中文为主的段落复核底部留白。来源：`text-box-trim`

**P-24 标签折叠 +N**　单行标签组（人格标签、单品属性）按容器宽度测量可放下的数量，其余收成 `+N`，点击或聚焦展开；不按固定条数截断。来源：`tag-overflow`

### 7.2 不适用的规则（逐条说明原因）

| 案例 | 判定 | 原因 |
|---|---|---|
| `rubber-band-wheel-physics` | 不适用 | 没有自定义滚动或滚轮选择器 |
| `icon-morph-parking` | 不适用 | 没有图标形变动画需求 |
| `fixed-sidebar-canvas` | 不适用 | 侧栏用 shadcn `Sidebar`（收起为图标栏），按 P-20 处理 |
| `drag-lift` | 不适用 | 没有拖拽排序 |
| `number-ticker` | 不适用 | 没有需要翻牌的关键计数器 |
| `input-affix` | 不适用 | 目前没有固定前后缀的输入；出现时再评估 |
| `split-button` | 不适用 | 没有同一动作多个变体的工具栏 |
| `suggested-prompts` | 不适用 | 聊天对象是人格而不是助手，不放建议提示词 |
| `ghost-text` | 不适用 | 不做输入补全预测 |
| `proportional-bar-list` | 不适用 | 没有 Top N 分布排行 |
| `atomic-mention-tokens` | 不适用 | 输入框不支持结构化 @ 引用 |
| `list-reorder-match-element` | 不适用 | 没有可排序列表 |
| `composer-focus-expand` | 不适用 | 聊天输入栏需要常驻可见，不做闲时收成单行 |
| `inline-add-input` | 不适用 | 没有侧栏原地新建分组的需求 |
| `clamped-fill-slider` | 不适用 | 没有带标签的天数滑块 |
| `mpa-view-transition` | 不适用 | 单页应用，不是多文档站点 |
| `drag-ripple-reorder` | 不适用 | 没有拖拽排序 |
| `aspect-crop-morph` | 不适用 | 没有图片裁剪器 |
| `breadcrumbs-collapse` | 不适用 | 层级不超过 3 级，用返回按钮 |
| `context-menu-flip` | 不适用 | 没有右键菜单 |
| `floating-bar` | 不适用 | 没有多选批量操作 |
| `thumbhash-blur-up` | 不适用 | 后端不产出 ThumbHash；用 U-77 预留尺寸和占位底色 |
| `clip-path-tab-invert` | 不适用 | 装饰性强，与克制的视觉方向不符 |
| `group-aware-nav-pill` | 不适用 | 装饰性强，侧栏激活态用柔底即可 |
| `terminal-input-history` | 不适用 | 不是命令栏，不回溯历史消息 |
| `drag-edge-autoscroll` | 不适用 | 没有拖拽排序 |
| `tree-tri-state-check` | 不适用 | 没有树形多选 |
| `canvas-pan-zoom-viewport` | 不适用 | 没有画布或节点图 |
| `scroll-driven-view-reveal` | 不适用 | 工作台不做滚动入场动画 |
| `interestfor-popover-hint` | 不适用 | 只有 Chromium 支持；悬停预览按 P-17 和 U-48 实现 |
| `iframe-content-height-sizing` | 不适用 | 没有 iframe 嵌入 |
| `stretch-spring-switch` | 不适用 | 装饰性强，用 shadcn `Switch` 默认过渡 |
| `draw-checkmark-checkbox` | 不适用 | 装饰性强，用 shadcn `Checkbox` |
| `constant-speed-motion` | 不适用 | 没有跑马灯 |

---

## 8. 验收时怎么用

1. **建任务**：UI 任务的验收标准直接引用编号，例如「聊天输入栏符合 U-57、U-58、U-76」「诊断页时间符合 A-11、P-04」。
2. **开发自检**：提交前对新增行跑完本文所有 `[diff]` 命令（可以写成一个脚本，见下），全部无输出；`[人工]` 条目在 UI Lab 或 mock 场景里逐条核对，结果写进 PR 描述。
3. **门禁**：`pnpm --filter @fluctlight/web ui:gate` 只有 `pass` 或 `not-applicable` 算通过；`unverified`（缺浏览器覆盖或缺已审核基准）按未通过处理，补 UI Lab fixture 或 e2e。视觉基准只在设计变更审核后用 `ui:baselines approve --reason …` 更新。
4. **验收**：验收者按任务引用的编号逐条核对，打回时写明违反的编号。
5. **改规范**：发现规则不合理或缺条目时，通过 Cadora 提知识提案修改本文，不在代码里绕开。新增控件或交互前先在 §3 / §6 找到对应条目，找不到就先补本文再写代码。

**一次跑完 `[diff]` 检查的建议脚本**（第一批 UI 任务落地为 `apps/web/scripts/ui-spec-check.mjs`，并加入 `.cadora/recipes/verify.yaml`）：读取 `git diff --merge-base origin/master -U0` 的新增行，逐条执行本文的正则，输出「编号 · 文件:行 · 内容」，有输出即失败。

---

## 附：参考来源

参考库：https://ui.im0o.top 。按 `/llms.txt` 的阅读说明，只拉了相关的 4 条轨道，没有拉全量 `/llms-full.txt` 和灵感集：

- `/tracks/foundation.md`（基础规范 85 条）→ §4 U-01 ~ U-85（含暂缓和条件适用条目）
- `/tracks/anti-slop.md`（去 AI 味 3 条）→ §5 A-01 ~ A-10（「编写 UI 文案」按原文 8 个要点拆开），A-11 为本项目追加
- `/tracks/usage.md`（组件用法 17 条）→ §6 C-01 ~ C-17
- `/tracks/craft.md`（细节打磨 60 条）→ §7：适用的 24 条（P-01 ~ P-24，部分条目合并了两个案例），其余逐条写明不适用原因

项目内依据：原 `.impeccable.md`（已并入本文后删除）、`apps/web/src/styles/{react,overlay,patterns}.css`、`apps/web/src/components/patterns/`、`apps/web/e2e/playwright.config.ts`、`AGENTS.md`「前端 UI 验收」。
