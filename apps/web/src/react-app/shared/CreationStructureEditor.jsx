import { createContext, useContext, useId, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Slider } from "@/components/ui/slider";
import { ChoiceSelect, Disclosure, FieldInput, Label, Textarea } from "../controls";
import { wardrobeCategories, wardrobeSlots, wardrobeOwnershipOptions, wardrobeCategoryLabel, wardrobeSlotLabel } from "@/lib/wardrobe-form";
import { creationPreviewLabel, creationPreviewLabeler } from "./CreationPreviewValue";
import CreationScaleHint, { CreationScaleEnds, creationScaleHints } from "./CreationScaleHint";
import PersonaSwitchRulesEditor from "./PersonaSwitchRulesEditor";
import { switchProfilesOf, switchRulesOf, withSwitchRules } from "@/approved-ui/persona-switch-rules.mjs";

// Declared profiles of the personality_system being edited, so the switching
// editor and other persona references can offer them as choices. null outside
// a personality_system editor.
const SwitchProfiles = createContext(null);

// Suggested fields are added only after the user explicitly chooses one.
// Existing keys, including unknown extensions, always stay in the draft.
const suggestions = {
  appearance: [["description", ""], ["hair_style", ""], ["eyes", ""], ["body_type", ""], ["physical_features", {}], ["style_preferences", {}]],
  social_background: [["family", ""], ["education", ""], ["occupation", ""], ["background", ""]],
  preferences: [["food", ""], ["drinks", ""], ["music", ""], ["books", ""], ["movies", ""], ["hobbies", ""]],
  media_preferences: [["music", ""], ["books", ""], ["movies", ""], ["topics", ""]],
  initial_relationships: [["target_actor_id", ""], ["role", ""], ["summary", ""], ["metrics", {}], ["emotional_association", ""]],
  relationship_seeds: [["target_actor_id", "actor_user"], ["type", ""], ["relationship", ""], ["description", ""]],
  initial_goals: [["description", ""], ["importance", 0.5], ["urgency", 0.5], ["scope", ""]],
  initial_intentions: [["action", ""], ["confidence", 0.5], ["goal_index", 0]],
  wardrobe_items: [["description", ""], ["category", ""], ["slot", ""], ["ownership", "unknown"], ["available", true], ["currently_worn", false]],
  personality_system: [["active_profile_id", ""], ["profiles", []], ["switching", { rules: [] }], ["conflict_resolution", {}], ["influence", {}], ["core_relationship", ""], ["core_conflict", ""], ["takeover_rules", []]],
  conflict_resolution: [["strategy", ""], ["dominant_profile_id", ""], ["priority", []], ["tie_breaker", ""]],
  profiles: [["id", ""], ["name", ""], ["identity", {}], ["personality", {}], ["behavioral_policy", {}], ["voice", {}], ["fears", []], ["desires", []]],
  metrics: [["familiarity", 0.5], ["trust", 0.5], ["affection", 0.5]],
};
// Fields whose string value names a declared persona profile. They are chosen
// from the profiles being edited instead of typed as raw identifiers.
const profileRefFields = new Set(["active_profile_id", "default_profile_id", "dominant_profile_id", "source_profile_id",
  "target_profile_id", "from_profile_id", "to_profile_id", "profile_id"]);
