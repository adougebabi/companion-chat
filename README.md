# Fluctlight 系统

Fluctlight 是一个面向“持续存在的 AI 人格实例”的运行平台。每个
Fluctlight 实例都有自己的名称、身份、人格、情绪与内部状态，并能够在持续
对话、记忆、关系、生活上下文和受约束的自主行动中保持连续性。

它的目标不是提供一个泛用聊天窗口，而是让一个 AI 人格能够被创建、使用、
观察、治理和逐步演进。系统强调事实可追溯、状态可恢复、能力可替换，以及
所有者对身份、记忆、自治和敏感配置的明确控制。

> 当前仓库采用 clean-start 运行主线，仍在持续演进中。本文档描述当前实际
> 代码和 Compose 拓扑；未在 Web 页面接入的底层接口不会被表述为已完成的
> 用户功能。

## 一眼看懂

```text
浏览器
  │
  ▼
Vue Web（Vite + Pinia，生产环境由 Nginx 提供静态文件并反向代理公共 API）
  │  浏览器会话、CSRF、camelCase DTO、NDJSON 流
  ▼
Go Core API（唯一公共接入边界与领域写入者）
  ├── PostgreSQL + pgvector   领域事实、修订、审计、outbox
  ├── Redis Streams           事件投递与 durable consumer groups
  ├── Temporal                可恢复的生命周期、交互、媒体工作流
  ├── MinIO / S3              私有媒体对象与版本化存储
  └── 外部 Provider/服务       OpenAI-compatible 模型、Embedding、ComfyUI
          ▲
          │
Go Worker（Temporal poller、intent dispatcher、outbox publisher）
```

核心边界只有一个原则：浏览器只通过 Go API 的公共传输边界访问业务，不直接访问
数据库、Redis、Temporal 或对象存储；传输层不承载领域规则；所有领域事实和写入
都由 Go Core 统一完成。Nginx 只提供静态资源和公共路径的基础反向代理。

一次交互大致经过以下路径：
- 用户消息、已 claim 的 cognition fact、workflow intent 与 outbox 在一个短 PostgreSQL 事务内持久化。
- Core 通过统一 Prompt Composer 生成受预算约束的 Prompt Layout，并将 Capability Registry 适配为原生工具集合。
- 对话核心的 Agent Loop 由官方 Eino 组件库与 ADK Runtime（`adk.NewChatModelAgent` + `adk.NewRunner`）推进，迭代轮次上限设为 2。
- 纯查询能力（Query Tools）在 ADK 工具回合直接执行，并将规范化的执行结果回填给下一次模型输入。
- 变更与外部能力（Action Tools）返回明确的 `deferred` result，由 Core 统一进行 `PreparedPayload` 冻结与数据库事务结算，模型不会直接修改领域状态。
- 长周期、定时调度或需要重试恢复的工作（如主动唤醒 `WakeUp`、作息调度 `Schedule`、意图触发 `Intention`、ComfyUI 生图 `Media`、记忆提炼与切片 `ConversationSummary/Segment`），先记录为 durable intent，再由 Worker 投递到 **Temporal** 分布式工作流引擎执行。

## 当前能力

### Web 已提供的用户能力

- **Owner 认证与会话**：一次性 setup token、密码登录、退出、修改密码、撤销
  全部会话，以及 HttpOnly 会话 Cookie 和 CSRF 保护。
- **Fluctlight 实例目录**：查看实例状态、未读数和最近对话；按自定义分组筛选；
  创建分组并管理成员。
- **实例创建**：支持“白纸创建”，也支持提交自然语言描述，由初始化模型生成
  Foundation 预览；确认后才会激活实例，并保留 provenance、初始目标和意图。
- **直接对话**：加载实例的直接会话，接收 NDJSON 流式 token、消息、媒体、完成
  和错误事件；支持取消、失败重试、历史分页、发送顺序保护和已读位置上报。
- **动态（Moments）**：浏览全部或单个实例的动态，查看图片、视频和音频；可
  发表评论、回应、隐藏或恢复动态。
