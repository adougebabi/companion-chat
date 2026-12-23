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

// T-392: the server answered a reused-world creation with a 503 whose cause was
// an initial wardrobe conflict. The page must show that cause instead of a
// fixed "unconfirmed" text, keep the original identity, and finish creation and
// world binding when the original request is replayed.
const persistenceFailure = () => Object.assign(new Error("Fluctlight activation service is unavailable"), {
  status: 503,
  code: "activation_persistence_failed",
  details: { cause: "initial_wardrobe_slot_upper_body_duplicate" },
});

test("an unconfirmed reused-world creation shows the actual cause and the replay completes creation and binding", async () => {
  const f = joiningFixture();
  const create = f.directory.activate;
  let failing = true;
  f.directory.activate = async (body) => { if (failing) { f.calls.push(body); throw persistenceFailure(); } return create(body); };
  try {
    await f.c.analyze();
    await f.c.activate();
    const original = f.c.pending.value;
    assert.ok(original, "an unknown outcome keeps the original command");
    assert.equal(f.c.draft.activatedId, null);
    assert.match(f.c.error.value, /创建请求结果尚未确认/);
    assert.match(f.c.error.value, /initial_wardrobe_slot_upper_body_duplicate/);

    // Before creation there is nothing to review; the button says so instead of failing silently.
    await f.c.reviewWorldSource();
    assert.match(f.c.error.value, /角色尚未建立，请先查询或重试原激活/);
    assert.equal(f.c.worldSourceReview.value, null);

    failing = false;
    await f.c.activate(true);
    assert.equal(f.calls.length, 2);
    assert.deepEqual(f.calls[1], f.calls[0], "the replay sends the exact original body");
    assert.equal(f.calls[1].requestId, original.value.body.requestId);
    assert.equal(f.calls[1].worldId, "kept-world");
    assert.equal(f.c.pending.value, null);
    assert.equal(f.c.draft.activatedId, "created");
    assert.equal(f.c.draft.worldSelectionConfirmed, true);
    assert.equal(f.c.draft.worldRuntimeId, "kept-world");
  } finally {
    f.c.dispose();
  }
});

test("a definitive wardrobe rejection releases the original creation so the reused-world draft can be fixed", async () => {
  const f = joiningFixture();
  f.directory.activate = async (body) => {
    f.calls.push(body);
    throw Object.assign(new Error("人物激活尚未完成"), { status: 422, code: "initialization_wardrobe_invalid", details: { retryable: false, cause: "initial_wardrobe_item_0_fields_invalid" } });
  };
  try {
    await f.c.analyze();
    await f.c.activate();
    assert.equal(f.c.pending.value, null, "a deterministic rejection is never left as an unconfirmed replay");
    assert.equal(f.c.draft.activatedId, null);
    assert.equal(f.c.draft.worldSource.worldId, "kept-world", "the world choice survives the rejection");
    assert.notEqual(f.c.step.value, "progress");
  } finally {
    f.c.dispose();
  }
});

test("checking the reused world after creation re-reads the binding instead of demanding a missing review", async () => {
  const f = joiningFixture();
  let joined = false;
  const create = f.directory.activate;
  f.directory.activate = async (body) => { const result = await create({ ...body, worldId: undefined }); return result; };
  f.client.selectWorld = async (fid, body) => { joined = true; f.selects.push({ fid, ...body }); return { id: body.worldId }; };
  const catalog = f.client.worldCatalog, world = f.client.world;
  f.client.worldCatalog = async () => (joined ? { items: [], active_binding: { world_id: "kept-world", revision: 1 } } : catalog());
  f.client.world = async () => (joined ? { world: { id: "kept-world", name: "保留的城市" } } : world());
  try {
    await f.c.analyze();
    await f.c.activate();
    assert.equal(f.c.draft.activatedId, "created");
    assert.equal(f.c.draft.worldSelectionConfirmed, true, "the first world step binds the kept world");
    // A later explicit check with nothing rejected re-runs the idempotent readback.
    delete f.c.draft.worldSelectionConfirmed;
    await f.c.reviewWorldSource();
    assert.equal(f.c.worldSourceReview.value, null);
    assert.doesNotMatch(f.c.error.value, /尚未确认无效果/);
  } finally {
    f.c.dispose();
  }
});
