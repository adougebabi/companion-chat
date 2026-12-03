---
paths:
    - apps/core-go/internal/platform/redis_pipeline.go
    - apps/core-go/cmd/worker/main.go
    - infra/redis
---

# Fluctlight Event Contract

PostgreSQL `platform_outbox_events` is the durable authority for domain events.
Redis Streams (`fluctlight:events:v1`) is an at-least-once transport only: it
never runs workflows, durable timers, delayed jobs or domain transactions, and a
lost Redis volume is rebuilt from PostgreSQL. Outbox writes happen inside the
business transaction — see [Persistence](fluctlight-persistence-contract.md).

## Envelope and roles

`platform.EventEnvelope`: `event_id`, `event_type`, `schema_version`,
`aggregate_type` / `aggregate_id` / `aggregate_sequence`, optional
`fluctlight_id`, `causation_id`, `correlation_id`, `occurred_at`, `payload`.

- `OutboxPublisher.PublishOnce` claims committed rows (`FOR UPDATE SKIP LOCKED`,
  claim lease 30 s), `XADD`s them, then marks `published_at` only while it still
  owns the claim. No transaction is held across Redis I/O.
- `EventConsumer.ConsumeOnce` reclaims idle entries (`XAUTOCLAIM`, 30 s idle),
  reads new ones, and per message runs inbox + effect + consumer head in one
  PostgreSQL transaction, then `XACK`s.
- Durable groups: `api-notifications` (applies notification sources),
  `cache-projections`, `integration-observers`
  (`platform.DurableConsumerGroups`). Add a group only with a real consumer.
- The Worker owns the publisher and all groups. The API never polls Redis or
  Temporal queues.

## Invariants

- Stream entries originate only from committed outbox rows.
- `event_id` is the idempotency key; Redis stream IDs are delivery positions,
  never business IDs.
- `XACK` only after the PostgreSQL commit. A duplicate delivery reuses the
  existing inbox result and creates no second effect.
- The consumer registers `defer tx.Rollback` immediately after `Begin`, before
  sequence validation, so early returns (gap, error) never leak an idle
  transaction that starves the Worker pool.
- Aggregate sequence gaps are rejected, never guessed.
- Trim (`MAXLEN` 10000) runs only when no durable group has pending entries.
- There is no progress stream. Clients read final status from Go Core; a
  `fluctlight:progress:v1` stream is not implemented and must not be assumed.

## Error matrix

| Condition | Result |
| --- | --- |
| Redis publish fails | Release claim, back off (attempts² seconds); after 5 attempts set `failed_at`. |
| Crash after `XADD`, before `published_at` | Republish the same `event_id`; consumers deduplicate. |
| Claim lost before settlement | Settlement fails; another publisher retries. |
| Missing/invalid envelope | `platform_consumer_failures` row `poison`, then `XACK`. |
| Consumer error or aggregate gap | Rollback, failure row with attempt count, entry stays pending; at 5 attempts it becomes `poison` and is acknowledged. |
| Crash after commit, before `XACK` | Redelivery hits the inbox, no new effect, then `XACK`. |
| Redis volume lost | Recreate stream/groups; republish from the outbox. |

## Tests

`internal/platform/redis_pipeline_test.go` (miniredis + PostgreSQL): publish,
duplicate delivery, poison, claim retry, group isolation, gap rollback, crash
windows around `XADD`/`published_at` and commit/`XACK`.

## Related

- [Persistence](fluctlight-persistence-contract.md) — outbox, transactions.
- [Workflow](fluctlight-workflow-contract.md) — durable execution (Temporal), not Streams.
