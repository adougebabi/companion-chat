---
title: UI 规范执行规则
summary: 前端 UI 改动以 .cadora/design/ui-spec.md 为唯一规范，验收引用规则编号
paths:
    - apps/web
---

- 前端 UI 改动以 `.cadora/design/ui-spec.md` 为准，它是设计 token、组件选用、控件选型和细节打磨的唯一来源；其他文档与它冲突时以它为准。
- T（token）、K（组件化）、U（基础规范）、A（去 AI 味）是底线，不得违反；C、P 要偏离时在 PR 描述里写明编号和理由。
- 新增控件、交互或共享组件前，先在规范的 §3「组件化」和 §6「控件选型」里找到对应条目；找不到就先提知识提案补规范，再写代码。
- 只检查本次新增和修改的行；改到哪个文件，被改动的部分必须符合规范。旧代码按规范 §1.4 的整改清单逐步迁移。
- UI 任务的验收标准引用规则编号（T-xx、K-xx、U-xx、A-xx、C-xx、P-xx），验收打回时写明违反的编号。
- 引用外部 UI 参考库（https://ui.im0o.top）时，按它的 `/llms.txt` 阅读说明只拉相关的 `/cases/<id>.md` 或 `/tracks/<track>.md`，不整站抓取。
