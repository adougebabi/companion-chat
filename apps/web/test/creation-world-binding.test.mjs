import test from "node:test";
import assert from "node:assert/strict";
import { creationFixture, validAnalysis } from "./support/creation-fixture.mjs";
import { persistentCommand, deterministicCommandFailure } from "../src/v3/providers/persistent-command.mjs";
import { activationTerminalFailure, activationWorldFields } from "../src/v3/creation-activation-failure.mjs";

const named = () => creationFixture(async () => { const v = validAnalysis(); v.core_persona.identity = { ...(v.core_persona.identity || {}), name: "林青", timezone: "Asia/Shanghai" }; return v; });
const memory = () => { const values = new Map(); return { getItem: (k) => values.get(k) ?? null, setItem: (k, v) => values.set(k, v), removeItem: (k) => values.delete(k) }; };
const apiError = (status, code, details = {}) => Object.assign(new Error(code), { status, code, details });

test("every confirmed world choice travels with activation", () => {
  assert.deepEqual(activationWorldFields({ worldSource: { worldId: "kept" }, useDefaultWorld: true }), { worldId: "kept" });
  assert.deepEqual(activationWorldFields({ useDefaultWorld: true, worldChoiceConfirmed: true }), { useDefaultWorld: true });
  assert.deepEqual(activationWorldFields({ useDefaultWorld: true }), {}, "an unconfirmed default never authorizes a world");
  assert.deepEqual(activationWorldFields({ worldResourceId: "r", worldResourceVersion: "v1" }), { worldResourceId: "r", worldResourceVersion: "v1" });
  assert.deepEqual(activationWorldFields({ worldResourceId: "r" }), {});
});

test("the daily world is bound by admission and the browser world step stays idempotent", async () => {
  const f = named();
  let binding = null, writes = 0;
  f.client.world = async () => ({ world: binding });
  f.client.updateRuntimeWorld = async () => { writes++; throw Error("admission already bound the daily world"); };
  f.directory.activate = async (body) => { f.calls.push(body); if (body.useDefaultWorld) binding = { id: "daily", name: "日常世界" }; return { id: "created" }; };
  f.c.draft.bio = "喜欢书与绘画";
  try {
    await f.c.analyze();
    await f.c.activate();
    assert.equal(f.calls[0].useDefaultWorld, true);
    assert.equal(writes, 0, "an already bound world must not be created a second time");
    assert.equal(f.c.draft.worldRuntimeId, "daily");
    assert.equal(f.c.draft.worldSelectionConfirmed, true);
    assert.equal(f.c.draft.worldStepError, undefined);
  } finally {
    f.c.dispose();
  }
});

test("a deleted joined world releases the replayed creation and asks for another world", async () => {
  const f = named();
  let outcome = "lost";
  f.directory.activate = async (body) => {
    f.calls.push(body);
    if (outcome === "lost") throw new TypeError("response lost");
    throw apiError(404, "initial_world_not_found", { retryable: false });
  };
  f.client.ownerWorld = async (id) => ({ available: true, world: { id, name: "已删除的世界", background: "海边小城" }, places: [] });
  f.client.worldCatalog = async () => ({ items: [], active_binding: null });
  f.c.selectExistingWorld({ id: "gone-world", fluctlightId: "", revision: 1, name: "已删除的世界" });
  f.c.draft.bio = "喜欢书与绘画";
  try {
    await f.c.analyze();
    await f.c.activate();
    assert.ok(f.c.pending.value, "an unknown outcome keeps the original command");
    assert.equal(f.c.step.value, "progress");
    outcome = "gone";
    await f.c.activate(true);
    assert.equal(f.c.pending.value, null, "a deterministic failure must not be replayed forever");
    assert.equal(f.c.step.value, "world");
    assert.match(f.c.error.value, /世界已不存在.*选择其他世界/);
    assert.equal(f.calls.length, 2);
    assert.equal(f.calls[0].worldId, "gone-world");
  } finally {
    f.c.dispose();
  }
});

test("deterministic failures release on any attempt; unknown and auth failures keep the identity", async () => {
  assert.equal(deterministicCommandFailure(apiError(409, "anything", { retryable: false })), true);
  assert.equal(deterministicCommandFailure(apiError(409, "activation_request_conflict"), ["activation_request_conflict"]), true);
  assert.equal(deterministicCommandFailure(apiError(409, "activation_request_conflict")), false);
  assert.equal(deterministicCommandFailure(apiError(401, "unauthenticated", { retryable: false })), false);
  assert.equal(deterministicCommandFailure(apiError(503, "unavailable", { retryable: false })), false);
  assert.equal(deterministicCommandFailure(new TypeError("lost")), false);

  const storage = memory();
  let failure = new TypeError("lost");
  const make = () => persistentCommand({ key: "k", storage: () => storage, terminalCodes: ["activation_analysis_conflict"], execute: async () => { throw failure; } });
  await assert.rejects(make().submit({ body: { requestId: "a" } }));
  failure = apiError(409, "activation_request_conflict");
  await assert.rejects(make().retry());
  assert.ok(make().pending(), "an unlisted conflict without retryable:false stays pending");
  failure = apiError(409, "activation_analysis_conflict");
  const error = await make().retry().catch((e) => e);
  assert.equal(error.commandReleased, true);
  assert.equal(make().pending(), null);
  // Codes retained by a caller are never released by the retryable flag.
  const kept = persistentCommand({ key: "kept", storage: () => storage, retainedValidationCodes: ["held"], execute: async () => { throw apiError(409, "held", { retryable: false }); } });
  await assert.rejects(kept.submit({ a: 1 }));
  assert.ok(kept.pending());
});

test("terminal activation failures route to the step that can fix them", () => {
  assert.equal(activationTerminalFailure(apiError(404, "initial_world_not_found", { retryable: false })).step, "world");
  assert.equal(activationTerminalFailure(apiError(409, "world_choice_required")).step, "world");
  const conflict = activationTerminalFailure(apiError(409, "activation_analysis_conflict"));
  assert.equal(conflict.step, "person");
  assert.equal(conflict.invalidateAnalysis, true);
  assert.equal(activationTerminalFailure(apiError(409, "activation_request_conflict")).step, "preview");
  assert.equal(activationTerminalFailure(apiError(409, "activation_analysis_stale")), null, "stale analysis keeps its explicit release flow");
  assert.equal(activationTerminalFailure(new TypeError("lost")), null);
});
