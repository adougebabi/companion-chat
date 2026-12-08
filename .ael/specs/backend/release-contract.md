---
paths:
    - infra/release
    - .github/workflows
---

# Release Contract

Image build and publication for the Core (`fluctlight-core-go`) and Web
(`fluctlight-web`) images. Real releases and deployment switches need task
authorization.

## CI (`.github/workflows/fluctlight-ci.yml`)

- The only pre-build validation job is Go formatting (`gofmt -l`). Unit,
  integration, type checks, client regeneration and acceptance gates are not CI
  prerequisites; image packaging success says nothing about business
  acceptance.
- PRs run validation only. No release credentials on PRs and no
  `pull_request_target`.
- `master`/`main` push publishes `:latest`. Test channels publish only on push
  or dispatch of an allow-listed branch:

| Source ref | Channel |
| --- | --- |
| `codex/fact-only-reply-vision` | `fact-only` |
| `codex/fluctlight-functional-recovery` | `functional-recovery` |
| `codex/demo-fullsite-audit-20261028`, `codex/fluctlight-meromero-plugin-humanization` | `demo-fullsite-audit` |

  The allowlist lives in both the workflow branch filters and
  `CHANNELS` in `infra/release/fact_only_release.py`; change them together.
- `fluctlight-ui-quality.yml` is a separate real-browser UI gate; visual
  baselines are never committed (only the lock file).

## Test-channel publication

```text
python3 infra/release/fact_only_release.py record  --output <component>.json
python3 infra/release/fact_only_release.py promote --directory <dir> --output <channel>-release.json
python3 infra/release/switch_images.py --env-file <private> --manifest <published.json> [--apply]
```

- Immutable tag: `<channel>-<sha>-<run_id>-<attempt>`. Every record in a set
  must share that identity and channel; cross-channel sets, ref/channel
  mismatches and unlisted refs fail before publication.
- Promotion re-checks the remote branch HEAD before each alias, copies by
  digest to `<channel>-latest`, and verifies the resulting registry digest.
  Promotion concurrency is per channel (both demo branches serialize).
- Two registries are not atomic: only `status=published` is a complete
  release. A partial failure keeps `promotion_failed` plus evidence of already
  promoted components.
- `switch_images.py` previews by default and switches `CORE_GO_IMAGE` and
  `WEB_IMAGE` only with `--apply`. The Worker build ID identifies the artifact.
- Deploy Core and Web digests from the same complete manifest and check the
  running containers; mutable tags are never the release identity.
- Rollback: choose stable refs explicitly, restore compatible settings and
  drain new tasks.

## Tests

`infra/release/test_fact_only_release.py`: missing/mixed sets, stale head
before/after one component, digest verification, channel isolation,
cross-channel rejection, no stable-alias writes. Mocked registry tests do not
prove a real publication or deployment.
