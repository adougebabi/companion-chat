import { useId } from "react";
import { Button } from "@/components/ui/button";
import { ChoiceSelect, FieldInput, Label, Textarea } from "../controls";
import { InlineFeedback } from "./Presentation";
import {
  SWITCH_KIND_SCENE, SWITCH_KIND_SCHEDULE, describeSwitchRule, newSwitchRule,
  setSwitchRuleKind, switchRuleIsSchedule, validateSwitchRules,
} from "@/approved-ui/persona-switch-rules.mjs";

const select = { contentPosition: "popper", contentClassName: "creation-select-content" };

function RuleEditor({ rule, index, profiles, disabled, onChange, onRemove }) {
  const id = useId(), schedule = switchRuleIsSchedule(rule);
  const set = (patch) => onChange({ ...rule, ...patch });
  return <fieldset className="persona-switch-rule" aria-label={`切换规则 ${index + 1}`}>
    <div className="persona-switch-rule-head">
      <strong>{describeSwitchRule(rule, profiles)}</strong>
      <Button type="button" variant="ghost" size="sm" disabled={disabled} onClick={onRemove}>删除</Button>
    </div>
    <div className="persona-switch-rule-grid">
      <Label htmlFor={`${id}-kind`}>切换方式
        <ChoiceSelect id={`${id}-kind`} aria-label="切换方式" value={schedule ? SWITCH_KIND_SCHEDULE : SWITCH_KIND_SCENE} disabled={disabled} {...select}
          onChange={(event) => onChange(setSwitchRuleKind(rule, event.target.value))}>
          <option value={SWITCH_KIND_SCHEDULE}>定时（按时间段自动切换）</option>
          <option value={SWITCH_KIND_SCENE}>场景 / 氛围（由 System One 判断）</option>
        </ChoiceSelect>
      </Label>
      {schedule && <>
        <Label htmlFor={`${id}-start`}>开始时间
          <FieldInput id={`${id}-start`} type="time" aria-label="开始时间" value={rule.schedule?.start || ""} disabled={disabled}
            onChange={(event) => set({ schedule: { ...rule.schedule, start: event.target.value } })}/>
        </Label>
        <Label htmlFor={`${id}-end`}>结束时间
          <FieldInput id={`${id}-end`} type="time" aria-label="结束时间" value={rule.schedule?.end || ""} disabled={disabled}
            onChange={(event) => set({ schedule: { ...rule.schedule, end: event.target.value } })}/>
        </Label>
      </>}
      <Label htmlFor={`${id}-target`}>切换到
        <ChoiceSelect id={`${id}-target`} aria-label="切换到的人格" value={rule.target_profile_id || ""} disabled={disabled} {...select}
          onChange={(event) => set({ target_profile_id: event.target.value })}>
          {!profiles.some((profile) => profile.id === rule.target_profile_id) && <option value={rule.target_profile_id || ""}>{rule.target_profile_id ? `未登记的人格（${rule.target_profile_id}）` : "请选择"}</option>}
          {profiles.map((profile) => <option key={profile.id} value={profile.id}>{profile.name}</option>)}
        </ChoiceSelect>
      </Label>
      <Label htmlFor={`${id}-source`}>仅在这个人格时生效
        <ChoiceSelect id={`${id}-source`} aria-label="来源人格" value={rule.source_profile_id || ""} disabled={disabled} {...select}
          onChange={(event) => {
            const next = { ...rule, source_profile_id: event.target.value };
            if (!next.source_profile_id) delete next.source_profile_id;
            onChange(next);
          }}>
          <option value="">任何人格</option>
          {profiles.map((profile) => <option key={profile.id} value={profile.id}>{profile.name}</option>)}
        </ChoiceSelect>
      </Label>
      <Label htmlFor={`${id}-priority`}>优先级
        <FieldInput id={`${id}-priority`} type="number" step="1" aria-label="优先级" value={rule.priority ?? 0} disabled={disabled}
          onChange={(event) => set({ priority: Number(event.target.value) || 0 })}/>
      </Label>
      <Label htmlFor={`${id}-enabled`}>是否启用
        <ChoiceSelect id={`${id}-enabled`} aria-label="是否启用" value={rule.enabled !== false} disabled={disabled} {...select}
          onChange={(event) => set({ enabled: event.target.value })}>
          <option value={true}>启用</option>
          <option value={false}>停用</option>
        </ChoiceSelect>
      </Label>
    </div>
    <Label htmlFor={`${id}-condition`}>{schedule ? "说明（可选）" : "触发条件"}
      <Textarea id={`${id}-condition`} aria-label={schedule ? "说明" : "触发条件"} rows={2} value={rule.condition || ""} disabled={disabled}
        placeholder={schedule ? "例如：夜里由夜晚人格陪伴" : "例如：去商场、聊天变得暧昧"}
        onChange={(event) => set({ condition: event.target.value })}/>
    </Label>
  </fieldset>;
}

/**
 * Editor for personality_system.switching.rules. Clock rules carry a schedule
 * window Core evaluates; scene rules carry a condition System One judges.
 * Problems are shown inline; callers block saving while any remain.
 */
export default function PersonaSwitchRulesEditor({ rules, profiles, disabled = false, onChange }) {
  const problems = validateSwitchRules(rules, profiles);
  const update = (index, rule) => onChange(rules.map((item, at) => at === index ? rule : item));
  return <div className="persona-switch-rules">
    {!profiles.length && <p className="muted">先在人格档案里登记人格，才能选择切换目标。</p>}
    {rules.map((rule, index) => <RuleEditor key={index} rule={rule} index={index} profiles={profiles} disabled={disabled}
      onChange={(next) => update(index, next)} onRemove={() => onChange(rules.filter((_, at) => at !== index))}/>)}
    {!rules.length && <p className="muted">还没有切换规则。</p>}
    {problems.length > 0 && <InlineFeedback role="alert">{problems.map((problem) => <div key={problem.message}>{problem.message}</div>)}</InlineFeedback>}
    <div className="creation-action-row">
      <Button type="button" variant="outline" disabled={disabled} onClick={() => onChange([...rules, newSwitchRule(SWITCH_KIND_SCHEDULE, rules, profiles)])}>添加定时切换</Button>
      <Button type="button" variant="outline" disabled={disabled} onClick={() => onChange([...rules, newSwitchRule(SWITCH_KIND_SCENE, rules, profiles)])}>添加场景切换</Button>
    </div>
  </div>;
}

/** Read-only list of readable rule lines. */
export function PersonaSwitchRulesSummary({ rules, profiles }) {
  if (!rules.length) return <span className="muted">尚未设置切换规则</span>;
  return <ul className="persona-switch-summary">{rules.map((rule, index) => <li key={rule.id || index}>{describeSwitchRule(rule, profiles)}</li>)}</ul>;
}