const profileRefHints = {
  active_profile_id: "初始化后先以这个人格出现。",
  dominant_profile_id: "人格意见不一致时，优先听从这个人格。",
  default_profile_id: "没有切换规则生效时使用的人格。",
};
// Display order only; the saved object keeps its original key order.
const displayOrder = {
  personality_system: ["mode", "active_profile_id", "profiles", "switching", "conflict_resolution", "influence", "core_relationship", "core_conflict"],
  profiles: ["name", "id"],
  conflict_resolution: ["strategy", "dominant_profile_id", "priority", "tie_breaker"],
};
const ordered = (field, entries) => {
  const order = displayOrder[field] || [], rank = (key) => order.includes(key) ? order.indexOf(key) : order.length;
  return entries.map((entry, index) => [entry, index]).sort(([[a], i], [[b], j]) => rank(a) - rank(b) || i - j).map(([entry]) => entry);
};
const isEmptyValue = (value) => value == null || value === "" || (Array.isArray(value) ? !value.length : typeof value === "object" && !Object.keys(value).length);
const uniqueProfileId = (items) => {
  const used = new Set(items.map((item) => item?.id));
  for (let n = items.length + 1; ; n++) if (!used.has(`profile_${n}`)) return `profile_${n}`;
};
const groupHints = {
  extensions: "放置上面没有覆盖的设定，例如口头禅来源、特别的纪念日。",
};
const labelFor = (field, index = 0) => creationPreviewLabel(field, index);
const clone = (value) => JSON.parse(JSON.stringify(value));
const listTemplates = {
  wardrobe_items: ["衣物", { category: "", slot: "", description: "", ownership: "unknown", available: true, currently_worn: false }],
  initial_relationships: ["与你的关系", { target_actor_id: "actor_user", role: "", summary: "" }],
  initial_goals: ["目标", { description: "" }],
  initial_intentions: ["意图", { action: "" }],
  relationship_seeds: ["与你的关系线索", { target_actor_id: "actor_user", relationship: "" }],
  recurring_commitments: ["约定", { description: "" }],
  profiles: ["人格档案", { id: "", name: "" }, (items) => ({ id: uniqueProfileId(items), name: "" })],
  life_habits: ["习惯", ""],
  character_constraints: ["边界", ""],
};

function ObjectFields({ value, field, label, groupLabel, disabled, onChange, omitFields }) {
  const [adding, setAdding] = useState(false), [extraKey, setExtraKey] = useState("");
  const entries = ordered(field, Object.entries(value).filter(([key]) => !omitFields?.has(key))), available = (suggestions[field] || []).filter(([key]) => !Object.hasOwn(value, key) && !omitFields?.has(key));
  const key = extraKey.trim(), duplicate = !!key && Object.hasOwn(value, key);
  const addKey = () => {
    if (!key || duplicate) return;
    onChange({ ...value, [key]: "" });
    setExtraKey("");
    setAdding(false);
  };
  const contextLabel = /^第\s*\d+\s*项$/.test(String(label || "").trim())
    ? (groupLabel || labelFor(field))
    : label;
  const addLabel = contextLabel && !contextLabel.startsWith("其他设定")
    ? `补充「${contextLabel}」字段`
    : "补充自定义内容";
  const fieldLabelFor = creationPreviewLabeler();
  return <div className="creation-structure-fields">
    {entries.map(([key, item]) => <ValueEditor key={key} value={item} field={key} parentField={field}
      label={fieldLabelFor(key)} disabled={disabled} onChange={(next) => onChange({ ...value, [key]: next })}/>)}
    {!entries.length && <div className="creation-structure-empty">
      <strong>这一组还没有内容</strong>
      <span>{groupHints[field] ? `${groupHints[field]}` : ""}{available.length ? "可以从「补充常用字段」选一项，或" : "可以"}用「添加自定义字段」写下新的设定名称，再填写内容。</span>
    </div>}
    <div className="creation-structure-add" role="group" aria-label={addLabel}>
      {entries.length > 0 && <span className="creation-structure-add-title">{addLabel}</span>}
      {available.length > 0 && <ChoiceSelect aria-label="补充常用字段" contentPosition="popper" contentClassName="creation-select-content" value="" disabled={disabled} onChange={(event) => {
        const item = available.find(([key]) => key === event.target.value);
        if (item) onChange({ ...value, [item[0]]: clone(item[1]) });
      }}>
        <option value="">补充常用字段</option>
        {available.map(([key]) => <option key={key} value={key}>{labelFor(key)}</option>)}
      </ChoiceSelect>}
      {!adding ? <Button type="button" variant="outline" disabled={disabled} onClick={() => setAdding(true)}>添加自定义字段</Button>
        : <div className="creation-structure-custom">
          <Label>字段名称<FieldInput aria-label="自定义字段名称" value={extraKey} disabled={disabled} autoFocus
            placeholder="例如：喜欢的季节" onChange={(event) => setExtraKey(event.target.value)}
            onKeyDown={(event) => { if (event.key === "Enter") { event.preventDefault(); addKey(); } }}/></Label>
          <Button type="button" variant="outline" disabled={disabled || !key || duplicate} onClick={addKey}>添加字段</Button>
          <Button type="button" variant="ghost" onClick={() => { setAdding(false); setExtraKey(""); }}>取消</Button>
          <small className="muted">{duplicate ? "已有同名字段，请换一个名称。" : "用中文写下设定名称，添加后在上方填写内容。"}</small>
        </div>}
    </div>
  </div>;
}

