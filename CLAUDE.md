<!-- CADORA:BEGIN -->
## Cadora

本项目用 Cadora 管理方向、规范、任务和决策，知识在仓库的 `.cadora/` 下：
`direction.md`（方向）、`rules/`（每次改动都要遵守的规则）、`specs/`（按 front matter
的 `paths` 适用的规范）、`design/`（设计规范）、`decisions/`（决策）、`recipes/verify.yaml`（验收配方）。

- 做工程改动前，先读 `.cadora/rules/` 全部规则，以及 `paths` 覆盖要改文件的 `.cadora/specs/`、`.cadora/design/`。
- `.cadora/` 的修改通过 Cadora 的知识提案走（由人批准），不要在普通开发任务里顺手改。
- AEL 时期的旧规范、任务和过程记录已从仓库移除，需要时用 `git show ael-final:<路径>` 查看（如 `ael-final:.ael/specs/backend/prompt-composition-contract.md`）；它们只作参考，不是现行规范，不要搬回仓库。
<!-- CADORA:END -->
