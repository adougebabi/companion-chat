import { useId, useState } from "react";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import { ChoiceSelect, FieldInput, Label, Textarea } from "../controls";
import TimeField from "./TimeField";
import { InlineFeedback } from "./Presentation";
import {
  SWITCH_KIND_SCENE, SWITCH_KIND_SCHEDULE, describeSwitchRule, formatSwitchDuration,
  isSwitchClock, newSwitchRule, setSwitchRuleKind, switchRuleIsSchedule,
  switchScheduleOverlaps, switchWindowDurationMinutes, switchWindowNearAllDay,
  validateSwitchRules,
} from "@/approved-ui/persona-switch-rules.mjs";

const select = { contentPosition: "popper", contentClassName: "creation-select-content" };

function PriorityStepper({ id, value, disabled, invalid, onChange }) {
  const raw = value === "" || value == null ? "" : String(value);
  const parsed = /^-?\d+$/.test(raw.trim()) ? Number(raw) : null;
  const step = (delta) => {
    const base = parsed ?? 0;
    const next = Math.max(-99, Math.min(99, base + delta));
    onChange(next);
  };
  return (
    <div className="persona-switch-priority">
      <Button type="button" variant="outline" size="sm" aria-label="降低优先级" disabled={disabled || (parsed !== null && parsed <= -99)} onClick={() => step(-1)}>−</Button>
      <FieldInput
        id={id}
        type="text"
        inputMode="numeric"
        aria-label="优先级"
        aria-invalid={invalid || undefined}
        value={raw}
        disabled={disabled}
        onChange={(event) => {
          const text = event.target.value.trim();
          if (text === "" || text === "-") { onChange(text); return; }
          if (/^-?\d+$/.test(text)) { onChange(Number(text)); return; }
          onChange(text);
        }}
      />
      <Button type="button" variant="outline" size="sm" aria-label="提高优先级" disabled={disabled || (parsed !== null && parsed >= 99)} onClick={() => step(1)}>+</Button>
    </div>
  );
}

function RuleEditor({ rule, index, profiles, disabled, problems, overlapWarning, onChange, onRemove }) {
  const id = useId(), schedule = switchRuleIsSchedule(rule);
  const set = (patch) => onChange({ ...rule, ...patch });
  const fieldError = (field) => problems.find((p) => p.index === index && p.field === field)?.message;
  const start = rule.schedule?.start || "", end = rule.schedule?.end || "";
  const overnight = schedule && isSwitchClock(start) && isSwitchClock(end) && end < start;
  const durationMins = schedule ? switchWindowDurationMinutes(start, end) : 0;
  const nearAllDay = schedule && switchWindowNearAllDay(start, end);

  return <fieldset className="persona-switch-rule" aria-label={`切换规则 ${index + 1}`}>
    <div className="persona-switch-rule-head">
      <strong>{describeSwitchRule(rule, profiles)}</strong>
      <Button type="button" variant="ghost" size="sm" className="persona-switch-delete text-destructive hover:text-destructive" aria-label={`删除第 ${index + 1} 条规则`} disabled={disabled} onClick={onRemove}>删除</Button>
    </div>
    <div className="persona-switch-rule-grid">
      <Label htmlFor={`${id}-kind`}>切换方式
        <ChoiceSelect id={`${id}-kind`} aria-label="切换方式" value={schedule ? SWITCH_KIND_SCHEDULE : SWITCH_KIND_SCENE} disabled={disabled} {...select}
          onChange={(event) => onChange(setSwitchRuleKind(rule, event.target.value))}>
          <option value={SWITCH_KIND_SCHEDULE}>定时切换（按时段）</option>
          <option value={SWITCH_KIND_SCENE}>场景切换（智能判断）</option>
        </ChoiceSelect>
      </Label>
      <Label htmlFor={`${id}-target`}>切换到
        <ChoiceSelect id={`${id}-target`} aria-label="切换到的人格" aria-invalid={!!fieldError("target_profile_id") || undefined} value={rule.target_profile_id || ""} disabled={disabled} {...select}
          onChange={(event) => set({ target_profile_id: event.target.value })}>
          {!profiles.some((profile) => profile.id === rule.target_profile_id) && <option value={rule.target_profile_id || ""}>{rule.target_profile_id ? `未登记的人格（${rule.target_profile_id}）` : "请选择"}</option>}
          {profiles.map((profile) => <option key={profile.id} value={profile.id}>{profile.name}</option>)}
        </ChoiceSelect>
        {fieldError("target_profile_id") && <small className="text-destructive">{fieldError("target_profile_id")}</small>}
      </Label>
      {schedule && <>
        <Label htmlFor={`${id}-start`}>开始时间
          <TimeField id={`${id}-start`} aria-label="开始时间" aria-invalid={!!fieldError("start") || undefined} value={start} disabled={disabled}
            onChange={(event) => set({ schedule: { ...rule.schedule, start: event.target.value } })}/>
          {fieldError("start") && <small className="text-destructive">{fieldError("start")}</small>}
        </Label>
        <Label htmlFor={`${id}-end`}>结束时间
          <TimeField id={`${id}-end`} aria-label="结束时间" aria-invalid={!!fieldError("end") || undefined} value={end} nextDay={overnight} disabled={disabled}
            onChange={(event) => set({ schedule: { ...rule.schedule, end: event.target.value } })}/>
          {fieldError("end") && <small className="text-destructive">{fieldError("end")}</small>}
        </Label>
      </>}
      <Label htmlFor={`${id}-source`}>仅在这个人格时生效
        <ChoiceSelect id={`${id}-source`} aria-label="来源人格" aria-invalid={!!fieldError("source_profile_id") || undefined} value={rule.source_profile_id || ""} disabled={disabled} {...select}
          onChange={(event) => {
            const next = { ...rule, source_profile_id: event.target.value };
            if (!next.source_profile_id) delete next.source_profile_id;
            onChange(next);
          }}>
          <option value="">任何人格</option>
          {profiles.map((profile) => <option key={profile.id} value={profile.id}>{profile.name}</option>)}
        </ChoiceSelect>
        {fieldError("source_profile_id") && <small className="text-destructive">{fieldError("source_profile_id")}</small>}
      </Label>
      {!schedule && <Label htmlFor={`${id}-priority`}>优先级（-99 到 99）
        <PriorityStepper id={`${id}-priority`} value={rule.priority ?? 0} disabled={disabled} invalid={!!fieldError("priority")}
          onChange={(priority) => set({ priority })}/>
        <small className="muted">多条场景规则同时命中时，数字越大越优先。</small>
        {fieldError("priority") && <small className="text-destructive">{fieldError("priority")}</small>}
      </Label>}
      <div className="persona-switch-enabled-row">
        <Label htmlFor={`${id}-enabled`}>启用此规则</Label>
        <Switch id={`${id}-enabled`} aria-label="是否启用" checked={rule.enabled !== false} disabled={disabled}
          onCheckedChange={(enabled) => set({ enabled })}/>
      </div>
    </div>
    {schedule && durationMins > 0 && <small className="muted">按角色所在时区生效 · 持续 {formatSwitchDuration(durationMins)}{overnight ? "（跨夜至次日）" : ""}</small>}
    {nearAllDay && <InlineFeedback kind="warning">该跨夜时段持续 {formatSwitchDuration(durationMins)}，几乎覆盖全天；若本意是白天时段，请核对开始与结束时间。</InlineFeedback>}
    {overlapWarning && <InlineFeedback kind="warning">{overlapWarning}</InlineFeedback>}
    <Label htmlFor={`${id}-condition`}>{schedule ? "说明（可选）" : "触发条件"}
      <Textarea id={`${id}-condition`} aria-label={schedule ? "说明" : "触发条件"} aria-invalid={!!fieldError("condition") || undefined} rows={2} value={rule.condition || ""} disabled={disabled}
        placeholder={schedule ? "例如：夜里由夜晚人格陪伴" : "例如：去商场、聊天变得暧昧"}
        onChange={(event) => set({ condition: event.target.value })}/>
      {fieldError("condition") && <small className="text-destructive">{fieldError("condition")}</small>}
    </Label>
  </fieldset>;
}

