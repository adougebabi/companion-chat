---
title: 验收证据怎么算
summary: 跳过不算通过，真实模型场景串行，UI 门禁只认 pass 或 not-applicable
---

- UI 门禁（`pnpm --filter @fluctlight/web ui:gate`）只有 `pass` 或 `not-applicable` 算通过；`unverified` 一律不是通过。新功能缺少浏览器覆盖时，补 UI Lab fixture 或 e2e，不用 Playwright 逐步点页面、反复截图来下结论。
- Go 用例里需要隔离 PostgreSQL 的，必须设置 `GO_CORE_TEST_DATABASE_URL`（只能指向一次性测试库）；没设置而被跳过的，列为未覆盖，不能当作通过。
- 真实模型行为的验收（`node scripts/e2e/v3-regression/run.mjs --case Lxx --live --run-dir <仓库外的私有目录>`）在 Mac 上执行，只跑相关编号，按顺序执行不并行。需要本地模型、ComfyUI 或真实 Provider 的任务，派到 Mac 空间。
- 视觉基准只在设计变更审核后用 `ui:baselines approve --reason …` 更新；不为通过测试重录基准、放宽阈值或删断言。
