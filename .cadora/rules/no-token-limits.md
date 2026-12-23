---
title: 模型输入输出不设应用层 token 上限
summary: 提示词问题靠职责清晰、按需装配、来源去重解决，不靠截断
paths:
    - apps/core-go
---

- 不新增、恢复或调整应用层的输入/输出 token 上限、分段配额、预算拒绝或按 token 估算的截断；不发送 `max_tokens` / `max_completion_tokens`，估算只用于诊断。
- 超时、领域查询的条数限制与 token 限制是两回事，分开处理。
- 修改任何 Agent、Writer、媒体/视觉任务或模型修复请求前，先读 AGENTS.md「LLM 提示词修改必读」。