function ArrayFields({ value, field, disabled, onChange }) {
  const rows = useRef({ keys: value.map((_, index) => index), next: value.length });
  while (rows.current.keys.length < value.length) rows.current.keys.push(rows.current.next++);
  const add = (item) => { rows.current.keys.push(rows.current.next++); onChange([...value, clone(item)]); };
  const template = listTemplates[field];
  const itemTitle = (item, index) => {
    const name = item && typeof item === "object" && typeof item.name === "string" && item.name.trim();
    return `${template ? template[0] : "第"} ${template ? index + 1 : `${index + 1} 项`}${name ? ` · ${name}` : ""}`;
  };
  return <div className="creation-structure-list">
    {value.map((item, index) => <fieldset className="creation-structure-item" key={rows.current.keys[index]}>
      <legend>{itemTitle(item, index)}</legend>
      <ValueEditor value={item} field={field} label={`第 ${index + 1} 项`} groupLabel={template ? template[0] : labelFor(field)} disabled={disabled} root
        onChange={(next) => onChange(value.map((before, i) => i === index ? next : before))}/>
      <Button type="button" variant="ghost" disabled={disabled} aria-label={`移除第 ${index + 1} 项`} onClick={() => {
        rows.current.keys.splice(index, 1); onChange(value.filter((_, i) => i !== index));
      }}>移除此项</Button>
    </fieldset>)}
    {!value.length && <div className="creation-structure-empty">
      <strong>还没有内容</strong>
      <span>{template ? `点击下方「添加${template[0]}」新增一项。` : "可以添加一段文字，或添加一组带字段的内容。"}</span>
    </div>}
    {template ? <Button type="button" variant="outline" className="creation-structure-add-item" disabled={disabled}
      onClick={() => add(template[2] ? template[2](value) : template[1])}>添加{template[0]}</Button>
      : <div className="creation-structure-add">
        <Button type="button" variant="outline" disabled={disabled} onClick={() => add("")}>添加文字</Button>
        <Button type="button" variant="outline" disabled={disabled} onClick={() => add({})}>添加一组内容</Button>
        {value.some((item) => typeof item === "number") && <Button type="button" variant="outline" disabled={disabled} onClick={() => add(0)}>添加数值</Button>}
        {value.some((item) => typeof item === "boolean") && <Button type="button" variant="outline" disabled={disabled} onClick={() => add(false)}>添加是 / 否</Button>}
      </div>}
  </div>;
}

function GroupTitle({ label, count, empty }) {
  return <>
    <span className="creation-structure-group-title">{label}</span>
    {count != null ? <small className="creation-structure-badge">{count ? `${count} 项` : "未填写"}</small>
      : empty && <small className="creation-structure-badge">未填写</small>}
  </>;
}

const profileOptionLabel = (profile) => profile.name !== profile.id ? profile.name : `未命名人格（标识 ${profile.id}）`;