- **实例治理**：查看身份、人格、表达策略、内部状态、目标、意图、生活上下文、
  关系和记忆；暂停或恢复自治；维护 Presence、生活事件和日程；修正、接受、
  拒绝或回滚 Foundation 与演进修订；归档或删除实例。
- **模型与运行设置**：配置初始化、认知判断、回复生成、反思、Embedding 和
  媒体提示词等 Provider 角色；管理 Endpoint、模型列表、ComfyUI 图片生成服务、
  自治开关、定期唤醒周期和诊断保留策略。
- **诊断与工作流控制**：查看脱敏系统事件和模型运行记录，按 correlation ID
  追踪一次操作；查询工作流状态与历史，并执行暂停、恢复、取消、重启和 Reset。

### Core 已具备的运行能力

以下是 Core/Worker 当前已有的底层运行能力，其中部分能力尚未在 Web 中提供
独立的操作入口。

- **持续人格模型**：身份、人格、行为策略、生活档案、内部状态、目标、意图、
  关系、记忆、任意 Drive/Preference typed slots 和 Foundation revision 都由
  PostgreSQL 持久化，并支持版本、证据和审计追踪。
- **认知运行时**：将感知、评估、状态更新、决策、能力执行、可见交付和反思拆成
  明确阶段；模型负责语义判断，服务器负责权限、数值边界、幂等和最终提交。Affect
  使用`affect.reducer.v2`按真实elapsed time衰减；Drive由模型提交带opaque ref的语义方向/
  强度/置信度，Core计算pressure与conflict。tool-only结果不会合成默认appraisal。
- **记忆与检索**：Raw History 是对 Conversation message、Cognition fact 和
  Capability outcome 的只读逻辑视图，不复制成第二张事件表。Active Memory 用独立
  authority 表达仍然有近期行为意义的 future event、commitment 和 temporary context，
  读时立即排除已过期项；Conversation Summary 只是直接绑定 Raw message 区间与
  digest 的可重建 projection。长期 Memory 仍只有 episodic、semantic、relationship 和
  autobiographical；`memory_event`、Reflection 与 Owner 治理共用
  `memory.lifecycle.v2` 唯一写入 authority。Automatic Retrieval 先做授权与 bounded 排名；
  `memory.recall` 是 conversation-only、intent-only 的 pure QUERY，最多返回 12 项/
  约 3072 estimated tokens。Provider 只看到 opaque ref 与裁剪后的语义，assistant
  可见文案不会作为 Reflection Memory 事实回灌。
- **Prompt Context 与固定预算**：System 只包含稳定运行规则和过滤后的 Core
  Persona；独立 `[RUNTIME CONTEXT]` user message 承载动态事实，之后是保留
  transport role 的近期 user/assistant 消息，最后是恰好一次 current input。
  当前默认为 65,536 context window、49,152 max input、4,096 output reserve 和
  4,096 safety margin；剩余 8,192 不分配 headroom。所有 optional context 都按完整
  fragment/turn 选择，required 部分超限时在 Provider 调用前返回
  `prompt_required_budget_exceeded`。
- **自治与生活世界**：围绕 Goal、Intention、Schedule、Event、Presence 和每日
  Review 组织自主行为；qualified Intention 由稳定 `intention.trigger` Temporal
  workflow 处理 typed time/event/semantic trigger，到期只产生
  `agency.intention_due` cognition fact，真实 Outcome 再机械结算 attempt。自治动作
  可暂停、取消、重试，并受预算和治理策略约束。
- **能力注册与安全执行**：能力通过 `CapabilityDefinition` 声明薄输入、side effect、
  并发、取消、重试、preflight、surface 和 RequiredContext；Provider 只能看到统一
  渲染后的工具契约，不能直接访问领域表或伪造 Runtime-owned `PreparedPayload`。
  Capability 只注入窄领域依赖；所有调用先冻结Runtime provenance/PreparedPayload，事务型
  Memory/Affect/Scene/Schedule/自治变更与可见目标、result和ActionOutcome共享调用方提交边界。
  若模型发现缺少能力，可以调用
  `capability.request` 写入 Owner 可审核的全局需求池；新增能力实现 `Capability` 后
  在 composition root 注册即可。
