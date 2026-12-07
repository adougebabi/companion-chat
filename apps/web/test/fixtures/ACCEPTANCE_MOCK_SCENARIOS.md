# 验收 Mock 场景总览（UI Quality Fixture Server）

`apps/web/test/fixtures/ui-quality-server.mjs` 支持在不连接真实后端、数据库或大模型的情况下，通过环境变量切换全量验收数据、局部异常路径和写入拦截模式。

## 1. 一键全量验收包（推荐默认）

```bash
FLUCTLIGHT_UI_FIXTURE_ACCEPT_PACK=1
```

开启后自动启用所有域的富样本数据（等价于同时激活 `JOURNEYS=1`、`WARDROBE_WORLD=1` 及以下各域默认场景，且仍可被单个 `FLUCTLIGHT_UI_FIXTURE_*` 环境变量覆盖）：

| 环境变量 | 默认值 (`ACCEPT_PACK=1`) | 覆盖的页面与验收点 |
|---|---|---|
| `FLUCTLIGHT_UI_FIXTURE_DIAGNOSTICS` | `accept` | 模型调用链（主模型失败 + 备用模型成功 + 多行消息 + `tool_calls`）、Turn 追踪 (`/api/diagnostics/turns/:turnId`)、生图 Prompt 快照、Agent 运行（`persona.schedule_switch` / `context.select` / `conversation_reply`）、人格编译失败任务、T-194 样本（`t194-zero-runs-task`：`runs=0` 但 `lifecycle` 含 3 次开始执行） |
| `FLUCTLIGHT_UI_FIXTURE_CHAT` | `accept` | 32 条消息历史（支持上滑查看历史与「回到最新消息」）、包含短回复+长规范心声（`（心声：…）`）、历史对话检索与「继续这段对话」 |
| `FLUCTLIGHT_UI_FIXTURE_PROMISES` | `accept` | 6 条承诺/约定（含 `accepted` + 目标/执行阶段/历史记录、`pending`、`rejected`、`fulfilled`），支持多页分页与重排 |
| `FLUCTLIGHT_UI_FIXTURE_WORLD` | `accept` | 世界目录、地点、实际世界事件列表（`world/events`）、事件模板及已完成/已失败模板运行记录 |
| `FLUCTLIGHT_UI_FIXTURE_MEDIA` | `accept` | 规范参考图、三视图候选（`awaiting_review`）、头像审查、已生成/失败/运行中生图任务列表 |
| `FLUCTLIGHT_UI_FIXTURE_PROFILE` | `accept` | 多人格配置（`mode: "multiple"`，`sunny` + `focused`）与持久化切换规则 |
| `FLUCTLIGHT_UI_FIXTURE_MANAGEMENT` | `normal` | 完整配置目录（`quiet_hours`、`conversation.reply.failure_policy`、`system_one` 等）与保存/恢复回执 |
| `FLUCTLIGHT_UI_FIXTURE_CREATION` | `normal` | 创建角色向导、自由/结构化初始化样本分析（含 `family_ties`、未知键与兜底编号）与确认创建 |
| `FLUCTLIGHT_UI_FIXTURE_DIARY` | `normal` | 日记列表、详情与编辑保存 |
| `FLUCTLIGHT_UI_FIXTURE_GROWTH` | `normal` | 成长与自我声明、记忆与关系时间线 |
| `FLUCTLIGHT_UI_FIXTURE_SCHEDULE` | `normal` | 日程与作息时间表 |
| `FLUCTLIGHT_UI_FIXTURE_FEED` | `normal` | 动态信息流、评论与点赞交互 |
| `FLUCTLIGHT_UI_FIXTURE_PEOPLE` | `normal` | 人物关系与背景资料 |
| `FLUCTLIGHT_UI_FIXTURE_STUDIO` | `normal` | 创意工坊资源、发布与创作任务 |

## 2. 全局写入拦截模式 (`FLUCTLIGHT_UI_FIXTURE_WRITE_MODE`)

可与 `FLUCTLIGHT_UI_FIXTURE_ACCEPT_PACK=1` 或任意单域场景叠加，对所有非只读请求（`/auth/login` 与 `/api/telemetry` 除外）统一注入写入异常：

