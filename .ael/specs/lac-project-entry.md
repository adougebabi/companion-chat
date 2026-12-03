---
title: Fluctlight 项目工程入口
---

# Fluctlight 工程入口

- 工程流程只用 AEL；规范按任务通过 `ael context` 获取，不加载全部规范。
- 项目概念与现行用户规则以 `CONTEXT.md` 和 `AGENTS.md` 为准。
- 禁止向 Git 提交任何图片（含修改既有图片）；截图、日志、备份放在仓库外，不跳过图片提交钩子。
- 前端只用 React + shadcn/Radix，不恢复 README 中旧的 Vue/Pinia。
- 模型输入不设应用层 token 上限；超时和领域查询数量限制与 token 限制分开处理。
- 真实发布、业务数据库变更和基础设施操作必须有相应任务授权。