- **媒体流水线**：通过 ComfyUI 生成媒体，轮询外部任务并把图片、视频或音频写入
  私有 MinIO/S3；媒体带有校验信息、版本和引用关系，浏览器只能通过 API 的授权媒体代理读取。
- **可靠异步执行**：PostgreSQL outbox 负责事务内记录事件，Worker 发布到 Redis
  Streams；Temporal 负责生命周期、交互和媒体工作流的重试、暂停、恢复、取消和
  版本化执行。
- **可观测与可恢复**：模型调用、Provider provenance、工作流管理和关键领域变更
  都可以关联到 correlation ID；失败不会替代或删除已落库的领域事实。
- **常规读取与完整审计**：实例详情中的唤醒历史保留结果与单条诊断引用，不批量加载
  执行上下文快照；基础修订保留提案与变更，完整人格从修订单条接口读取。聊天侧栏、
  消息重试状态、任务状态和模型阶段装饰只查询各自需要的字段。完整 Owner 诊断仍按
  既有权限与 debug-read 开关读取，原始数据库审计不因此删除或裁剪。

### 自我意识的双循环

当前 Core 将摇光的主动性拆成两个相互衔接的循环：

1. **外部/内部唤醒循环**：`Event / Internal State → Trigger → Wake-up → Attention → Thought → Desire → Agency → Action → Experience`。每个周期由稳定 `wake_up.current` durable intent 启动一次 Temporal workflow；周期完成后 Redis quiet-period hint 仅负责低延迟唤醒，PostgreSQL/Temporal 仍是 authority。模型读取人格、内部状态、日程、关系、记忆和最近结果，动作经过 Capability Definition、硬安全和冻结边界。
2. **演化循环**：`Experience / ActionOutcome → Reflection V2 → governed domain revisions → 下一次 ContextProjection`。`reflection.run` 消费严格裁剪的 evidence window；模型只提出 opaque-ref 语义候选，Core 在一个事务内应用 Memory、Relationship、Goal/Intention、Affect profile、Drive/Preference/Trigger、Developing Self 与 profile-scoped Personality/Behavior overlays，同时提交 disposition、revision 和 watermark。Identity/Core Persona、Owner、安全、Provider 与基础设施不允许自动演化。

唤醒周期可在 Web「运行策略」中通过 `product.wakeup` 调整：

```json
{ "enabled": true, "interval_seconds": 1800 }
```

唤醒记录保存在 `cognition_wakeups`，可随 Core 实例详情读取，并在 Web 治理页查看
近期摘要；它们是私有认知事实，不会自动变成可见消息。外显联系、动态
  或媒体仍必须经过自治模式、允许动作和已有冻结/治理边界；暂停自治只阻止新的外显
动作，不会让内部唤醒和反思停止。

当摇光判断当前能力不足时，会调用 `capability.request`，将需求及其经历证据写入
全局需求池。Owner 可以在治理页审核、拒绝或接受需求；真正的能力接入由实现 direct
`Capability`、声明 `CapabilityDefinition`/`RequiredContext` 并在 composition root 注册后
再标记对应需求为 `fulfilled`。

## 架构分层

### 1. 产品层：Web

`apps/web` 是 Vue 3 + Vite + Pinia 的静态浏览器应用。它负责页面、交互、响应式
布局、流式消息展示和 Control Center，不直接连接任何基础设施。生产镜像使用
Nginx 提供静态资源，并把 `/api`、`/auth`、`/health` 反向代理到同一 Compose
网络中的 Go API。

### 2. 公共接入层：Go API browser boundary

`apps/core-go/internal/httpapi/browser` 是 Go API 进程内唯一的浏览器公共边界，负责：

- Owner session Cookie、Origin 和 CSRF 校验；
- 将浏览器 camelCase DTO 转换为 Core 的 snake_case 请求；
- 收敛 Core 错误，避免把数据库、Provider 或内部堆栈泄露给浏览器；
- 转译对话的 `application/x-ndjson` 流；
- 代理受授权的私有媒体和 HTTP Range 响应。

