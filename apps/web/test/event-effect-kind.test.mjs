import test from "node:test";
import assert from "node:assert/strict";
import { EventDefinitionFields, eventEffectLabels, newEventDefinition, npcScheduleForMode, resetEffectForKind } from "../src/v3/proto/components/event-definition.js";

test("npc_schedule has its own label instead of falling back to the first option", () => {
  assert.equal(eventEffectLabels.npc_schedule, "NPC 当日日程调整");
  const d = newEventDefinition();
  d.effects.push({ kind: "npc_schedule", scope: "world", value: "加班", npc_id: "npc", schedule: { mode: "work_hours", start: "10:00", end: "22:00" } });
  const html = EventDefinitionFields(d);
  assert.match(html, /<option value="npc_schedule" selected/);
  assert.match(html, /data-schedule-mode/);
});

test("switching an npc_schedule effect to another kind drops its schedule and NPC", () => {
  const condition = { require_presence: false };
  const effect = { kind: "npc_schedule", scope: "world", value: "x", npc_id: "npc", schedule: { mode: "day_off" } };
  resetEffectForKind(effect, "weather", condition);
  assert.deepEqual(effect, { kind: "weather", scope: "world", value: "x" });
});

test("switching to npc_schedule seeds a world-scope effect with a closed schedule", () => {
  const effect = { kind: "place_availability", scope: "place", place_id: "p", value: "closed" };
  resetEffectForKind(effect, "npc_schedule", {});
  assert.deepEqual(effect, { kind: "npc_schedule", scope: "world", value: "closed", npc_id: "", schedule: { mode: "day_off" } });
});

test("changing the schedule mode keeps only the fields that mode accepts", () => {
  const slot = { mode: "slot", start: "14:00", end: "15:00", place_id: "market", activity: "进货" };
  assert.deepEqual(npcScheduleForMode("work_hours", slot), { mode: "work_hours", start: "14:00", end: "15:00", activity: "进货" });
  assert.deepEqual(npcScheduleForMode("day_off", slot), { mode: "day_off", activity: "进货" });
  assert.deepEqual(npcScheduleForMode("slot", { mode: "day_off" }), { mode: "slot", start: "", end: "", place_id: "", activity: "" });
});
