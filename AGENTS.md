

## 禁止提交图片

- 用户明确要求：不再向 Git 提交图片，包括回归截图、参考截图、生成图和 SVG 等图片文件。
- 图片只用于本地验证，放在 Git 忽略范围或仓库外；报告只提交文字、检查结果和必要的几何数据。
- 既有已跟踪图片也不得修改后提交；删除图片允许提交。只有用户后续明确授权提交特定图片时才能例外。
- 不使用 `git add -f`、跳过提交钩子或其他包装方式规避此要求。
- 当前仓库使用 `.githooks/pre-commit` 执行 `scripts/check-no-images-in-commit.mjs`。新检出后运行 `pnpm hooks:install` 安装钩子，提交前可运行 `pnpm check:commit-images`。

## 前端 UI 验收

修改 `apps/web` 的页面、组件、样式或修复 UI Bug 时遵守（UI 规范是
[`.cadora/design/ui-spec.md`](.cadora/design/ui-spec.md)，门禁说明见 [前端 UI 质量门禁](docs/frontend-ui-quality.md)）：

1. 先从 UI 规范 K-02 的共享模式清单（`@/components/patterns`）选择页面模式与组件；
   只有确实没有合适模式时才新增组件（K-04）。颜色、字号、圆角、阴影、层级、动效只用规范 §2 的 token。
2. 新组件先加入 UI Lab（`apps/web/ui-lab/`），覆盖适用的正常 / 长文本 / 空态 / 加载 /
   失败 / 禁用状态与三个视口，再接入真实业务数据与事件。
3. 不在业务 CSS 中覆盖共享组件的关键几何属性；修 UI Bug 不能只补一条 CSS 覆盖了事，
   要修正共享模式或其用法，并补上能复现该问题的浏览器检查。
4. 运行 `node apps/web/scripts/ui-gate.mjs`（或 `pnpm --filter @fluctlight/web ui:gate`）。
   **只有结果为 `pass`（或无 UI 改动时的 `not-applicable`）才能报告 UI 验收完成。**
   `fail` 与 `unverified`（浏览器不可用、缺少已审核基准、改动无浏览器覆盖）都必须如实
   报告为未通过 / 未验证，不得表述为通过。"代码能运行、jsdom 测试通过"不是 UI 验收结果。
5. 视觉基准只能在设计变更审核后用 `ui:baselines approve --reason …` 更新；不得为通过测试
   重录基准、放宽阈值或删除断言。基准图片在仓库根 `.ui-baselines/`，不提交。

## LLM 提示词修改必读

修改任何 Agent、Writer、媒体/视觉任务、Kev 或模型修复请求前，先读
本节规则与 [Agent 提示词组成清单](docs/llm-prompt-composition.md)（完整旧契约见 `git show ael-final:.ael/specs/backend/prompt-composition-contract.md`，待重写进 `.cadora/specs/`）。

- **不得通过新增、恢复或调整 prompt/context 输入 token 上限、response/output
  输出 token 上限、分段配额、预算拒绝或按 token 估算截断来优化提示词。**
  不发送 `max_tokens` / `max_completion_tokens`；估算只用于诊断。
- 统一结构：运行协议与必要人格约束 + 按任务选择的 JSON 动态数据 + 按需历史
  + 当前输入一次。保留原生工具协议和真实图片。
- 聊天类 Agent（direct 私聊主回合、fact-only 认知与 Writer）例外：采用四段结构——
  运行协议（自然语言短规则）+ 人格设定（逐项文本）、Markdown 动态信息（现在 / 关于对方 /
  目标 / 记得的事）、聊天摘要、未总结消息。不写元数据说明字段；需要原样传递的业务值
  （schema、文档、actor 自有 value）以内联 JSON 保留。`chat_prompt_markdown_test.go`
  约束结构、禁用键与样例上限，修改聊天提示词时同步更新。
- 无用数据库 ID、版本、digest、执行/调度元数据留在 Core。必要业务引用须有明确
  消费方；禁止按字段后缀递归删键，禁止改写用户正文或 schema 属性。
- 保留记忆/摘要优先及完整对话组的覆盖去重；同来源不同事实必须保留。
- 新增或修改模型入口时同步
  [Agent 提示词组成清单](docs/llm-prompt-composition.md)和真实请求回归。

<!-- CADORA:BEGIN -->
## Cadora

本项目用 Cadora 管理方向、规范、任务和决策，知识在仓库的 `.cadora/` 下：
`direction.md`（方向）、`rules/`（每次改动都要遵守的规则）、`specs/`（按 front matter
的 `paths` 适用的规范）、`design/`（设计规范）、`decisions/`（决策）、`recipes/verify.yaml`（验收配方）。

- 做工程改动前，先读 `.cadora/rules/` 全部规则，以及 `paths` 覆盖要改文件的 `.cadora/specs/`、`.cadora/design/`。
- `.cadora/` 的修改通过 Cadora 的知识提案走（由人批准），不要在普通开发任务里顺手改。
- AEL 时期的旧规范、任务和过程记录已从仓库移除，需要时用 `git show ael-final:<路径>` 查看（如 `ael-final:.ael/specs/backend/prompt-composition-contract.md`）；它们只作参考，不是现行规范，不要搬回仓库。
<!-- CADORA:END -->
