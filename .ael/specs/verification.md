---
title: 验证方法
summary: 验证角色怎么验、怎么回报；开发者完成前自测也照此执行
---
# 验证方法

适用于验证角色，以及开发者在 `ael task done` 之前的自测。

1. 在任务记录的 commit 上验证：`git fetch` 后 `git worktree add <目录> <commit>`，不用开发者的目录。
2. 统一运行 `node scripts/ael-verify.mjs <步骤…>`，只读它打印的摘要。完整日志在 `~/.cache/fluctlight-verify/<时间>/`，只为失败项打开对应日志或截图。按改动选步骤：
   - `apps/web`：`ui web-unit`。UI 门禁按改动自动挑选浏览器用例，只有 `pass` 或 `not-applicable` 算通过（见 AGENTS.md「前端 UI 验收」）。
   - `apps/core-go`：`go`。需要隔离 PostgreSQL 的用例要设置 `GO_CORE_TEST_DATABASE_URL`（只能指向一次性测试库），否则被跳过并列为未覆盖，不能当作通过。
   - `packages/*`：`cmd "pnpm --filter <包名> test"`。
   - 真实模型行为（任务标了 `verify_on: mac`）：在 Mac 上运行 `regression --run --case Lxx --live --run-dir <私有目录>`，只跑和改动相关的编号；真实模型场景按顺序执行，不并行。
3. 回报：`ael task pass --checks-file <checks.json>`；有失败项时用 `ael task back --reason <结论> --checks-file <checks.json>`。
4. 不要用 Playwright 逐步点页面、反复截图来判断结果。新功能缺少浏览器覆盖时 UI 门禁会判为未验证：退回，让开发者补 UI Lab fixture 或 e2e。
5. 脚本退出码 4 表示环境问题（没有浏览器、`go` 不在 PATH、找不到结果文件等）：修好环境再验，或用 `ael task release` 放回任务，不要回报为失败。
6. 截图和日志不进仓库。
7. 分发：需要本地模型、ComfyUI 或真实 Provider 才能验证的任务，建任务时加 `--verify-on mac`。