该层不访问数据库或工作流；它通过明确的 in-process backend 直接调用既有
Core App/Repository 服务，不构造 localhost HTTP 请求，不复制领域规则，也不公开
`/internal/*`。

### 3. 领域层：Go Core API

`apps/core-go` 是当前唯一的 Core/Worker 运行时。`internal/core` 组合领域模型、
Repository、Provider、Capability Registry、媒体服务、诊断和工作流意图；
`internal/httpapi` 同时承载受保护的 `/internal/*` 机器接口和 browser 公共传输边界。

Core 以 PostgreSQL 中的领域事实为权威来源。Temporal 是 intent 的执行器而不是
事实来源；Redis 是事件投递通道而不是领域状态库；MinIO/S3 只保存媒体对象。
这种分离使同步请求、异步工作流、重试和故障恢复可以共享同一套事实与审计语义。

### 4. 认知与模型交互层：Eino + ADK Runner

Core 采用官方 CloudWeGo Eino 生态统一模型契约：
- **微观 Agent Loop**：采用 Eino `adk.NewChatModelAgent` + `adk.NewRunner` 推进单次会话回合内的 Model ↔ Tool 交互循环，单次交互最多 2 轮迭代；
- **能力适配**：`CapabilityDefinition` 通过 `ADKCapabilityInvoker` 统一适配为 Eino `BaseTool`，纯查询立即回填模型上下文，动作变更返回 `deferred` 由 Core 冻结与事务结算；
- **协议收敛**：OpenAI-compatible 模型的 ChatModel、Stream、Embedder 均通过 Eino 官方扩展组件发起，严格遵循原生 Message 和 ToolCall 规范。

### 5. 异步生命周期层：Worker、Temporal 与 Redis

系统级长任务与后台编排由 Go Worker 与 Temporal 协作完成：
- **宏观持久化工作流**：Temporal 负责主动唤醒循环（`WakeUpWorkflow`）、跨天日程刷新（`CurrentDayScheduleWorkflow`）、定时意图触发（`IntentionTriggerWorkflow`）、ComfyUI 媒体生成（`MediaWorkflow`，支持长超时与心跳容灾）、记忆提炼与切片（`ConversationSummaryWorkflow`、`ConversationSegmentWorkflow`）等。
- **调度与容灾**：Go Worker 注册 `lifecycle`、`interaction`、`media` 等任务队列；负责轮询待处理 intent、分发至 Temporal、发布 PostgreSQL Outbox 事件并驱动 Redis Streams consumer groups。
- **平滑升级与隔离**：Temporal Worker 声明 `TEMPORAL_WORKER_BUILD_ID` 和 Worker Deployment 版本，配合 Compose `cutover` 实现无缝切换与执行隔离。

### 6. 契约层：OpenAPI 与生成客户端

`packages/browser-client` 保存浏览器契约与生成的 TypeScript 客户端，
`packages/core-client` 保存 Core 内部契约与参考客户端。Core 使用 snake_case，
浏览器使用 camelCase；两者不能混用。修改接口时需要同步 OpenAPI artifact、生成
客户端、API route inventory、契约/Parity 测试和 Web store，否则 CI 或运行时检查会
拒绝不一致的边界。

## 文档与技术报告索引

系统各阶段架构设计、迁移规范与质量审计报告均归档于 [`docs/`](docs/) 及根目录：

- **领域模型与核心概念**：
  - [`CONTEXT.md`](CONTEXT.md)：Fluctlight 领域规范与核心名词定义（人格、自知力契约、心智状态、记忆与生活世界）。
- **LLM 与 Agent 架构**：
  - [`docs/yaoguang-eino-adk-migration.md`](docs/yaoguang-eino-adk-migration.md)：Eino 基础层与 ADK 对话接入交付边界说明。
  - [`docs/llm-subsystem-architecture-inventory.md`](docs/llm-subsystem-architecture-inventory.md)：LLM 子系统全量架构清单。
  - [`docs/phase8-eino-native-report.md`](docs/phase8-eino-native-report.md)：第八阶段 Eino Native 收敛交付报告。
  - [`docs/phase8-eino-audit.md`](docs/phase8-eino-audit.md)：第八阶段 Eino 迁移前定向取证报告。
