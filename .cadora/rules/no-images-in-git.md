---
title: 不向 Git 提交图片
summary: 截图、日志、备份放在仓库外，不跳过图片提交钩子
---

- 禁止向 Git 提交任何图片，包括修改仓库里已有的图片。
- 截图、日志、备份、视觉基准（`.ui-baselines/`）放在仓库外或已忽略的目录，不进提交。
- 不跳过 `.githooks` 里的图片检查（`pnpm check:commit-images`），不用 `--no-verify` 绕开。
