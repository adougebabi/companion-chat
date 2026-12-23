import { semanticLabel } from '@/v3/proto/components/semantic-fields.js';
import { enumLabel } from '@/lib/fluctlight-display.ts';
import {relationMetrics, relationshipRoleLabel} from '@/approved-ui/people-presentation.mjs';
import {createContext, useContext} from 'react';
import {PersonaSwitchRulesSummary} from './PersonaSwitchRulesEditor';
import {switchProfilesOf, switchRulesOf} from '@/approved-ui/persona-switch-rules.mjs';
import {wardrobeCategoryLabel, wardrobeSlotLabel, wardrobeOwnershipOptions, wardrobeAvailabilityOptions} from '@/lib/wardrobe-form.ts';

const labels = {
  eyes: '眼睛 / 瞳色', family: '家庭背景', family_ties: '家庭关系', family_background: '家庭背景',
  social_circle: '社交圈', daily_routine: '日常作息', sleep_schedule: '作息时间', diet: '饮食习惯',
  speech_style: '说话风格', values: '价值观', secrets: '隐藏心事', quirks: '小习惯',
  appearance_details: '外貌细节', lifestyle: '生活方式', relationships: '人际关系',
  milestones: '重要经历', cultural_background: '文化背景', living_environment: '居住环境',
  hair: '发型', hair_style: '发型', body_type: '体态',
  physical_features: '外貌特征', style_preferences: '风格偏好', education: '教育经历', occupation: '职业',
  background: '背景经历', hobbies: '爱好',
  category: '分类', slot: '穿着部位', ownership: '归属', available: '是否可用', currently_worn: '是否正在穿着',
  id: '人格标识', name: '名称', identity: '身份', personality: '性格',
  behavioral_policy: '表达与相处', voice: '声音与说话方式', fears: '担忧', desires: '愿望',
  core_relationship: '人格间关系', core_conflict: '核心分歧',
  target_actor_id: '关系对象', role: '关系', metrics: '初始指标',
  summary: '关系摘要', emotional_association: '情感联想',
  familiarity: '熟悉程度', trust: '信任', affection: '好感',
  custom: '自定义扩展', extra: '补充设定', metadata: '补充信息', scope: '适用范围',
  importance: '重要度', urgency: '紧迫度', action: '意图', confidence: '把握程度',
  goal_index: '关联目标', profile_id: '人格视角', description: '说明',
  style: '风格', preferred_style: '偏好风格', fit: '版型', colors: '偏好颜色',
  color_palette: '配色', materials: '偏好材质', clothing: '服装偏好',
  food: '饮食偏好', foods: '饮食偏好', food_preferences: '饮食偏好',
  taste: '口味', flavor: '口味', drink: '饮品偏好', drinks: '饮品偏好',
  music: '音乐偏好', music_genres: '音乐类型', genre: '类型', genres: '偏好类型',
  media_preferences: '媒体偏好',
  movies: '电影偏好', books: '阅读偏好', topics: '话题偏好',
  frequency: '频率', recurrence: '重复周期', cadence: '重复周期', schedule: '时间安排',
  time: '时间', day: '日期', days: '日期', weekday: '星期', duration: '持续时间',
  relationship: '关系说明', relationship_type: '关系类型', type: '类型',
  addressing: '相互称呼', preferred: '偏好称呼', self_reference: '自称',
  mode: '人格模式', profiles: '人格档案', active_profile_id: '当前人格',
  switching: '切换规则', rules: '规则', policy: '采用方式',
  influence: '人格间的影响', edges: '影响关系', conflict_resolution: '分歧处理',
  forced_activation: '特别激活条件', takeover_rules: '接管规则',
  condition: '触发条件', source_profile_id: '来源人格', target_profile_id: '目标人格',
  enabled: '是否启用', shared_memory: '共享记忆', extensions: '扩展资料',
  extra_detail: '其他细节', extra_note: '其他说明', extension_count: '扩展资料数量',
  custom_metric: '自定义指标', unknown_goal: '其他目标设定', custom_intention: '其他意图设定',
  keep: '保留方式', hometown: '家乡', hometown_vibe: '家乡氛围', vibe: '氛围', tone: '基调',
  notes: '补充说明', note: '说明', value: '内容', label: '名称', items: '条目',
  details: '细节', tags: '标签', preferences: '偏好', habits: '习惯',
  constraints: '约束', traits: '特质', memories: '记忆', goals: '目标',
  strategy: '处理方式', priority: '优先顺序', dominant_profile_id: '主导人格', tie_breaker: '僵持时的处理',
  default_profile_id: '默认人格', cooldown_seconds: '冷却时间（秒）', from_profile_id: '影响来自',
  to_profile_id: '影响对象', strength: '影响强度', direction: '影响方式', fusion_progress: '融合进度',
  initial_state: '初始状态', states: '状态', transitions: '状态变化', evidence_refs: '依据',
};
// "favorite_season" -> "favorite season": the field's own name tells unknown
// extensions apart, while the 其他设定 prefix still marks them as unrecognised.
const humanizeKey = key => String(key).replace(/[_\-.]+/g, ' ').replace(/([a-z])([A-Z])/g, '$1 $2').trim().toLowerCase();
export function creationPreviewLabel(key, index = 0) {
  const normalized = String(key).trim().replace(/[\s\-.]+/g, '_').toLowerCase();
  const label = Object.hasOwn(labels,key) ? labels[key] : Object.hasOwn(labels,normalized) ? labels[normalized] : semanticLabel(key);
  // Unknown extensions have no reliable translation. Keep them individually
  // addressable without exposing raw English keys to the user.
  if (typeof label === 'string' && label !== '自定义字段') return label;
  if (/[\u3400-\u9fff]/u.test(key)) return String(key);
  return `其他设定 · 补充扩展项 ${index + 1}`;
}
export function creationPreviewLabeler() {
  let unknownIndex = 0;
  return (key) => {
    const resolved = creationPreviewLabel(key, unknownIndex);
    if (resolved.startsWith('其他设定 · 补充扩展项 ')) unknownIndex += 1;
    return resolved;
  };
}
export const hasCreationPreviewValue = value => value != null && value !== '' &&
  (Array.isArray(value) ? value.some(hasCreationPreviewValue) :
    typeof value !== 'object' || Object.values(value).some(hasCreationPreviewValue));
