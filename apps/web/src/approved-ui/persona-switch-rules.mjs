// Persona switch rules as the Owner declares them in
// core_persona.personality_system.switching.rules. Two kinds are executable:
// a clock window Core evaluates (persistent_deterministic + schedule) and a
// scene or chat atmosphere System One judges (persistent_semantic). A rule
// without kind is treated as a scene rule, as Core does. Forced takeover is a
// separate declaration (takeover_rules).

export const SWITCH_KIND_SCHEDULE = "persistent_deterministic";
export const SWITCH_KIND_SCENE = "persistent_semantic";
const clock = /^(?:[01]\d|2[0-3]):[0-5]\d$/;

export const isSwitchClock = (value) => typeof value === "string" && clock.test(value.trim());

/** Rules from either declared shape: `switching: {rules: []}` or `switching: []`. */
export function switchRulesOf(system) {
  const switching = system?.switching;
  if (Array.isArray(switching)) return switching.filter((rule) => rule && typeof rule === "object");
  return Array.isArray(switching?.rules) ? switching.rules.filter((rule) => rule && typeof rule === "object") : [];
}

/** The switching object with new rules; other switching fields (cooldown, default profile) stay. */
export function withSwitchRules(switching, rules) {
  const base = switching && typeof switching === "object" && !Array.isArray(switching) ? switching : {};
  return { ...base, rules };
}

export function switchProfilesOf(system) {
  return (Array.isArray(system?.profiles) ? system.profiles : [])
    .filter((profile) => profile && typeof profile.id === "string" && profile.id.trim())
    .map((profile) => ({ id: profile.id, name: String(profile.name || "").trim() || profile.id }));
}

export const switchRuleIsSchedule = (rule) => rule?.kind === SWITCH_KIND_SCHEDULE;

function uniqueRuleId(prefix, rules) {
  const used = new Set(rules.map((rule) => rule?.id));
  for (let n = rules.length + 1; ; n++) if (!used.has(`${prefix}_${n}`)) return `${prefix}_${n}`;
}

export function newSwitchRule(kind, rules = [], profiles = []) {
  const schedule = kind === SWITCH_KIND_SCHEDULE;
  return {
    id: uniqueRuleId(schedule ? "clock" : "scene", rules),
    kind: schedule ? SWITCH_KIND_SCHEDULE : SWITCH_KIND_SCENE,
    condition: "",
    ...(schedule ? { schedule: { start: "18:00", end: "08:00" } } : {}),
    target_profile_id: profiles[1]?.id || profiles[0]?.id || "",
    priority: 0,
    enabled: true,
  };
}

/** Change kind; a clock rule gains a default window, a scene rule drops it. */
export function setSwitchRuleKind(rule, kind) {
  const next = { ...rule, kind };
  if (kind === SWITCH_KIND_SCHEDULE) next.schedule = isSwitchClock(rule.schedule?.start) && isSwitchClock(rule.schedule?.end) ? rule.schedule : { start: "18:00", end: "08:00" };
  else delete next.schedule;
  return next;
}

const profileName = (profiles, id) => profiles.find((profile) => profile.id === id)?.name || id || "未指定人格";

/** One readable line, e.g. "定时：每天 18:00–08:00（跨夜）→ 切到 夜晚". */
export function describeSwitchRule(rule, profiles = []) {
  const target = `→ 切到 ${profileName(profiles, rule?.target_profile_id)}`;
  const source = rule?.source_profile_id ? `（仅从 ${profileName(profiles, rule.source_profile_id)}）` : "";
  const off = rule?.enabled === false ? "（已停用）" : "";
  if (switchRuleIsSchedule(rule)) {
    const { start = "", end = "" } = rule.schedule || {};
    const overnight = isSwitchClock(start) && isSwitchClock(end) && end < start ? "（跨夜）" : "";
    return `定时：每天 ${start || "?"}–${end || "?"}${overnight} ${target}${source}${off}`;
  }
  const condition = String(rule?.condition || "").trim() || "未填写条件";
  return `场景：${condition} ${target}${source}${off}`;
}

/** Problems that would make Core disable or reject a rule; [] when all rules are executable. */
export function validateSwitchRules(rules, profiles = []) {
  const problems = [], ids = new Set(), declared = new Set(profiles.map((profile) => profile.id));
  rules.forEach((rule, index) => {
    const add = (message) => problems.push({ index, message: `第 ${index + 1} 条规则：${message}` });
    const id = String(rule?.id || "").trim();
    if (!id) add("缺少规则标识");
    else if (ids.has(id)) add(`规则标识「${id}」重复`);
    ids.add(id);
    if (rule?.kind != null && rule.kind !== SWITCH_KIND_SCHEDULE && rule.kind !== SWITCH_KIND_SCENE) add("切换方式只能是定时或场景");
    if (!rule?.target_profile_id) add("请选择切换到的人格");
    else if (declared.size && !declared.has(rule.target_profile_id)) add("切换到的人格不在人格档案里");
    if (rule?.source_profile_id) {
      if (declared.size && !declared.has(rule.source_profile_id)) add("来源人格不在人格档案里");
      if (rule.source_profile_id === rule.target_profile_id) add("来源人格和目标人格不能相同");
    }
    if (switchRuleIsSchedule(rule)) {
      const { start, end } = rule.schedule || {};
      if (!isSwitchClock(start) || !isSwitchClock(end)) add("开始和结束时间要写成 24 小时制 HH:MM");
      else if (start === end) add("开始和结束时间不能相同");
    } else if (!String(rule?.condition || "").trim()) add("场景切换需要写明条件");
  });
  return problems;
}

/** Before saving: a clock rule without its own wording records its window as condition text. */
export function finalizeSwitchRules(rules) {
  return rules.map((rule) => switchRuleIsSchedule(rule) && !String(rule.condition || "").trim()
    ? { ...rule, condition: `每天 ${rule.schedule.start}-${rule.schedule.end}` }
    : rule);
}