- **能力体系与工具契约**：
  - [`docs/capability-architecture.md`](docs/capability-architecture.md)：Capability 能力运行时与安全冻结架构。
  - [`docs/capability-schema-report.md`](docs/capability-schema-report.md)：能力契约与 Schema 治理报告。
- **人格演进与接管治理**：
  - [`docs/persona-takeover-architecture.md`](docs/persona-takeover-architecture.md)：Persona 接管架构设计。
  - [`docs/persona-takeover-delivery-report.md`](docs/persona-takeover-delivery-report.md)：Persona 接管落地交付报告。
- **Web 技术详情与诊断入口**：
  - [`docs/technical-entry-cleanup.md`](docs/technical-entry-cleanup.md)：UI18/UI19 的删除范围、三个必要条件入口、集中诊断与独立验收边界。
- **架构治理与阶段审计**：
  - [`docs/architecture-responsibility-audit.md`](docs/architecture-responsibility-audit.md)：第七阶段模块职责、依赖方向与架构治理审计报告。
  - [`docs/verification/`](docs/verification/)：各阶段端到端测试与质量验证证据归档。

## 目录结构

| 目录 | 职责 |
| --- | --- |
| `apps/core-go/` | Go Core API、领域应用层、PostgreSQL Repository、Provider、媒体与诊断；同时包含 Temporal Worker、迁移、初始化 token 和 cutover 入口。 |
| `apps/core-go/internal/httpapi/browser/` | API 进程内的浏览器认证、路由、DTO/错误转换、NDJSON 和媒体边界。 |
| `apps/web/` | Vue 3/Vite/Pinia 产品 UI 与 Control Center；构建产物由 Nginx 提供。 |
| `packages/browser-client/` | 浏览器 OpenAPI artifact、生成脚本、TypeScript 客户端及客户端测试。 |
| `packages/core-client/` | Core 内部 OpenAPI artifact、生成脚本和参考 TypeScript 客户端。 |
| `docs/` | 领域架构设计、技术演进规范、各阶段审计与验收交付报告。 |
| `infra/compose/` | 完整平台的 Docker Compose 拓扑、环境变量示例和整栈 smoke 入口。 |
| `infra/acceptance/` | Compose bind mount、OpenAPI、路由边界、迁移和平台验收脚本。 |
| `infra/backup/` | PostgreSQL、Temporal、MinIO/S3 和部署环境的备份清单、校验与恢复演练。 |
| `infra/minio/`、`infra/postgres/`、`infra/redis/` | MinIO bucket、Temporal 数据库初始化 SQL 和 Redis 配置等部署默认值。 |
| `.ael/` | AEL工程入口、按需规范、任务定义与迁移摘要；运行库和完整旧资料归档在仓库外。 |
| `CONTEXT.md` | 项目全局领域事实与实体名词标准规范。 |

## 本地开发与检查

### 依赖与 workspace 检查

项目使用 Node `>=24.12.0`、pnpm `11.0.7` 和 Go 模块。常用检查如下：

```bash
pnpm install --frozen-lockfile
pnpm generate
pnpm typecheck
pnpm test
pnpm build

GOMODCACHE="$PWD/.gomodcache" GOCACHE="$PWD/.gocache" \
  go -C apps/core-go test -race ./...
GOMODCACHE="$PWD/.gomodcache" GOCACHE="$PWD/.gocache" \
  go -C apps/core-go vet ./...
GOMODCACHE="$PWD/.gomodcache" GOCACHE="$PWD/.gocache" \
  go -C apps/core-go build ./...
```

其中 `pnpm generate` 会依次更新 Core Client、Browser OpenAPI 和 Browser Client。
生成文件头部标记为不可手工修改；接口变更应修改生成源和脚本，再运行生成命令。

### 真实 LLM Provider smoke

默认 Go 测试使用确定性的 Fake Provider，适合验证 Core 的冻结、权限、事务和恢复
边界，但不能证明模型会产出可解析的结构化结果。需要验证真实模型时，显式提供一个
OpenAI-compatible `/v1` Endpoint 和模型，并运行：

