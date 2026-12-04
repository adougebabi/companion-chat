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

/** Change kind; a clock rule gains/restores a window, a scene rule stashes it without losing edits. */
export function setSwitchRuleKind(rule, kind) {
  const next = { ...rule, kind };
  if (kind === SWITCH_KIND_SCHEDULE) {
    const saved = isSwitchClock(rule.schedule?.start) && isSwitchClock(rule.schedule?.end)
      ? rule.schedule
      : isSwitchClock(rule._savedSchedule?.start) && isSwitchClock(rule._savedSchedule?.end)
        ? rule._savedSchedule
        : { start: "18:00", end: "08:00" };
    next.schedule = saved;
    delete next._savedSchedule;
    if (rule.kind !== SWITCH_KIND_SCHEDULE) next.condition = "";
  } else {
    if (isSwitchClock(rule.schedule?.start) && isSwitchClock(rule.schedule?.end)) {
      next._savedSchedule = rule.schedule;
    }
    delete next.schedule;
  }
  return next;
}

const clockMinutes = (value) => {
  const [h, m] = String(value).split(":").map(Number);
  return h * 60 + m;
};

export function switchWindowDurationMinutes(start, end) {
  if (!isSwitchClock(start) || !isSwitchClock(end) || start === end) return 0;
  const s = clockMinutes(start), e = clockMinutes(end);
  return e > s ? e - s : 24 * 60 - s + e;
}

export function formatSwitchDuration(minutes) {
  if (!minutes || minutes <= 0) return "";
  const h = Math.floor(minutes / 60), m = minutes % 60;
  return h && m ? `${h} 小时 ${m} 分` : h ? `${h} 小时` : `${m} 分钟`;
}

export function switchWindowNearAllDay(start, end) {
  return isSwitchClock(start) && isSwitchClock(end) && end < start && switchWindowDurationMinutes(start, end) >= 20 * 60;
}

function clockIntervals(start, end) {
  const s = clockMinutes(start), e = clockMinutes(end);
  if (e > s) return [[s, e]];
  return [[s, 24 * 60], [0, e]];
}

export function switchScheduleOverlaps(rules) {
  const overlaps = new Map();
  const active = rules
    .map((rule, index) => ({ rule, index }))
    .filter(({ rule }) => rule?.enabled !== false && switchRuleIsSchedule(rule) && rule.target_profile_id && isSwitchClock(rule.schedule?.start) && isSwitchClock(rule.schedule?.end) && rule.schedule.start !== rule.schedule.end);
  for (let i = 0; i < active.length; i++) {
    for (let j = i + 1; j < active.length; j++) {
      const a = active[i], b = active[j];
      if (a.rule.target_profile_id !== b.rule.target_profile_id) continue;
      const aInt = clockIntervals(a.rule.schedule.start, a.rule.schedule.end);
      const bInt = clockIntervals(b.rule.schedule.start, b.rule.schedule.end);
      const hit = aInt.some(([as, ae]) => bInt.some(([bs, be]) => as < be && bs < ae));
      if (hit) {
        overlaps.set(a.index, `与第 ${b.index + 1} 条切往同一人格的定时规则时段重叠`);
        overlaps.set(b.index, `与第 ${a.index + 1} 条切往同一人格的定时规则时段重叠`);
      }
    }
  }
  return overlaps;
}

const profileName = (profiles, id) => profiles.find((profile) => profile.id === id)?.name || id || "未指定人格";

/** One readable line, e.g. "定时：每天 18:00–08:00（跨夜）→ 切到 夜晚". */
export function describeSwitchRule(rule, profiles = []) {
  const target = `→ 切到 ${profileName(profiles, rule?.target_profile_id)}`;
  const source = rule?.source_profile_id ? ` · 仅从 ${profileName(profiles, rule.source_profile_id)}` : "";
  const prefix = rule?.enabled === false ? "已停用 · " : "";
  if (switchRuleIsSchedule(rule)) {
    const { start = "", end = "" } = rule.schedule || {};
    const mins = switchWindowDurationMinutes(start, end);
    const overnight = switchWindowNearAllDay(start, end)
      ? `（跨夜 · ${formatSwitchDuration(mins)}，接近全天）`
      : isSwitchClock(start) && isSwitchClock(end) && end < start
        ? "（跨夜）"
        : "";
    return `${prefix}定时：每天 ${start || "?"}–${end || "?"}${overnight} ${target}${source}`;
  }
  const raw = String(rule?.condition || "").trim();
  const condition = raw ? (raw.length > 18 ? `${raw.slice(0, 18)}…` : raw) : "未填写条件";
  return `${prefix}场景：${condition} ${target}${source}`;
}

/** Problems that would make Core disable or reject a rule; [] when all rules are executable. */
export function validateSwitchRules(rules, profiles = []) {
  const problems = [], ids = new Set(), declared = new Set(profiles.map((profile) => profile.id));
  rules.forEach((rule, index) => {
    const add = (message, field = "") => problems.push({ index, field, message: `第 ${index + 1} 条规则：${message}` });
    const id = String(rule?.id || "").trim();
    if (!id) add("缺少规则标识");
    else if (ids.has(id)) add(`规则标识「${id}」重复`);
    ids.add(id);
    if (rule?.kind != null && rule.kind !== SWITCH_KIND_SCHEDULE && rule.kind !== SWITCH_KIND_SCENE) add("切换方式只能是定时或场景", "kind");
    if (!rule?.target_profile_id) add("请选择切换到的人格", "target_profile_id");
    else if (declared.size && !declared.has(rule.target_profile_id)) add("切换到的人格不在人格档案里", "target_profile_id");
    if (rule?.source_profile_id) {
      if (declared.size && !declared.has(rule.source_profile_id)) add("来源人格不在人格档案里", "source_profile_id");
      if (rule.source_profile_id === rule.target_profile_id) add("来源人格和目标人格不能相同", "source_profile_id");
    }
    if (switchRuleIsSchedule(rule)) {
      const { start, end } = rule.schedule || {};
      if (!isSwitchClock(start)) add("开始时间需为 24 小时制 HH:MM", "start");
      if (!isSwitchClock(end)) add("结束时间需为 24 小时制 HH:MM", "end");
      if (isSwitchClock(start) && isSwitchClock(end) && start === end) add("开始和结束时间不能相同", "end");
    } else {
      if (!String(rule?.condition || "").trim()) add("场景切换需要写明条件", "condition");
      if (rule?.priority != null && rule?.priority !== "") {
        const num = typeof rule.priority === "number" ? rule.priority : /^-?\d+$/.test(String(rule.priority).trim()) ? Number(rule.priority) : NaN;
        if (!Number.isInteger(num) || num < -99 || num > 99) add("优先级需为 -99 到 99 的整数", "priority");
      } else if (rule?.priority === "") {
        add("优先级需为 -99 到 99 的整数", "priority");
      }
    }
  });
  return problems;
}

/** Before saving: strip internal stash and record window as condition text if empty. */
export function finalizeSwitchRules(rules) {
  return rules.map((rule) => {
    const clean = { ...rule };
    delete clean._savedSchedule;
    if (typeof clean.priority === "string") clean.priority = Number(clean.priority);
    return switchRuleIsSchedule(clean) && !String(clean.condition || "").trim()
      ? { ...clean, condition: `每天 ${clean.schedule.start}-${clean.schedule.end}` }
      : clean;
  });
}