function ProfileChoice({ id, label, value, profiles, disabled, onChange, hint, allowEmpty = true }) {
  const known = profiles.some((profile) => profile.id === value);
  return <div className="creation-structure-field"><Label htmlFor={id}>{label}</Label>
    <ChoiceSelect id={id} aria-label={label} value={value} disabled={disabled} contentPosition="popper" contentClassName="creation-select-content"
      onChange={(event) => onChange(event.target.value)}>
      {(allowEmpty || !value) && <option value="">{value ? "不指定" : "请选择人格"}</option>}
      {profiles.map((profile) => <option key={profile.id} value={profile.id}>{profileOptionLabel(profile)}</option>)}
      {value && !known && <option value={value}>未登记的人格（标识 {value}）</option>}
    </ChoiceSelect>
    {!profiles.length ? <small className="muted">先在「人格档案」里添加人格并填写名称，这里就能直接选择。</small>
      : value && !known ? <small className="muted">这个标识没有对应的人格档案，请改选已登记的人格。</small>
        : hint && <small className="muted">{hint}</small>}
  </div>;
}

function ProfileOrder({ value, profiles, disabled, onChange }) {
  const name = (item) => { const profile = profiles.find((p) => p.id === item); return profile ? profileOptionLabel(profile) : `未登记的人格（标识 ${item || "空"}）`; };
  const move = (from, to) => { const next = [...value]; next.splice(to, 0, ...next.splice(from, 1)); onChange(next); };
  const unused = profiles.filter((profile) => !value.includes(profile.id));
  return <div className="creation-structure-list">
    <small className="muted">人格意见不一致时，排在前面的人格优先。</small>
    {value.length ? <ol className="creation-structure-order">{value.map((item, index) => <li key={`${item}-${index}`}>
      <span>{name(item)}</span>
      <div className="creation-structure-order-actions">
        <Button type="button" variant="ghost" size="sm" disabled={disabled || index === 0} aria-label={`上移${name(item)}`} onClick={() => move(index, index - 1)}>上移</Button>
        <Button type="button" variant="ghost" size="sm" disabled={disabled || index === value.length - 1} aria-label={`下移${name(item)}`} onClick={() => move(index, index + 1)}>下移</Button>
        <Button type="button" variant="ghost" size="sm" disabled={disabled} aria-label={`移除${name(item)}`} onClick={() => onChange(value.filter((_, at) => at !== index))}>移除</Button>
      </div>
    </li>)}</ol> : <div className="creation-structure-empty"><strong>还没有排序</strong><span>从下方选择人格加入顺序。</span></div>}
    {unused.length > 0 && <ChoiceSelect aria-label="加入优先顺序" value="" disabled={disabled} contentPosition="popper" contentClassName="creation-select-content"
      onChange={(event) => { if (event.target.value) onChange([...value, event.target.value]); }}>
      <option value="">加入人格…</option>
      {unused.map((profile) => <option key={profile.id} value={profile.id}>{profileOptionLabel(profile)}</option>)}
    </ChoiceSelect>}
  </div>;
}

function ProfileIdField({ id, value, disabled, onChange }) {
  const [editing, setEditing] = useState(!value);
  return <div className="creation-structure-field creation-structure-id">
    <Label htmlFor={id}>内部标识</Label>
    {editing ? <FieldInput id={id} aria-label="人格标识" value={value} disabled={disabled} placeholder="例如：night（英文或数字）"
      onChange={(event) => onChange(event.target.value)}/>
      : <div className="creation-structure-id-row"><code>{value}</code>
        <Button type="button" variant="ghost" size="sm" disabled={disabled} onClick={() => setEditing(true)}>修改标识</Button></div>}
    <small className="muted">切换规则和优先顺序用它指向这个人格，界面上显示的是名称；修改后需同步调整引用它的规则。</small>
  </div>;
}

