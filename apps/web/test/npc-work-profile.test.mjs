import test from "node:test";
import assert from "node:assert/strict";
import { npcDraft, npcWrite, npcWorkProfileBody, acknowledgeNpcDraft, rebaseNpcDraft } from "../src/approved-ui/people-commands.mjs";

const row = (extra = {}) => ({ id: "npc", name: "服装店老板", role: "店主", bio: "", home_place_id: "home", routine: [], status: "active", enabled: true, position_mode: "routine", revision: 3, ...extra });

test("an NPC without a work profile keeps its hand-written routine and sends no profile", () => {
  const body = npcWrite(npcDraft(row()));
  assert.equal(Object.hasOwn(body, "workProfile"), false);
});

test("enabling the work profile sends the closed camelCase envelope the server derives the routine from", () => {
  const d = npcDraft(row());
  d.work = { ...d.work, enabled: true, workPlaceId: "shop", day: "weekday", start: "10:00", end: "20:00", sleepStart: "23:00", sleepEnd: "07:00", activity: "看店" };
  assert.deepEqual(npcWrite(d).workProfile, { workPlaceId: "shop", day: "weekday", start: "10:00", end: "20:00", activity: "看店", sleepStart: "23:00", sleepEnd: "07:00" });
});

test("turning a stored profile off clears it explicitly", () => {
  const d = npcDraft(row({ work_profile: { work_place_id: "shop", day: "daily", start: "09:00", end: "18:00", activity: "工作" } }));
  assert.equal(d.work.enabled, true);
  d.work.enabled = false;
  assert.deepEqual(npcWrite(d).workProfile, {});
});

test("invalid hours are rejected before submission", () => {
  const base = { enabled: true, workPlaceId: "shop", day: "daily", start: "09:00", end: "18:00", activity: "工作" };
  assert.throws(() => npcWorkProfileBody({ ...base, workPlaceId: "" }), /工作地点/);
  assert.throws(() => npcWorkProfileBody({ ...base, start: "20:00", end: "10:00" }), /早于下班/);
  assert.throws(() => npcWorkProfileBody({ ...base, sleepStart: "23:00", sleepEnd: "10:00" }), /睡眠/);
  assert.deepEqual(Object.keys(npcWorkProfileBody(base)).sort(), ["activity", "day", "end", "start", "workPlaceId"]);
});

test("acknowledged and rebased drafts keep the saved profile", () => {
  const d = npcDraft(row());
  d.work = { ...d.work, enabled: true, workPlaceId: "shop" };
  const body = npcWrite(d);
  const saved = acknowledgeNpcDraft(d, { revision: 4 }, body);
  assert.equal(saved.source.work_profile.work_place_id, "shop");
  const rebased = rebaseNpcDraft(npcDraft(saved.source), row({ revision: 5, work_profile: { work_place_id: "other", day: "daily", start: "08:00", end: "16:00" } }));
  assert.equal(rebased.work.workPlaceId, "other");
});

test("acknowledging a save keeps the routine and profile Core saved, not the submitted ones", () => {
  const d = npcDraft(row({ routine: [{ day: "daily", start: "09:00", end: "10:00", place_id: "old", activity: "旧" }] }));
  d.work = { ...d.work, enabled: true, workPlaceId: "shop", day: "daily", start: "10:00", end: "20:00", activity: "看店" };
  const body = npcWrite(d);
  const derived = [{ day: "daily", start: "10:00", end: "20:00", place_id: "shop", activity: "看店" }];
  const profile = { work_place_id: "shop", day: "daily", start: "10:00", end: "20:00", activity: "看店", sleep_start: "23:00", sleep_end: "07:00" };
  const saved = acknowledgeNpcDraft(d, { revision: 4, routine: derived, work_profile: profile }, body);
  assert.deepEqual(saved.source.routine, derived);
  assert.deepEqual(saved.routine, derived);
  assert.deepEqual(saved.source.work_profile, profile);
});
