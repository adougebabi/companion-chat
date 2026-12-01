import test from "node:test";
import assert from "node:assert/strict";
import { creationFixture, validAnalysis } from "./support/creation-fixture.mjs";
const named = () => creationFixture(async () => { const v = validAnalysis(); v.core_persona.identity = { ...(v.core_persona.identity || {}), name: "林青", timezone: "Asia/Shanghai" }; return v; });
import { reusableWorlds } from "../src/approved-ui/world-sources.mjs";

test("Owner worlds stay joinable after every character was cleared", async () => {
  const client = {
    ownerWorlds: async () => ({
      items: [{ id: "kept-world", name: "保留的城市", revision: 3, members: [], creator_fluctlight_id: null, npc_count: 2, place_count: 5 }],
      next_cursor: null,
    }),
    worldCatalog: async () => { throw Error("no character catalog is needed"); },
  };
  const result = await reusableWorlds(client, []);
  assert.equal(result.unavailable, 0);
  assert.equal(result.items.length, 1);
  assert.equal(result.items[0].id, "kept-world");
  assert.equal(result.items[0].characterName, "");
});

test("Owner world directory names current members and falls back to character catalogs when unreadable", async () => {
  const listed = await reusableWorlds(
    { ownerWorlds: async () => ({ items: [{ id: "w", name: "城", revision: 1, members: [{ fluctlight_id: "A", name: "旧名" }] }], next_cursor: null }) },
    [{ id: "A", name: "苏晚" }],
  );
  assert.equal(listed.items[0].fluctlightId, "A");
  assert.equal(listed.items[0].characterName, "苏晚");
  const fallback = await reusableWorlds(
    { ownerWorlds: async () => { throw Error("offline"); }, worldCatalog: async () => ({ items: [{ id: "w", name: "城", revision: 1 }] }) },
    [{ id: "A", name: "苏晚" }],
  );
  assert.equal(fallback.items[0].id, "w");
  assert.equal(fallback.unavailable, 0);
});

function joiningFixture({ moveFails = false } = {}) {
  const f = named();
  let binding = null;
  const selects = [];
  f.client.worldCatalog = async () => ({ items: [], active_binding: binding });
  f.client.ownerWorld = async (id) => ({ available: true, world: { id, name: "保留的城市", background: "海边小城" }, places: [] });
  f.client.catalogWorld = async () => { throw Error("a kept world has no member character to read through"); };
  f.client.selectWorld = async (fid, body) => { selects.push({ fid, ...body }); binding = { world_id: body.worldId, revision: 1 }; return { id: body.worldId }; };
  f.client.world = async () => ({ world: binding ? { id: binding.world_id, name: "保留的城市" } : null });
  // The server binds an explicit join inside creation admission.
  f.directory.activate = async (body) => { f.calls.push(body); if (body.worldId) binding = { world_id: body.worldId, revision: 1 }; return { id: "created" }; };
  if (moveFails) f.directory.move = async () => { throw Error("所选分组已不存在，请重新读取"); };
  f.c.selectExistingWorld({ id: "kept-world", fluctlightId: "", revision: 3, name: "保留的城市" });
  f.c.draft.bio = "喜欢书与绘画";
  return { ...f, selects };
}

test("joining an existing world is sent with activation so the binding never waits on later browser steps", async () => {
  const f = joiningFixture();
  try {
    await f.c.analyze();
    await f.c.activate();
    assert.equal(f.calls[0].worldId, "kept-world");
    assert.equal(f.c.draft.worldSelectionConfirmed, true);
    assert.equal(f.selects.length, 0, "an already bound join needs no second selection");
  } finally {
    f.c.dispose();
  }
});

test("a failed group move is recorded separately and does not block joining the world", async () => {
  const f = joiningFixture({ moveFails: true });
  try {
    await f.c.analyze();
    await f.c.activate();
    assert.equal(f.c.draft.worldSelectionConfirmed, true);
    assert.match(f.c.draft.groupStepError, /分组已不存在/);
    assert.notEqual(f.c.draft.groupConfirmed, true);
  } finally {
    f.c.dispose();
  }
});

test("world progress reports the actual blocker instead of a fixed persona message", async () => {
  const f = named();
  f.c.draft.bio = "喜欢书与绘画";
  try {
    await f.c.analyze();
    await f.c.activate();
    const stage = async (world, persona, extra = {}) => {
      Object.assign(f.c.draft, extra);
      f.client.world = async () => ({ world });
      f.client.detail = async () => ({ persona_preparation: persona, current_revision: 0 });
      await f.c.refreshProgress();
      return f.c.progress.value.stages.find((s) => s.key === "world");
    };
    let s = await stage(null, { status: "pending", intent_status: "pending" }, { worldStepError: "共享世界加入尚未读回，原请求已保留。" });
    assert.equal(s.state, "failed");
    assert.match(s.note, /尚未加入生活世界：共享世界加入尚未读回/);
    assert.equal(s.retryable, true);
    s = await stage(null, { status: "pending", intent_status: "pending" }, { worldStepError: undefined });
    assert.equal(s.state, "pending");
    assert.match(s.note, /加入世界后开始/);
    s = await stage({ id: "w", name: "城" }, { status: "pending", intent_status: "retry", error_code: "persona_compilation_failed" });
    assert.equal(s.state, "running");
    assert.match(s.note, /正在自动重试（persona_compilation_failed）/);
    s = await stage({ id: "w", name: "城" }, { status: "pending", intent_status: "pending" }, { groupStepError: "分组已不存在" });
    assert.equal(s.state, "pending");
    assert.match(s.note, /已加入「城」。等待后台开始整理人格资料。分组未确认：分组已不存在/);
    s = await stage({ id: "w", name: "城" }, { status: "failed", intent_status: "failed", can_recover: true });
    assert.equal(s.state, "failed");
    assert.equal(s.personaCanRecover, true);
    s = await stage({ id: "w", name: "城" }, { status: "ready" }, { groupStepError: undefined });
    assert.equal(s.state, "ready");
  } finally {
    f.c.dispose();
  }
});