```bash
FLUCTLIGHT_LIVE_PROVIDER_URL=http://127.0.0.1:11234/v1 \
FLUCTLIGHT_LIVE_PROVIDER_MODEL=<model-id> \
FLUCTLIGHT_LIVE_PROVIDER_API_KEY=<optional> \
  ./infra/acceptance/run-go-live-provider-smoke.sh
```

脚本默认给每个真实请求十分钟；单独运行 Go live 测试时也可用
`FLUCTLIGHT_LIVE_PROVIDER_REQUEST_TIMEOUT_SECONDS` 调整请求上限。

该脚本会先探测 `/models`，然后调用真实模型验证多人格初始化、人格切换决定、工具
选择和事实边界。它不会把缺少 Provider 配置静默当成通过；缺少环境变量时脚本直接
失败。需要运行较慢的 Active Memory 与查询续接场景时，可显式覆盖测试选择：

```bash
FLUCTLIGHT_LIVE_PROVIDER_TEST_REGEX='TestLiveProvider(DenseSingleInitialization|DenseMultiInitialization|ActiveMemory|RecallContinuation)$' \
  ./infra/acceptance/run-go-live-provider-smoke.sh
```

这个 smoke 仍是 Provider 层验收，不替代带 disposable PostgreSQL 的 `HandleTurn`、
冻结/结算、Worker、媒体和消息投递端到端验收。

带 disposable PostgreSQL 的真实 `HandleTurn` 链路另行运行：

```bash
GO_CORE_TEST_DATABASE_URL='postgres://fluctlight:fluctlight@127.0.0.1:55432/postgres?sslmode=disable' \
FLUCTLIGHT_LIVE_PROVIDER_TEST_REGEX='TestLiveHandleTurnUsesRealProviderForPostCognitionPersonalityAssessment$' \
  ./infra/acceptance/run-go-live-provider-smoke.sh
```

这条链路会真实执行“Main 回复 → 回复后的持久人格判断 → 冻结/结算”，并检查数据库
中的 `active_profile_id` 和 assistant 消息。没有 `GO_CORE_TEST_DATABASE_URL` 时不会把
它标成通过。

### Compose 整栈运行

1. 复制环境示例到未跟踪的私有文件，并填写所有 `REQUIRED` 项：

   ```bash
   cp infra/compose/fluctlight.env.example infra/compose/fluctlight.env
   ```

2. 使用私有环境文件启动完整平台：

   ```bash
   docker compose \
     --env-file infra/compose/fluctlight.env \
     -f infra/compose/fluctlight.compose.yml \
     up --build --detach --wait
   ```

   默认浏览器地址为 `http://localhost:13001`。浏览器公共 API 通过 Web Nginx
   同源代理到 Core；启动顺序由健康检查和依赖关系保护：PostgreSQL、Redis、MinIO、
   Temporal 就绪后，先执行 `migrate`，再执行 `minio-init` 和 `cutover`，随后
   Worker、Core 和 Web 才会进入可用状态。

3. 首次安装完成后生成 Owner setup token，并在 Web 的 `/auth/setup` 页面使用：

   ```bash
   docker compose \
     --env-file infra/compose/fluctlight.env \
     -f infra/compose/fluctlight.compose.yml \
     run --rm --no-deps migrate \
     /usr/local/bin/fluctlight-setup-token-go --expires-minutes 30
   ```

   从旧库升级后，如果启动日志提示 `working_persona_not_ready`，请先按
   [人格画像升级说明](docs/operations/persona-upgrade.md)预览并完成整理，再启动服务。

4. 运行可丢弃的整栈验收。脚本会自动创建独立 Compose project，检查所有服务和
   one-shot 任务，结束后清理容器、网络和 volume：

   ```bash
   FLUCTLIGHT_ENV_FILE=infra/compose/fluctlight.env \
     ./infra/compose/run-platform-smoke.sh
   ```

### 部署配置要点