const order = {
  appearance: ['description', 'hair', 'eyes', 'body_type'],
  initial_relationships: ['target_actor_id', 'role', 'metrics', 'summary', 'emotional_association'],
};

/** A reading projection only. Editors always receive the untouched source value. */
const SwitchProfiles = createContext([]);

export default function CreationPreviewValue({value, field = '', parentField = '', compact = false}) {
  const profiles = useContext(SwitchProfiles);
  if (field === 'personality_system' && value && typeof value === 'object' && !Array.isArray(value) && Array.isArray(value.profiles))
    return <SwitchProfiles.Provider value={switchProfilesOf(value)}><CreationPreviewValue value={value} field="personality_system_body" compact={compact}/></SwitchProfiles.Provider>;
  if (field === 'switching' && value && typeof value === 'object')
    return <PersonaSwitchRulesSummary rules={switchRulesOf({switching: value})} profiles={profiles}/>;
  if (value == null || value === '') return <span className="muted">尚未记录</span>;
  if (Array.isArray(value)) {
    const items = compact ? value.filter(hasCreationPreviewValue) : value;
    return items.length ? <div className="creation-preview-records">{items.map((item, index) => <div key={index}><CreationPreviewValue value={item} field={field} parentField={parentField} compact={compact}/></div>)}</div> : <span className="muted">尚未记录</span>;
  }
  if (typeof value === 'object') {
    const priority = Object.hasOwn(order,field) ? order[field] : [];
    const metrics = field === 'metrics' ? new Map(relationMetrics({metrics:value}).map(row => [row.key,row])) : new Map();
    const entries = Object.entries(value).filter(([, item]) => !compact || hasCreationPreviewValue(item)).sort(([a], [b]) => {
      const rank = key => priority.includes(key) ? priority.indexOf(key) : priority.length;
      return rank(a) - rank(b);
    });
    const labelFor = creationPreviewLabeler();
    return entries.length ? <dl className="creation-preview-facts">{entries.map(([key, item]) => <div key={key}>
      <dt>{field === 'role' && key === 'label' ? '关系称呼' : metrics.get(key)?.label || labelFor(key)}</dt>
      <dd>{key === 'target_actor_id' && (['owner', 'actor_user'].includes(item) || /^human[-_]/i.test(String(item))) ? '你' : metrics.has(key)
        ? new Intl.NumberFormat('zh-CN', {style:'percent', maximumFractionDigits:2}).format(item)
        : <CreationPreviewValue value={item} field={key} parentField={field} compact={compact}/>}</dd>
    </div>)}</dl> : <span className="muted">尚未记录</span>;
  }
  if (typeof value === 'boolean') return <span>{value ? '是' : '否'}</span>;
  if (['role', 'relationship_type'].includes(field) || field === 'label' && parentField === 'role' || field === 'type' && ['friend','family','colleague','partner','acquaintance','stranger'].includes(value)) return <span>{relationshipRoleLabel(value)}</span>;
  const profileRef = ['active_profile_id','profile_id','source_profile_id','target_profile_id','dominant_profile_id','default_profile_id','from_profile_id','to_profile_id'].includes(field) || field === 'priority' && parentField === 'conflict_resolution';
  const profile = profileRef && typeof value === 'string' ? profiles.find(item => item.id === value) : null;
  if (profile) return <span>{profile.name}</span>;
  if ((profileRef || field === 'id') && value === 'default') return <span>默认人格</span>;
  if (['frequency','recurrence','cadence'].includes(field)) {
    const frequencies = {daily:'每天',weekly:'每周',monthly:'每月',yearly:'每年',weekdays:'工作日',weekends:'周末',occasionally:'偶尔',rarely:'很少',often:'经常',never:'从不',always:'总是',default:'默认频率'};
    if (Object.hasOwn(frequencies,value)) return <span>{frequencies[value]}</span>;
  }
  if (field === 'category') {const categories={upper:'上装',lower:'下装',full:'连身服装'},label=Object.hasOwn(categories,value)?categories[value]:wardrobeCategoryLabel(value);return <span>{typeof label==='string'?label:String(value)}</span>;}
  if (['slot','clothing_type'].includes(field)) return <span>{wardrobeSlotLabel(value)}</span>;
  const choices = field === 'ownership' ? wardrobeOwnershipOptions : field === 'availability' ? wardrobeAvailabilityOptions : [];
  const choice = choices.find(item => item.value === value);
  if (choice) return <span>{choice.label}</span>;
  const aliases = {single:'单一人格',multiple:'多重人格',general:'通用（长期有效）',personal:'仅自己',relationship:'特定关系',black:'黑色',brown:'棕色',blonde:'金色',long:'长发',shoulder_length:'齐肩',short_hair:'短发',spring:'春',summer:'夏',autumn:'秋',winter:'冬',gentle:'温和',direct:'直接',natural:'自然'};
  if (Object.hasOwn(aliases,value)) return <span>{aliases[value]}</span>;
  const translated = enumLabel(value);
  return <span>{typeof translated !== 'string' || translated === '未分类' ? String(value) : translated}</span>;
}