/**
 * Editor for personality_system.switching.rules. Clock rules carry a schedule
 * window Core evaluates; scene rules carry a condition System One judges.
 * Problems are shown inline; callers block saving while any remain.
 */
export default function PersonaSwitchRulesEditor({ rules, profiles, disabled = false, onChange }) {
  const [lastRemoved, setLastRemoved] = useState(null);
  const problems = validateSwitchRules(rules, profiles);
  const overlaps = switchScheduleOverlaps(rules);
  const update = (index, rule) => onChange(rules.map((item, at) => at === index ? rule : item));
  const remove = (index) => {
    setLastRemoved({ index, rule: rules[index] });
    onChange(rules.filter((_, at) => at !== index));
  };
  const restoreRemoved = () => {
    if (!lastRemoved) return;
    const next = [...rules];
    next.splice(Math.min(lastRemoved.index, next.length), 0, lastRemoved.rule);
    setLastRemoved(null);
    onChange(next);
  };
  const singleProfile = profiles.length < 2;

  return <div className="persona-switch-rules">
    {!profiles.length && <p className="muted">先在人格档案里登记人格，才能选择切换目标。</p>}
    {profiles.length === 1 && <p className="muted">当前只有 1 个人格，需先在人格档案中添加第 2 个人格后才能配置切换规则。</p>}
    {lastRemoved && <div className="persona-switch-undo" role="status">
      <span>已从草稿移除 1 条规则。</span>
      <Button type="button" variant="outline" size="sm" disabled={disabled} onClick={restoreRemoved}>撤销删除</Button>
    </div>}
    {rules.map((rule, index) => <RuleEditor key={rule.id || index} rule={rule} index={index} profiles={profiles} disabled={disabled}
      problems={problems} overlapWarning={overlaps.get(index)}
      onChange={(next) => update(index, next)} onRemove={() => remove(index)}/>)}
    {!rules.length && <p className="muted">还没有切换规则。</p>}
    {problems.length > 0 && <InlineFeedback role="alert">{problems.map((problem) => <div key={problem.message}>{problem.message}</div>)}</InlineFeedback>}
    <div className="creation-action-row persona-switch-add-row">
      <Button type="button" variant="outline" disabled={disabled || singleProfile} onClick={() => onChange([...rules, newSwitchRule(SWITCH_KIND_SCHEDULE, rules, profiles)])}>添加定时切换</Button>
      <Button type="button" variant="outline" disabled={disabled || singleProfile} onClick={() => onChange([...rules, newSwitchRule(SWITCH_KIND_SCENE, rules, profiles)])}>添加场景切换</Button>
    </div>
  </div>;
}

/** Read-only list of readable rule lines. */
export function PersonaSwitchRulesSummary({ rules, profiles }) {
  if (!rules.length) return <span className="muted">尚未设置切换规则</span>;
  return <ul className="persona-switch-summary">{rules.map((rule, index) => <li key={rule.id || index}>{describeSwitchRule(rule, profiles)}</li>)}</ul>;
}