- `FLUCTLIGHT_TRUSTED_ORIGIN` 是用户实际打开的 Web URL，必须与浏览器地址完全
  一致。API 通过 Web Nginx 同源代理提供，浏览器不需要 Core 容器 hostname。
- `FLUCTLIGHT_CORE_SERVICE_KEY` 和 `FLUCTLIGHT_SETTINGS_KEY` 必须使用私有随机值。
- `POSTGRES_PASSWORD`、`S3_SECRET_KEY` 会被插入连接 URL，建议使用 URL-safe 的
  随机值（推荐 hex）；避免 `@`、`:`、`/`、`?`、`#`、`%` 等字符造成解析错误。
- PostgreSQL 和 Redis 使用严格 bind mount。启动前可运行：

  ```bash
  ./infra/acceptance/check-compose-bind-sources.sh
  ```

- NAS 或其他机器部署时，Trusted Origin 应填写浏览器所在网络真正能访问的 Web
  地址，不要使用另一台机器上的 `127.0.0.1`。

## 备份与恢复

当前业务备份使用 `infra/backup/maintenance.py` 和 Core 镜像内的
`fluctlight-backupctl-go`。在 v3 `#/data` 创建持久维护任务，再由有部署权限的
本地工具执行实际校验、停写与全卷归档；排队回执不表示已经生成备份。

备份覆盖应用/Temporal/visibility PostgreSQL、原始 MinIO 对象版本、Redis、SYSTEM_ONE
卷、确切镜像与私有部署配置。manifest 只保留字段名、摘要和核验结果，不携带
凭据值；私有 `.env` 和数据归档仍需按私有文件保管。

恢复只创建新的隔离卷和 internal 网络，不覆盖源库。工具先比较真实表数量和
媒体版本/字节摘要，再执行指定 Core 发行镜像的迁移，并停止核验容器。
恢复流程不自动启动 Temporal、API、Worker 或模型任务。需要模型的原工作流
恢复另行验收，不能用数据库数量一致替代其执行结果。

完整命令、维护条件、中断恢复、无源部署的灾难恢复与证据边界见
[备份与隔离恢复操作说明](infra/backup/README.md)。正式任务目前的源码和开发检查
不能当作已完成演练；实际运行记录统一见当前功能台账及状态文档。

## CI 与镜像发布

每个 Pull Request 和受支持分支的 push 都会执行 Go 测试、vet、构建、生成客户端
一致性、路由/OpenAPI 检查、浏览器检查和 Docker 镜像构建。`codex/go-*` 用于 Go
迁移阶段，完成的阶段合并到 `codex/go-build` 后会运行可丢弃的 Compose smoke，并
发布带 `go-build` 与不可变提交 SHA 的验证镜像。只有 `main` 或 `master` push 会
发布生产 `latest` 镜像。

## 演进方向

以下方向都建立在当前已经存在的接口或运行扩展点上，不代表功能已经全部完成：

1. **更强的记忆检索**：在授权优先的前提下，把当前全文/词法检索与 pgvector、
   异步 Embedding、混合排序和 prompt budget 结合，提升长期记忆的召回质量与可解释性。
2. **可插拔能力生态**：沿用 Capability Definition、RequiredContext、preflight、取消、重试和审计契约，
   逐步接入更多真实可执行的外部能力。视频、音频、搜索等能力只有在适配器真正
   可执行后才会对模型公开，避免工具契约与实际运行能力不一致。
3. **媒体能力扩展**：复用现有 ComfyUI、MinIO/S3、校验和恢复链路，完善视频、音频
   等媒体类型的任务状态、预览、引用、清理和备份恢复。
4. **认知与生活世界深化**：继续完善日程、事件、关系、反思和自治预算，让短期
   交互与长期身份演进之间保持清晰的证据链和治理边界。
5. **工作流与版本演进**：继续使用 durable intent、Temporal Worker Deployment、
   immutable build ID 和 reconciliation，降低升级、重试、长任务恢复及旧执行切换
   的运维风险。
6. **跨端与契约稳定性**：保持 Web、API browser boundary、Core 之间的 OpenAPI 生成和路由一致性，
   让未来的移动端或其他客户端复用同一浏览器边界，而无需直接接触领域存储。