| 值 | HTTP 状态 | 错误码 | 适用验收点 |
|---|---|---|---|
| `conflict` | `409` | `revision_conflict` | 并发编辑冲突提示、刷新恢复流程 |
| `save-failure` | `500` | `fixture_write_failed` | 保存失败提示与重试按钮状态 |
| `unknown` | `503` | `upstream_timeout` | 写入结果未确认（unknown disposition）与状态回读 |
| `hang` | `504` (6s 后) | `gateway_timeout` | 请求中禁用状态、防重复提交与超时反馈 |

## 3. T-393 专项边界场景开关

通过 `UX_FIXTURE_ENV="..."` 按需叠加单个域的异常或边界状态：

1. **模型诊断 Debug 禁用 (403)**
   - `FLUCTLIGHT_UI_FIXTURE_DIAGNOSTICS=debug-disabled`
   - `/api/diagnostic-records/*`、`/api/diagnostic-export`、`/api/diagnostics/turns/*` 返回 `403 diagnostic_debug_read_disabled`。
2. **创建角色样本分析超时 / 失败 / 加载 / 取消**
   - `FLUCTLIGHT_UI_FIXTURE_CREATION=analysis-timeout`（返回 `504 request_timeout`）
   - `FLUCTLIGHT_UI_FIXTURE_CREATION=analysis-failure`（返回 `503 analysis_unavailable`）
   - `FLUCTLIGHT_UI_FIXTURE_CREATION=analysis-loading` / `analysis-cancel`
3. **世界模板检查失败 (422)**
   - `FLUCTLIGHT_UI_FIXTURE_WORLD=template-check-failure`
   - `POST /api/fluctlights/:id/world/templates/:tid/runs` 返回 `422 template_check_failed`。
4. **人格切换规则校验失败 (422) / 未确认 / 拒绝**
   - `FLUCTLIGHT_UI_FIXTURE_PROFILE=switch-422`（返回 `422 persona_switch_invalid`）
   - `FLUCTLIGHT_UI_FIXTURE_PROFILE=switch-unknown` / `switch-rejected` / `multi-persona`
5. **承诺分页与版本冲突 (409)**
   - `FLUCTLIGHT_UI_FIXTURE_PROMISES=accept`（6 条多状态数据）
   - `FLUCTLIGHT_UI_FIXTURE_PROMISES=conflict`（提交操作返回 `409 revision_conflict`）
6. **通用空态 / 加载 / 失败**
   - 各域开关均支持 `empty`、`loading`、`failure`（如 `FLUCTLIGHT_UI_FIXTURE_LIBRARY=empty`、`FLUCTLIGHT_UI_FIXTURE_CHAT=empty`、`FLUCTLIGHT_UI_FIXTURE_MEDIA=generation-failure`）。

## 4. 验收机 `mock.sh` 接入示例

在 `/workspace/ux/lib/mock.sh` 的默认 `DEF` 中启用全量验收包（可继续被调用方 `UX_FIXTURE_ENV` 覆盖）：

```bash
DEF="FLUCTLIGHT_UI_FIXTURE_ACCEPT_PACK=1 FLUCTLIGHT_UI_FIXTURE_JOURNEYS=1 FLUCTLIGHT_UI_FIXTURE_PROFILE=accept FLUCTLIGHT_UI_FIXTURE_PEOPLE=normal FLUCTLIGHT_UI_FIXTURE_MEDIA=accept FLUCTLIGHT_UI_FIXTURE_WORLD=accept FLUCTLIGHT_UI_FIXTURE_CHAT=accept FLUCTLIGHT_UI_FIXTURE_CREATION=normal FLUCTLIGHT_UI_FIXTURE_DIARY=normal FLUCTLIGHT_UI_FIXTURE_MANAGEMENT=normal FLUCTLIGHT_UI_FIXTURE_WARDROBE_WORLD=1 FLUCTLIGHT_UI_FIXTURE_PROMISES=accept FLUCTLIGHT_UI_FIXTURE_DIAGNOSTICS=accept FLUCTLIGHT_UI_FIXTURE_OPERATIONS=normal"
```

单场景冒烟示例：

```bash
# 仅测诊断 Debug 禁用 403
UX_FIXTURE_ENV="FLUCTLIGHT_UI_FIXTURE_ACCEPT_PACK=1 FLUCTLIGHT_UI_FIXTURE_DIAGNOSTICS=debug-disabled" /workspace/ux/lib/mock.sh

# 仅测全局 409 写入冲突
UX_FIXTURE_ENV="FLUCTLIGHT_UI_FIXTURE_ACCEPT_PACK=1 FLUCTLIGHT_UI_FIXTURE_WRITE_MODE=conflict" /workspace/ux/lib/mock.sh
```