function ValueEditor({ value, field, parentField, label, groupLabel, disabled, onChange, root = false, omitFields }) {
  const id = useId(), [customWardrobe, setCustomWardrobe] = useState(false), personaProfiles = useContext(SwitchProfiles);
  const inPersona = personaProfiles !== null, profiles = personaProfiles || [];
  if (parentField === "personality_system" && field === "switching" && (value == null || typeof value === "object"))
    return <Disclosure title={<GroupTitle label={label} count={switchRulesOf({ switching: value }).length}/>} open><PersonaSwitchRulesEditor rules={switchRulesOf({ switching: value })} profiles={profiles} disabled={disabled}
      onChange={(rules) => onChange(withSwitchRules(value, rules))}/></Disclosure>;
  if (inPersona && profileRefFields.has(field) && typeof value === "string")
    return <ProfileChoice id={id} label={label} value={value} profiles={profiles} disabled={disabled} onChange={onChange}
      hint={profileRefHints[field]} allowEmpty={field !== "active_profile_id" || !value}/>;
  if (inPersona && parentField === "conflict_resolution" && field === "priority" && Array.isArray(value) && value.every((item) => typeof item === "string"))
    return <Disclosure title={<GroupTitle label="优先顺序" count={value.length}/>} open>
      <ProfileOrder value={value} profiles={profiles} disabled={disabled} onChange={onChange}/></Disclosure>;
  if (inPersona && parentField === "profiles" && field === "id" && typeof value === "string")
    return <ProfileIdField id={id} value={value} disabled={disabled} onChange={onChange}/>;
  if (inPersona && parentField === "profiles" && field === "name" && typeof value === "string")
    return <div className="creation-structure-field"><Label htmlFor={id}>人格名称</Label>
      <FieldInput id={id} aria-label="人格名称" value={value} disabled={disabled} placeholder="例如：夜晚的她" onChange={(event) => onChange(event.target.value)}/>
      <small className="muted">选择当前人格、切换目标和优先顺序时显示这个名称。</small>
    </div>;
  if (value == null) return <div className="creation-structure-field"><Label htmlFor={id}>{label}</Label>
    <ChoiceSelect id={id} aria-label={`${label}的补充类型`} contentPosition="popper" contentClassName="creation-select-content" value="" disabled={disabled} onChange={(event) => {
      const choices = { text: "", number: 0, boolean: false, list: [], record: {} };
      if (Object.hasOwn(choices, event.target.value)) onChange(clone(choices[event.target.value]));
    }}><option value="">尚未填写</option><option value="text">补充文字</option><option value="number">补充数值</option>
      <option value="boolean">选择是或否</option><option value="list">补充列表</option><option value="record">补充一组内容</option></ChoiceSelect>
  </div>;
  if (Array.isArray(value)) {
    const content = <ArrayFields value={value} field={field} disabled={disabled} onChange={onChange}/>;
    return root ? content : <Disclosure title={<GroupTitle label={label} count={value.length}/>} open>{content}</Disclosure>;
  }
  if (typeof value === "object") {
    const content = <ObjectFields value={value} field={field} label={label} groupLabel={groupLabel} disabled={disabled} onChange={onChange} omitFields={omitFields}/>;
    return root ? content : <Disclosure title={<GroupTitle label={label} empty={isEmptyValue(value)}/>} open>{content}</Disclosure>;
  }
  if (typeof value === "boolean") return <div className="creation-structure-field"><Label htmlFor={id}>{label}</Label>
    <ChoiceSelect id={id} aria-label={label} contentPosition="popper" contentClassName="creation-select-content" value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)}>
      <option value={true}>是</option><option value={false}>否</option>
    </ChoiceSelect></div>;
  if (["initial_relationships", "relationship_seeds"].includes(parentField) && field === "target_actor_id" && typeof value === "string") {
    const isUser = ["owner", "actor_user"].includes(value) || /^human[-_]/i.test(value);
    return <div className="creation-structure-field"><Label htmlFor={id}>关系对象</Label>
      <ChoiceSelect id={id} aria-label="关系对象" value={isUser ? value : value ? "__recorded_target" : ""} disabled={disabled} contentPosition="popper" contentClassName="creation-select-content"
        onChange={(event) => onChange(event.target.value === "__recorded_target" ? value : event.target.value)}>
        <option value={isUser ? value : "actor_user"}>你</option>
        {!isUser && <option value={value ? "__recorded_target" : ""}>{value ? "已记录对象" : "尚未填写"}</option>}
      </ChoiceSelect>
      <small className="muted">初始化时的关系对象为你。</small>
    </div>;
  }
  if (["initial_goals", "initial_intentions"].includes(parentField) && field === "scope" && typeof value === "string") {
    const options = [["general", "通用（长期有效）"], ["personal", "仅自己"], ["relationship", "特定关系"]];
    return <div className="creation-structure-field"><Label htmlFor={id}>{label}</Label>
      <ChoiceSelect id={id} aria-label={label} value={value} disabled={disabled} contentPosition="popper" contentClassName="creation-select-content"
        onChange={(event) => onChange(event.target.value)}>
        {!value && <option value="">请选择适用范围</option>}
        {options.map(([optValue, optLabel]) => <option key={optValue} value={optValue}>{optLabel}</option>)}
        {value && !options.some(([optValue]) => optValue === value) && <option value={value}>{creationPreviewLabel(value)}</option>}
      </ChoiceSelect>
    </div>;
  }
  if (parentField === "personality_system" && field === "mode" && typeof value === "string") return <div className="creation-structure-field">
    <Label htmlFor={id}>{label}</Label><ChoiceSelect id={id} aria-label={label} value={value} disabled={disabled}
      contentPosition="popper" contentClassName="creation-select-content" onChange={(event) => onChange(event.target.value)}>
      <option value="single">单一人格</option><option value="multiple">多重人格</option>
      {!["single", "multiple"].includes(value) && <option value={value}>{value || "尚未填写"}</option>}
    </ChoiceSelect>
  </div>;
  if (parentField === "wardrobe_items" && typeof value === "string" && ["category", "slot", "ownership"].includes(field)) {
    const options = field === "category" ? wardrobeCategories.filter((item) => item.kind === "wearable") :
      field === "slot" ? wardrobeSlots : wardrobeOwnershipOptions;
    const extraLabel = field === "category" ? ({ upper: "上装", lower: "下装", full: "连身服装" }[value] || wardrobeCategoryLabel(value)) :
      field === "slot" ? wardrobeSlotLabel(value) : value;
    return <div className="creation-structure-field"><Label htmlFor={id}>{label}</Label>
      <ChoiceSelect id={id} aria-label={label} value={customWardrobe ? "__custom_wardrobe" : value} disabled={disabled} contentPosition="popper" contentClassName="creation-select-content"
        onChange={(event) => {
          if (event.target.value === "__custom_wardrobe") setCustomWardrobe(true);
          else { setCustomWardrobe(false); onChange(event.target.value); }
        }}>
        <option value="">尚未填写</option>
        {options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
        {value && !options.some((option) => option.value === value) && <option value={value}>{extraLabel}</option>}
        <option value="__custom_wardrobe">自定义</option>
      </ChoiceSelect>
      {customWardrobe && <FieldInput aria-label={`自定义${label}`} value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)}/>}
    </div>;
  }
  if (typeof value === "number" && creationScaleHints[field] && value >= 0 && value <= 1) return <div className="creation-trait">
    <div><strong>{label} <CreationScaleHint field={field} label={label}/></strong><span>{value.toFixed(2)}</span></div>
    <Slider aria-label={label} min={0} max={1} step={0.01} value={[value]} disabled={disabled} onValueChange={([next]) => onChange(next)}/>
    <CreationScaleEnds field={field}/>
  </div>;
  return <div className="creation-structure-field"><Label htmlFor={id}>{label}</Label>
    {typeof value === "number" ? <FieldInput id={id} aria-label={label} type="number" step="any" value={value} disabled={disabled}
      onChange={(event) => onChange(event.target.value === "" ? null : Number(event.target.value))}/>
      : <Textarea id={id} aria-label={label} rows={2} value={String(value)} disabled={disabled}
        placeholder="可留空" onChange={(event) => onChange(event.target.value)}/>}
  </div>;
}

export default function CreationStructureEditor({ value, field, label, disabled, onChange, omitFields }) {
  return <SwitchProfiles.Provider value={field === "personality_system" ? switchProfilesOf(value) : null}>
    <div className="creation-structure-editor"><ValueEditor value={value} field={field} label={label || labelFor(field)}
      root disabled={disabled} onChange={onChange} omitFields={omitFields}/></div>
  </SwitchProfiles.Provider>;
}