7. **运维可视化**：补齐诊断导出、清理和工作流观测等已有 API 能力的 UI 入口，
   让问题定位、恢复操作和备份/恢复演练更容易被 Owner 安全地执行。

## 历史接入阶段核查记录

此节保留早期“仅接已有 API”阶段的定位记录；其中“未实现/只记录”等标签已经被本轮完整交付覆盖，不能据此延期已确认功能。请按下列当前台账核验实际实现和未验证范围。

以下条目保留早期接入阶段的历史核查背景，不是当前全栈交付状态。当前实现、未验证边界和剩余项以 `docs/v3-functional-ledger.json`、`docs/access-status.md` 为准；旧的“未接入/只记录”描述须按实际代码重新核验。

- 此刻场景图：没有地点关联媒体时 `scene_image` 为 null；查询失败则缺这个键。
- 心情和精力只投影已保存的 label / value。没有 evidence 时不补空数组。
- 衣橱不返回 `inbound_status`。入库中状态尚未接入。
- 物品拍照不调用生图，也不分配 `asset_id`。响应带 `factual: false` 和「生成图·非事实」。
- 附件上传不落对象存储，不产生消息，也不分配 `asset_id`。
- 永久伤害拦截没有计数接口。未接入时不返回 `count: 0`。
- 诊断任务只回显 `task_id`，没有步骤或运行记录。
- 通知列表为 `not_implemented`。未读计数和标已读返回 404 `not_provided`。
- 此地附近、世界地点、场景、地图和 NPC 都未接入。读地点不会移动角色，也不提供“前往场景”的写接口。
- 反思正文未接入。反思回应只生成候选，不改人格或 Reflection 规则。
- 独立 Desire 未接入。
- Agent / Tool 目录未接入。
- 业务备份现由 `business_backup_jobs` 及本地维护工具执行；返回真实 `id` 和阶段，实际完成依据核验回执，见 `infra/backup/README.md`。
- 时间线回档没有接口。`/api/ops/timeline-checkpoints` 保持 404，和对象修订、配置包、业务备份分开。
- 事件影响链、消息身份分类、卡片此刻一句话和 `status_note` 都没有生产者，响应里缺这些键。
- 创作「应用」已记录选择，尚未写入实例。响应是 `status: "recorded_not_applied"`，实例版本保持记录当时的 revision，冲突字段保持未解决。以后写入需要按记录的选择执行，并重新校验冲突。
- 管理视图的换装和使用写入真实衣橱状态，用衣橱 `revision` 做冲突校验，成功后加 1。`owner_revision` 只计所有者修改次数，不代替 `revision` 做校验。这类修改不调用 `wardrobe.wear`，不发出角色穿着或使用事件，审计记为所有者修改。逐条日程仍是所有者修订，不写入角色日程规划。
- 配置包导入只生成创作草稿，不能写入记忆、日记、日程或其他运行时事实。
- 世界模板目录的 `catalog_status` 为 `not_implemented`。模板开关和自治策略只保存偏好，`runtime_effect` 为 `preference_only`。
- 分组没有自己的修订列，删除时的修订基线从 0 开始。
- 没有单独的人格目标列表接口。

## 贡献与变更原则

- 先确认变更属于 Web、API、Core、Worker、契约或基础设施中的哪一层，不跨层复制
  领域规则。
- 任何 API 变更都要同时更新 OpenAPI artifact、生成客户端、路由清单和对应测试，
  并检查 snake_case / camelCase 边界。
- 新的外部调用必须通过 Core 已有的 Provider、Capability、媒体或工作流边界，
  不能让浏览器直接获得凭据、数据库行、原始 Provider payload 或未限制的错误详情。
- 领域事实、修订、证据、审计和媒体引用应保持可追溯；清理诊断数据不能删除这些
  事实，也不能绕过媒体引用失效和校验流程。

更多细节请查看各目录 README、`.ael/knowledge/spec/project-entry.md` 中索引的契约文档，以及
`infra/compose/fluctlight.env.example` 的配置注释。
