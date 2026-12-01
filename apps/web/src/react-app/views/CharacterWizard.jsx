import {useIsMobile} from '../hooks/use-mobile';
import {DetailSheet, Feedback, ResponsiveTabsList} from '@/components/patterns';
import {creationDiagnostic} from '@/v3/creation-feedback.mjs';
import {timezoneLabel,timezoneOptions} from '@/v3/presentation-time.mjs';
import { useEffect,useId,useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowRight,
  BookOpen,
  Braces,
  Check,
  ChevronDown,
  ChevronRight,
  FilePlus2,
  Globe2,
  LayoutTemplate,
  LoaderCircle,
  Plus,
  RefreshCw,
  Search,
  ShieldCheck,
  Sparkles,
  Sprout,
  UserRound,
  WandSparkles,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Slider } from "@/components/ui/slider";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  Surface,
  FieldInput,
  Textarea,
  ChoiceSelect,
  Disclosure,
  Label,
  Badge,
} from "../controls";
import WorkspacePageHeader from "../shared/WorkspacePageHeader";
import WorkspaceDialog from "../shared/WorkspaceDialog";
import WorkspaceInfo from "../shared/WorkspaceInfo";
import { InlineFeedback } from "../shared/Presentation";
import LoadingState from "../shared/LoadingState";
import ProfileField from "../shared/ProfileField";
import PreparationSteps from "../shared/PreparationSteps";
import TaskRecordDialog from "../shared/TaskRecordDialog";
import SemanticTree from "../shared/SemanticTree";
import JsonDetails from "../shared/JsonDetails";
import CreationPreviewValue, {creationPreviewLabel, hasCreationPreviewValue} from "../shared/CreationPreviewValue";
import CreationStructureEditor from "../shared/CreationStructureEditor";
import CreationScaleHint, { CreationScaleEnds } from "../shared/CreationScaleHint";
import InitializationRecoveryNotice from "../shared/InitializationRecoveryNotice";
import Combobox from "../shared/Combobox";
import { WorldArt } from "../shared/WorkspaceArtwork";
import WorkspaceCharacterSketch from "../shared/WorkspaceCharacterSketch";
const steps = [
  ["生活世界", "故事从哪里开始", Globe2],
  ["认识角色", "选择一种认识的方式", Sparkles],
  ["资料预览", "把每个细节看清楚", UserRound],
  ["准备相遇", "让生活慢慢展开", WandSparkles],
];
const sources = [
  ["blank", "从空白开始", "名字之外，留给相处", FilePlus2],
  ["description", "一段描述", "用文字勾勒这个人", BookOpen],
  ["json", "导入 JSON", "带来已有的完整设定", Braces],
  ["template", "角色模板", "从发布的底稿出发", LayoutTemplate],
];
const sections = [
  ["identity", "身份与背景"],
  ["personality", "性格与表达"],
  ["life", "生活设定"],
  ["relationships", "人格与关系"],
  ["json", "完整设定"],
];
const identityOrder = ['name','nickname','gender','age','occupation','birthday','timezone','residence','birthplace','height_cm','blood_type','core_values','background_story','worldview','notes'];
const traits = {
  openness: "开放性",
  conscientiousness: "尽责性",
  extraversion: "外向性",
  agreeableness: "亲和性",
  neuroticism: "情绪敏感度",
  curiosity: "好奇心",
  independence: "独立性",
  patience: "耐心",
  empathy: "共情",
  assertiveness: "主见",
  humor: "幽默感",
  sociability: "社交倾向",
  risk_tolerance: "冒险倾向",
};
const lifeFields = {
  appearance: "外貌印象",
  social_background: "社会背景",
  preferences: "喜欢与不喜欢",
  life_habits: "生活习惯",
  recurring_commitments: "长期约定",
  character_constraints: "边界与约束",
  wardrobe_items: "初始衣物",
  relationship_seeds: "初始关系线索",
  media_preferences: "媒体偏好",
};
const copy = (v) => JSON.parse(JSON.stringify(v));
function download(value, name) {
  downloadText(JSON.stringify(value, null, 2), name);
}
function downloadText(text, name) {
  const url = URL.createObjectURL(
      new Blob([text], { type: "application/json" }),
    ),
    a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}
function KeyValue({ label, children }) {
  return (
    <div className="creation-key-value">
      <span>{label}</span>
      <div>{children ?? "尚未提供"}</div>
    </div>
  );
}
function Segment({ value, onChange, items, label }) {
  return (
    <Tabs value={value} onValueChange={onChange} className="creation-segments">
      <TabsList
        variant="line"
        aria-label={label}
        className="creation-segment-tabs"
      >
        {items.map(([id, text]) => (
          <TabsTrigger value={id} key={id}>
            {text}
          </TabsTrigger>
        ))}
      </TabsList>
    </Tabs>
  );
}
export default function CharacterWizardView({ model: m }) {
  const mobile=useIsMobile(),[reviewOpen,setReviewOpen]=useState(false),[summaryOpen,setSummaryOpen]=useState(false),[identityGroup,setIdentityGroup]=useState("basic");
  const { c, draft: d, step, busy, pending, currentStep: index } = m,
    locked = !!d.activatedId || !!pending,
    fields = m.previewFields;
  const resumedStructure = index === 2 && !locked && d.structureDraft?.analysisId === d.analysis?.analysis_id && d.structureDraft?.requestId === d.requestId &&
    Array.isArray(d.structureDraft?.path) && typeof d.structureDraft?.base === "string" ? d.structureDraft : null;
  const [worldTab, setWorldTab] = useState(
      d.worldSource
        ? "existing"
        : d.worldResourceId
          ? "resource"
          : d.worldChoiceConfirmed && d.useDefaultWorld
            ? "daily"
            : "existing",
    ),
    [search, setSearch] = useState(""),
    [newWorldSelected, setNewWorldSelected] = useState(false),
    [reviewTab, setReviewTab] = useState(resumedStructure ? (resumedStructure.path[0] === "core_persona" && resumedStructure.path[1] === "life_profile" ? "life" : "relationships") : "identity"),
    [snapshotOpen, setSnapshotOpen] = useState(false),
    [selectedTask, setSelectedTask] = useState(null),
    [skipStage, setSkipStage] = useState(null),
    [resetOpen, setResetOpen] = useState(false),
    [structured, setStructured] = useState(resumedStructure),
    [structuredError, setStructuredError] = useState("");
  const worldTabChosen = useRef(false),
    taskTrigger = useRef(null),
    skipTrigger = useRef(null),
    snapshotTrigger = useRef(null),
    recoveryTrigger = useRef(null),
    resetTrigger = useRef(null),
    resetOpeningFromMenu = useRef(false);
  const worldRadioId = useId();
  const diagnosticText = m.feedback ? JSON.stringify(creationDiagnostic(m.feedback), null, 2) : '';
  const diagnosticScope = useRef(diagnosticText), diagnosticInput = useRef(null);
  diagnosticScope.current = diagnosticText;
  const [diagnosticCopy, setDiagnosticCopy] = useState('');
  useEffect(() => { diagnosticScope.current = diagnosticText; setDiagnosticCopy(''); return () => { diagnosticScope.current = null; }; }, [diagnosticText]);
  async function copyDiagnostic() {
    const text = diagnosticText;
    try {
      if (!navigator.clipboard?.writeText) throw Error('clipboard_unavailable');
      await navigator.clipboard.writeText(text);
      if (diagnosticScope.current === text) setDiagnosticCopy('排查信息已复制。');
    } catch {
      if (diagnosticScope.current !== text) return;
      diagnosticInput.current?.focus();
      diagnosticInput.current?.select();
      setDiagnosticCopy('无法自动复制，可选中下方信息手动复制。');
    }
  }
  function editAnalysisInput() {
    if (!c.editAnalysisInput()) return;
    const inputId = d.mode === 'json' ? 'create-json' : 'create-bio';
    queueMicrotask(() => document.getElementById(inputId)?.focus());
  }
  const showExistingWorlds = !!d.worldSource || !m.worldsConfirmed ||
    !!m.existingWorldLoading || !!m.existingWorldError || m.existingWorlds.length > 0;
  const showPublishedWorlds = !!d.worldResourceId || !m.publishedWorldsConfirmed ||
    !!m.sourceLoading || !!m.sourceError || !!m.worldCursor || m.worlds.length > 0;
  const canCreateWorld = m.worldsConfirmed && !m.existingWorldLoading && !m.existingWorldError && m.existingWorlds.length === 0;
  const worldTabs = [
    ...(showExistingWorlds ? [["existing", "已有角色的世界"]] : []),
    ...(canCreateWorld && showPublishedWorlds ? [["resource", "已发布的世界底稿"]] : []),
    ...(canCreateWorld ? [["daily", "日常生活世界"]] : []),
  ];
  const preferredWorldTab = worldTabChosen.current ? worldTab : d.worldSource ? "existing"
    : d.worldResourceId ? "resource" : d.worldChoiceConfirmed && d.useDefaultWorld ? "daily" : worldTabs[0][0];
  const visibleWorldTab = worldTabs.some(([key]) => key === preferredWorldTab)
    ? preferredWorldTab : worldTabs[0][0];
  // A source disappearing only changes the view; it never selects or persists a world.
  useEffect(() => { if (worldTab !== visibleWorldTab) setWorldTab(visibleWorldTab); }, [worldTab, visibleWorldTab]);
  const headingAnchor = useRef(null), mobileHeadingAnchor = useRef(null);
  useEffect(() => {
    const root = mobile ? mobileHeadingAnchor.current : headingAnchor.current;
    const heading = root?.querySelector('h1');
    if (!heading) return;
    heading.tabIndex = -1;
    heading.classList.add('outline-none');
    heading.focus({preventScroll:true});
    heading.scrollIntoView?.({block:'start', behavior:'instant'});
    // The shell owns scrolling; revealing a heading alone can leave its
    // eyebrow and the step navigation above the previous reading position.
    root.closest('.workspace-page')?.scrollTo({top:0, behavior:'instant'});
  }, [index, mobile]);
  const errorRef=useRef(null);
  useEffect(()=>{if(!m.error)return;const key=Object.keys(m.fieldErrors)[0],id=({name:'create-name',timezone:'create-timezone',bio:'create-bio'})[key],input=id?document.getElementById(id):null;const node=input?.closest('label')||errorRef.current;node?.scrollIntoView({block:'center',behavior:'instant'});(input||errorRef.current)?.focus({preventScroll:true});},[m.error]);
  const jsonFileInput=useRef(null);
  const exampleScope=useRef(null);exampleScope.current={c,busy,locked,mode:d.mode};
  useEffect(()=>()=>{exampleScope.current=null;},[]);
  const [exampleError,setExampleError]=useState('');
  async function fillJsonExample(){
    if(busy||locked)return;
    const original=d.json;
    setExampleError('');
    try{const response=await fetch('/templates/yaoguang-character-init-template.v2.json');if(!response.ok)throw Error('example_read_failed');const value=await response.json(),current=exampleScope.current;if(!current||current.c!==c||current.busy||current.locked||current.mode!=='json'||d.json!==original)return;value.core_persona.identity.timezone=d.timezone||'Asia/Shanghai';await c.importFile(new File([JSON.stringify(value,null,2)],'人物完整示例.json',{type:'application/json'}));}
    catch{if(exampleScope.current?.c===c)setExampleError('示例暂时无法读取，原输入已保留。可以重试或下载模板。');}
  }
  let definition = null,
    definitionError = "";
  try {
    definition = c.previewDefinition();
  } catch (cause) {
    definitionError = cause.message;
  }
  const identityName = fields.find(
    (f) => f.path.join(".") === "identity.name",
  )?.value;
  // A retained creation choice is no longer selectable once an existing
  // world is available. Keep the original draft for recovery, but present the
  // same effective choice as the radio group and the Continue gate.
  const dailyWorldChosen = d.useDefaultWorld && d.worldChoiceConfirmed && (canCreateWorld || locked);
  const publishedWorldChosen = !!d.worldResourceId && (canCreateWorld || locked);
  const hasWorldChoice = !!d.worldSource || publishedWorldChosen || dailyWorldChosen;
  const name = String(identityName ?? d.name ?? "").trim() || "新的相识",
    worldName = d.worldSource
      ? d.worldSource.name || d.worldName || "所选已有世界"
      : publishedWorldChosen
        ? m.selectedPublication?.name || d.worldName || "所选世界底稿"
        : dailyWorldChosen ? d.worldName || "日常生活世界" : "待选择";
  const selectedWorld = m.existingWorlds.find(
    (w) =>
      w.id === d.worldSource?.worldId,
  );
  const groupName = m.groups.find((g) => g.id === d.groupId)?.name || "未分组",
    done = m.progress?.stages.filter((s) => s.state === "ready").length || 0,
    worldBindingConfirmed =
      !!d.worldSelectionConfirmed ||
      m.progress?.stages.some((s) => s.key === "world" && s.state === "ready");
  const preparationBlocker = m.progress?.stages.find((stage) => stage.state === "failed") ||
    m.progress?.stages.find((stage) => stage.state === "blocked");
  const edit = (key, value) => {
    if (busy || locked) return;
    if(key==='timezone')d.timezoneEdited=true;
    d[key] = value;
    c.invalidate();
  };
  const back = () => {
    if (busy || locked) return;
    m.prev();
  };
  const applyDefinition = (next, options) => {
    const applied = c.updatePreviewDefinition(next, options);
    if (applied && (options?.consumeJson || options?.relationshipInput)) {
      d.relationshipPreviewSource = d.analysis?.analysis_id;
      c.persist();
    }
    return applied;
  };
  const editStructure = (event, label, path, value) => {
    if (!definition || definitionError || busy || locked) return;
    if (d.previewJsonText !== undefined) {
      m.showError("请先应用或还原完整 JSON 修改，再编辑其他结构。");
      return;
    }
    const listFields = new Set(["wardrobe_items", "life_habits", "recurring_commitments", "character_constraints", "relationship_seeds", "initial_relationships", "initial_goals", "initial_intentions"]);
    const initial = value === undefined ? (listFields.has(path.at(-1)) ? [] : {}) : copy(value);
    const draft = {
      label,
      path,
      value: initial,
      initial: JSON.stringify(initial),
      missing: value === undefined,
      base: JSON.stringify(definition),
      analysisId: d.analysis?.analysis_id,
      requestId: d.requestId,
    };
    d.structureDraft = draft;
    c.persist();
    setStructured(draft);
    setStructuredError("");
  };
  const closeStructure = () => {
    delete d.structureDraft;
    c.persist();
    setStructured(null);
    setStructuredError("");
  };
  const setPath = (root, path, value) => {
    let at = root;
    for (const k of path.slice(0, -1)) at = at[k] ??= {};
    at[path.at(-1)] = value;
    return root;
  };
  const renderStructure = (label, path, value, {compact = false, preview = value} = {}) => {
    const editing = structured && JSON.stringify(structured.path) === JSON.stringify(path);
    return <Surface className="creation-structured" key={path.join(".")}>
      <div className="creation-section-heading">
        <h2>{label}</h2>
        {!editing && <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={busy || locked || !!definitionError || !!structured}
          onClick={(event) => editStructure(event, label, path, value)}
        >
          编辑内容
        </Button>}
      </div>
      {editing ? <>
        <CreationStructureEditor value={structured.value} field={path.at(-1)} disabled={busy || locked}
          onChange={(next) => {
            const draft = { ...structured, value: next };
            d.structureDraft = draft;
            c.persist();
            setStructured(draft);
          }}/>
        {structuredError && <InlineFeedback role="alert">{structuredError}</InlineFeedback>}
        <div className="creation-action-row creation-structure-actions">
          <Button type="button" variant="outline" onClick={closeStructure}>取消</Button>
          <Button type="button" disabled={busy || locked} onClick={() => {
            try {
              if (structured.analysisId !== d.analysis?.analysis_id || structured.requestId !== d.requestId || JSON.stringify(definition) !== structured.base)
                throw Error("预览设定已变化，请保留输入并重新核对。");
              if (structured.missing && JSON.stringify(structured.value) === structured.initial) {
                closeStructure();
                return;
              }
              if (applyDefinition(setPath(copy(definition), structured.path, structured.value),
                { relationshipInput: structured.path[0] === "initial_relationships" })) closeStructure();
            } catch (cause) { setStructuredError(cause.message); }
          }}>应用修改</Button>
        </div>
      </> : <CreationPreviewValue value={preview} field={path.at(-1)} compact={compact} />}
    </Surface>;
  };
  const personalityDetails = Object.fromEntries(Object.entries(definition?.core_persona?.personality_system || {}).filter(([key, value]) =>
    key !== 'mode' && !(key === 'active_profile_id' && value === 'default') && hasCreationPreviewValue(value)));
  // Core normalizes all creation modes. Owner/stable can be fallbacks, so only
  // a matching raw input or explicit relationship/whole-document review adopts
  // those rows. Editing an unrelated group cannot make them source facts.
  let importedRelationships = null;
  const relationshipsReviewed = !!d.analysis?.analysis_id && d.relationshipPreviewSource === d.analysis.analysis_id;
  if (d.mode === 'json' && !relationshipsReviewed) {
    try { importedRelationships = JSON.parse(d.json).initial_relationships; } catch { /* The original editor owns parse feedback. */ }
  }
  const relationshipSourceAligned = Array.isArray(importedRelationships) && importedRelationships.length === definition?.initial_relationships?.length;
  const relationPreview = Array.isArray(definition?.initial_relationships) && !relationshipsReviewed
    ? definition.initial_relationships.map((row, index) => Object.fromEntries(Object.entries(row).filter(([key, value]) => {
      const original = relationshipSourceAligned ? importedRelationships[index] : null;
      if (key === 'target_actor_id' && value === 'owner') return [original?.target_actor_id, original?.target, original?.actor, original?.actor_id].some(item => typeof item === 'string' && item.trim() === value);
      if (key === 'trend' && value === 'stable') return original?.trend === value;
      return true;
    }))) : definition?.initial_relationships;
  const next = () => {
    if (structured) return;
    if (index === 0) m.canContinue && !(newWorldSelected && canCreateWorld) && c.next();
    else if (index === 1) m.canContinue && c.analyze();
    else if (index === 2) m.canContinue && c.activate();
  };
  const sourceRows = visibleWorldTab === "resource" ? m.worlds : m.existingWorlds;
  const retainedSelection = visibleWorldTab === "resource" && d.worldResourceId &&
    !sourceRows.some((row) => row.id === d.worldResourceId && row.published_version === d.worldResourceVersion)
      ? { id: d.worldResourceId, published_version: d.worldResourceVersion,
          name: m.selectedPublication?.name || d.worldName || "所选世界底稿",
          publication: m.selectedPublication, publicationError: m.selectedPublication ? "" : "所选精确发布版本尚未读到" }
      : visibleWorldTab === "existing" && d.worldSource && !selectedWorld
        ? { id: d.worldSource.worldId, fluctlightId: d.worldSource.fluctlightId,
            name: d.worldSource.name || "所选已有世界", unavailable: true,
            description: "所选世界尚未读到，请重新读取后核对。" }
        : null;
  const worldRows = (retainedSelection ? [retainedSelection, ...sourceRows] : sourceRows).filter((row) =>
    [row.name, row.characterName].some((t) => String(t || "").includes(search)),
  );
  const rowValue = (row, existing) => JSON.stringify(existing ? ['existing', row.id] : ['resource', row.id, row.published_version]);
  const worldChoice = newWorldSelected && canCreateWorld ? 'new' : d.worldSource
    ? JSON.stringify(['existing', d.worldSource.worldId]) : publishedWorldChosen
      ? JSON.stringify(['resource', d.worldResourceId, d.worldResourceVersion])
      : dailyWorldChosen ? 'daily' : '';
  const newWorldCard = canCreateWorld && <label className={'creation-new-world creation-radio-card'+(worldChoice==='new'?' selected':'')}>
    <RadioGroupItem value="new" aria-label="创建新的世界底稿" className="creation-card-radio"/>
    <Plus size={24} aria-hidden="true"/>
    <strong>创建新的世界底稿</strong>
    <p>自己定义背景、规则与地点。保存并发布后，<br/>从「角色库」→「继续创建」返回本向导，<br/>再在「已发布的世界底稿」中选择它。</p>
  </label>;
  const reviewContent = (              <Surface className="creation-review">
                {!mobile && <Segment
                  label="资料预览主题"
                  value={reviewTab}
                  onChange={setReviewTab}
                  items={sections}
                />}
                {definitionError && (
                  <InlineFeedback role="alert">
                    {definitionError}
                  </InlineFeedback>
                )}
                <InitializationRecoveryNotice extensions={definition?.extensions ?? d.analysis?.extensions}/>
                {reviewTab === "identity" && (
                  <>
                    <div className="creation-section-intro">
                      <h2>身份与背景</h2>
                      <p>先认识是谁，再了解一路走来的经历。</p>
                    </div>
                    {mobile && <Tabs value={identityGroup} onValueChange={setIdentityGroup}>
                      <ResponsiveTabsList value={identityGroup} aria-label="身份分组">
                        {[["basic","基本资料"],["background","生活背景"],["values","经历与价值观"]].map(([value,label]) => <TabsTrigger key={value} value={value}>{label}</TabsTrigger>)}
                      </ResponsiveTabsList>
                    </Tabs>}
                    <div className="creation-form-grid">
                      {fields
                        .filter((f) => f.path[0] === "identity" && (!mobile || (identityGroup === 'basic' ? ['name','nickname','gender','age','birthday','height_cm','blood_type'].includes(f.path[1]) : identityGroup === 'background' ? ['occupation','timezone','residence','birthplace'].includes(f.path[1]) : !['name','nickname','gender','age','birthday','height_cm','blood_type','occupation','timezone','residence','birthplace'].includes(f.path[1]))))
                        .sort((a,b)=>(identityOrder.indexOf(a.path[1])<0?identityOrder.length:identityOrder.indexOf(a.path[1]))-(identityOrder.indexOf(b.path[1])<0?identityOrder.length:identityOrder.indexOf(b.path[1])))
                        .map((f) => (
                          <ProfileField
                            key={JSON.stringify(f.path)}
                            field={f}
                            creation
                            disabled={busy || locked || !!structured}
                          />
                        ))}
                    </div>
                  </>
                )}
                {reviewTab === "personality" && (
                  <>
                    <div className="creation-section-intro">
                      <h2>共同性格</h2>
                      <p>
                        数值在 0–1 之间。留白表示尚未提供，明确设定后才会保存。
                      </p>
                    </div>
                    <div className="creation-traits-grid">
                      {Object.entries(traits).map(([key, label]) => {
                        const value = definition?.core_persona?.personality?.[key];
                        return (
                          <div className="creation-trait" key={key}>
                            <div>
                              <strong>{label} <CreationScaleHint field={key} label={label}/></strong>
                              {typeof value === "number" ? (
                                <span>{value.toFixed(2)}</span>
                              ) : (
                                <Button
                                  type="button"
                                  variant="ghost"
                                  disabled={
                                    busy ||
                                    locked ||
                                    !!structured ||
                                    !!definitionError ||
                                    (value !== undefined && value !== null)
                                  }
                                  onClick={() =>
                                    applyDefinition(
                                      setPath(
                                        copy(definition),
                                        ["core_persona", "personality", key],
                                        0.5,
                                      ),
                                    )
                                  }
                                >
                                  待补充 · 设定
                                </Button>
                              )}
                            </div>
                            <Slider
                              aria-label={label}
                              min={0}
                              max={1}
                              step={0.01}
                              value={[typeof value === "number" ? value : 0]}
                              disabled={
                                busy ||
                                locked ||
                                !!structured ||
                                typeof value !== "number" ||
                                !!definitionError ||
                                d.previewJsonText !== undefined
                              }
                              onValueChange={([v]) => {
                                applyDefinition(setPath(copy(definition),['core_persona','personality',key],v));
                              }}
                            />
                            <CreationScaleEnds field={key}/>
                          </div>
                        );
                      })}
                    </div>
                    <div className="creation-divider" />
                    <div className="creation-section-intro">
                      <h2>表达与相处</h2>
                      <p>保留已提供的表达方式、数值与未知扩展。</p>
                    </div>
                    <div className="creation-form-grid">
                      {fields
                        .filter(
                          (f) =>
                            f.path[0] === "behavioral_policy" ||
                            (f.path[0] === "personality" &&
                              f.path.length !== 2) ||
                            (f.path[0] === "personality" &&
                              !Object.hasOwn(traits, f.path.at(-1))),
                        )
                        .map((f) => {
                          const key = JSON.stringify(f.path);
                          if (f.kind === "number" && f.min === 0 && f.max === 1) {
                            const value = f.value === "" ? null : Number(f.value);
                            const hasValue = value !== null && Number.isFinite(value);
                            const disabled = busy || locked || !!structured || !!definitionError ||
                              d.previewJsonText !== undefined;
                            const setValue = (value) => {
                              f.value = value;
                            };
                            return (
                              <div className="creation-trait" key={key}>
                                <div>
                                  <strong>{f.label} <CreationScaleHint field={f.path.at(-1)} label={f.label}/></strong>
                                  {hasValue ? (
                                    <span>{value.toFixed(2)}</span>
                                  ) : (
                                    <Button
                                      type="button"
                                      variant="ghost"
                                      aria-label={`设定${f.label}`}
                                      disabled={disabled}
                                      onClick={() => setValue(0.5)}
                                    >
                                      待补充 · 设定
                                    </Button>
                                  )}
                                </div>
                                <Slider
                                  aria-label={f.label}
                                  min={0}
                                  max={1}
                                  step={0.01}
                                  value={[hasValue ? value : 0]}
                                  disabled={disabled || !hasValue}
                                  onValueChange={([value]) => setValue(value)}
                                />
                                <CreationScaleEnds field={f.path.at(-1)}/>
                              </div>
                            );
                          }
                          return (
                            <ProfileField
                              key={key}
                              field={f}
                              creation
                              disabled={busy || locked || !!structured}
                            />
                          );
                        })}
                    </div>
                  </>
                )}
                {reviewTab === "life" && (
                  <div className="creation-stack">
                    <div className="creation-section-intro">
                      <h2>生活有自己的纹理</h2>
                      <p>偏好、日常约定和初始衣物，保留各自完整结构。</p>
                    </div>
                    {Object.entries(lifeFields).map(([key, label]) => {
                      const life = definition?.core_persona?.life_profile;
                      // Initialization stores wardrobe items under appearance.
                      // Keep an existing legacy root value editable if that is
                      // the only location present in a retained preview.
                      const appearanceWardrobe = key === "wardrobe_items" &&
                        (Object.hasOwn(life?.appearance || {}, key) || !Object.hasOwn(life || {}, key));
                      const path = appearanceWardrobe
                        ? ["core_persona", "life_profile", "appearance", key]
                        : ["core_persona", "life_profile", key];
                      const value = appearanceWardrobe ? life?.appearance?.[key] : life?.[key];
                      return renderStructure(label, path, value);
                    })}
                    {definition?.core_persona?.life_profile &&
                      Object.keys(definition.core_persona.life_profile)
                        .filter((k) => !Object.hasOwn(lifeFields, k))
                        .map((k, index) =>
                          renderStructure(
                            creationPreviewLabel(k, index),
                            ["core_persona", "life_profile", k],
                            definition.core_persona.life_profile[k],
                          ),
                        )}
                  </div>
                )}
                {reviewTab === "relationships" && (
                  <div className="creation-stack">
                    <div className="creation-section-intro">
                      <h2>人格、关系与最初的动机</h2>
                      <p>初始目标与意图的采用选项不会删除初始关系。</p>
                    </div>
                    <Label>
                      人格模式
                      <ChoiceSelect aria-label="人格模式" contentPosition="popper" contentClassName="creation-select-content"
                        value={['single','multiple'].includes(definition?.core_persona?.personality_system?.mode) ? definition.core_persona.personality_system.mode : '__recorded'}
                        disabled={busy || locked || !!structured || !!definitionError || d.previewJsonText !== undefined || (definition?.core_persona?.personality_system != null && (typeof definition.core_persona.personality_system !== 'object' || Array.isArray(definition.core_persona.personality_system)))}
                        onChange={event => applyDefinition(setPath(copy(definition), ['core_persona','personality_system','mode'], event.target.value))}>
                        {!['single','multiple'].includes(definition?.core_persona?.personality_system?.mode) && <option value="__recorded">{definition?.core_persona?.personality_system?.mode == null ? '尚未提供' : '自定义模式'}</option>}
                        <option value="single">单一人格</option>
                        <option value="multiple">多重人格</option>
                      </ChoiceSelect>
                    </Label>
                    {(definition?.core_persona?.personality_system?.mode === 'multiple' || hasCreationPreviewValue(personalityDetails) || structured?.path?.join('.') === 'core_persona.personality_system') && renderStructure(
                      "人格档案与切换规则",
                      ["core_persona", "personality_system"],
                      definition?.core_persona?.personality_system,
                      {compact: true, preview: personalityDetails},
                    )}
                    {definition?.core_persona?.personality_system?.mode !== 'multiple' && !hasCreationPreviewValue(personalityDetails) && !structured &&
                      <Button type="button" variant="outline" disabled={busy || locked || !!definitionError}
                        onClick={(event) => editStructure(event, "人格档案与切换规则", ["core_persona", "personality_system"], definition?.core_persona?.personality_system)}>
                        添加人格档案与切换规则
                      </Button>}
                    {[
                      ["initial_relationships", "初始关系"],
                      ["initial_goals", "初始目标"],
                      ["initial_intentions", "初始意图"],
                    ].map(([key, label]) =>
                      renderStructure(label, [key], definition?.[key], {preview: key === 'initial_relationships' ? relationPreview : definition?.[key]}),
                    )}
                    <label className="creation-adopt">
                      <Checkbox
                        aria-label="采用已预览的初始目标和意图"
                        checked={d.includeGoals !== false}
                        disabled={busy || locked}
                        onCheckedChange={(v) => {
                          d.includeGoals = v === true;
                          c.persist();
                        }}
                      />
                      <span>
                        <strong>采用已预览的初始目标和意图</strong>
                        <small>
                          关闭时仅不采用目标和意图，初始关系仍然保留。
                        </small>
                      </span>
                    </label>
                    {definition?.actor_user &&
                      renderStructure(
                        "关于你",
                        ["actor_user"],
                        definition.actor_user,
                      )}
                  </div>
                )}
                {reviewTab === "json" && (
                  <div className="creation-stack">
                    <WorkspaceInfo>
                      这是本次预览的完整嵌套设定。未知扩展保留，分析来源由原记录维护。明确应用后同步各主题。
                      {structured && "当前分组有未应用的修改，请先返回该分组应用或取消。"}
                    </WorkspaceInfo>
                    <Label>
                      完整设定 JSON
                      <Textarea
                        className="creation-json"
                        aria-label="完整设定 JSON"
                        rows={16}
                        spellCheck={false}
                        disabled={busy || locked || !!structured || !!definitionError}
                        value={
                          d.previewJsonText ??
                          JSON.stringify(definition, null, 2)
                        }
                        onChange={(e) => {
                          if (d.previewJsonText === undefined)
                            d.previewJsonBase = JSON.stringify(definition);
                          d.previewJsonText = e.target.value;
                          c.persist();
                        }}
                      />
                    </Label>
                    <div className="creation-action-row">
                      <Button
                        variant="outline"
                        disabled={
                          busy ||
                          !!structured ||
                          locked ||
                          d.previewJsonText === undefined ||
                          !!definitionError
                        }
                        onClick={() => {
                          try {
                            if (
                              d.previewJsonBase !== JSON.stringify(definition)
                            )
                              throw Error(
                                "其他分组已有新修改，请保留本次 JSON，并还原为当前设定后重新核对。",
                              );
                            applyDefinition(JSON.parse(d.previewJsonText), {
                              consumeJson: true,
                            });
                          } catch (cause) {
                            m.showError(cause.message);
                          }
                        }}
                      >
                        应用 JSON 修改
                      </Button>
                      <Button
                        variant="ghost"
                        disabled={busy || locked || !!structured}
                        onClick={() => {
                          delete d.previewJsonText;
                          delete d.previewJsonBase;
                          c.persist();
                        }}
                      >
                        还原为当前设定
                      </Button>
                      <Button
                        variant="ghost"
                        disabled={!definition || !!definitionError}
                        onClick={() =>
                          download(definition, "character-preview.json")
                        }
                      >
                        导出本次预览
                      </Button>
                    </div>
                    <JsonDetails
                      value={
                        d.analysis && {
                          analysis_id: d.analysis.analysis_id,
                          correlation_id: d.analysis.correlation_id,
                          schema_version: d.analysis.schema_version,
                        }
                      }
                      title="原分析来源"
                    />
                  </div>
                )}
              </Surface>);
  const summaryContent = (        <div className="creation-summary-content">
          <Surface>
            <div className="replica-eyebrow">新的篇章</div>
            {index >= 2 && d.mode !== "blank" ? (
              <div className="creation-portrait">
                <WorkspaceCharacterSketch />
                <span>形象示意 · 非实际形象</span>
              </div>
            ) : hasWorldChoice ? (
              <div className="creation-aside-world">
                <WorldArt
                  seed={d.worldSource?.worldId || d.worldResourceId || undefined}
                  kind={/森林|forest/i.test(worldName) ? "forest" : "city"}
                />
              </div>
            ) : (
              <div className="creation-aside-empty">
                <Globe2 size={38} />
              </div>
            )}
            <h3>
              {index >= 2
                ? name
                : worldName}
            </h3>
            <p>
              {index >= 2
                ? fields.find((f) => f.path.join(".") === "identity.occupation")
                    ?.value || "一位等待慢慢认识的新朋友"
                : "给日常一个可以发生的地方。"}
            </p>
            <div className="creation-divider" />
            <KeyValue label="生活世界">{worldName}</KeyValue>
            <KeyValue label="认识方式">
              {sources.find((s) => s[0] === d.mode)?.[1]}
            </KeyValue>
            {index >= 1 && <KeyValue label="生活时区">{timezoneLabel(d.timezone)}</KeyValue>}
            {index >= 2 && <KeyValue label="角色分组">{groupName}</KeyValue>}
            <div className="creation-aside-note">
              <Sprout size={23} />
              每一个细节，
              <br />
              都可以成为日后相处的回声。
            </div>
          </Surface>
          <div className="creation-local-note">
            <ShieldCheck size={13} />
            <span>草稿与原请求按当前账号保留</span>
          </div>
        </div>);
  return (
    <div ref={m.rootRef} className="replica-creation creation-page">
      {mobile && <header className="creation-mobile-header"><Button asChild variant="ghost" size="icon"><a href="#/library" aria-label="返回角色库"><ArrowLeft/></a></Button><div><strong>新的相识</strong><small>慢慢来，每一步都会保存</small></div><Button variant="ghost" onClick={() => setSummaryOpen(true)}>摘要</Button></header>}
      <div ref={headingAnchor} className="creation-desktop-heading">
      <WorkspacePageHeader
        eyebrow="新的相识"
        title={
          [
            "先为相遇，选一个世界。",
            "你想怎样认识这个人？",
            "把轮廓，变成鲜活的人。",
            m.progress?.complete
              ? "一切就绪，去相遇吧。"
              : "生活，正在慢慢展开。",
          ][index]
        }
        description={
          [
            "世界是日常的背景。可以复用已有配置，也可以从一份新底稿开始。",
            "不必一次写完所有细节，预览时还可以继续调整。",
            "按主题逐组确认。未提供的信息会留白，完整结构与扩展字段都会保留。",
            "角色、世界与每一项准备各自记录进度，离开页面后也可以回来继续。",
          ][index]
        }
        actions={
          <Button variant="ghost" asChild>
            <a href="#/library">
              <ArrowLeft size={15} />
              返回角色库
            </a>
          </Button>
        }
      />
      </div>
      <nav className="creation-steps" aria-label="创建步骤">
        {steps.map(([label, note, Icon], i) => (
          <Button
            variant="ghost"
            type="button"
            key={label}
            className={
              "creation-step" +
              (index === i ? " active" : "") +
              (index > i ? " done" : "")
            }
            aria-current={index === i ? "step" : undefined}
            disabled={busy || locked || !!structured || i > index || (i === 3 && index < 3)}
            onClick={() => m.goStep(i)}
          >
            <span className="creation-step-icon">
              {index > i ? <Check size={17} /> : <Icon size={17} />}
            </span>
            <span>
              <strong>{mobile ? ["世界","导入","资料","准备"][i] : label}</strong>
              <small>{note}</small>
            </span>
            <em>{String(i + 1).padStart(2, "0")}</em>
            {i < 3 && (
              <ChevronRight className="creation-step-arrow" size={14} />
            )}
          </Button>
        ))}
      </nav>
      {mobile && <div ref={mobileHeadingAnchor} className="creation-mobile-intro"><h1>{['先选一个生活世界','你想怎样认识这个人？','让轮廓，变得鲜活','可以去说你好了'][index]}</h1><p>{['世界是日常的背景。','可以先留白，也可以带来已有的设定。','按主题确认，返回会保留修改。','准备会继续运行，随时可以回来查看。'][index]}</p></div>}
      {m.error && Object.keys(m.fieldErrors).length === 0 && <div ref={errorRef} tabIndex={-1} className="outline-none">
        <Feedback kind="error" title={m.feedback ? '人物资料暂未整理完成' : undefined} actions={<>
          {m.feedback?.type === 'configuration' && <Button variant="outline" asChild><a href={m.configHref('模型用途')}>去配置中心</a></Button>}
          {m.feedback && !locked && <>
            {d.mode !== 'blank' && <Button type="button" data-testid="creation-analysis-retry" disabled={busy || !m.canContinue || m.draftSaveError} onClick={() => void c.analyze()}>
              {d.mode === 'json' ? '重新检查资料' : '重新整理'}
            </Button>}
            <Button type="button" variant="outline" data-testid="creation-analysis-edit" disabled={busy} onClick={editAnalysisInput}>返回编辑{d.mode === 'description' ? '描述' : '资料'}</Button>
            {d.analysis?.analysis_id && <Button type="button" variant="outline" data-testid="creation-analysis-review" disabled={busy || m.draftSaveError} onClick={() => c.reviewAnalysis()}>继续审阅上次预览</Button>}
          </>}
        </>}>
          <p>{m.error}</p>
          {m.feedback && <>
            {!m.draftSaveError && <p>本页输入已保留。{d.analysis?.analysis_id ? '上次可用的预览与修改仍保留，可以继续审阅。' : d.mode === 'json' ? '可以返回修改导入的资料，再检查一次。' : '可以重新整理，或返回编辑资料。'}</p>}
            <Disclosure title="查看问题排查信息">
              <p>需要协助时，可以复制这份排查信息；其中不包含人物描述和模型原文。</p>
              <Button type="button" variant="outline" onClick={() => void copyDiagnostic()}>复制排查信息</Button>
              {diagnosticCopy && <p role="status">{diagnosticCopy}</p>}
              <Textarea ref={diagnosticInput} aria-label="本次整理的排查信息" readOnly rows={9} value={diagnosticText}/>
              {m.feedback.correlationId && <Button variant="ghost" asChild><a href={'#/diag?view=calls&correlationId='+encodeURIComponent(m.feedback.correlationId)+'&returnTo='+encodeURIComponent(globalThis.location?.hash||'#/library/create')}>查看本次关联运行记录</a></Button>}
            </Disclosure>
          </>}
        </Feedback>
      </div>}
      {m.draftSaveError && <Feedback kind="error" title="草稿保存状态暂未确认" actions={<Button type="button" variant="outline" disabled={busy} onClick={() => { try { c.persist(); } catch { /* The save error stays visible. */ } }}>重新保存草稿</Button>}>
        本页内容仍在，请先复制需要保留的输入。保存恢复前，离开或刷新页面可能无法找回这次修改。
      </Feedback>}
      {Object.entries(m.fieldErrors).filter(([key])=>!['name','timezone','bio'].includes(key)).map(([key,text])=><InlineFeedback key={key}>{text}</InlineFeedback>)}
      {pending && (
        <WorkspaceInfo>
          <p>原激活结果尚未确认，当前资料和请求身份已保留。请先核对原提交。</p>
          <JsonDetails value={pending.value} title="原激活提交" />
          {pending.rejection ? (
            <Button
              variant="outline"
              disabled={busy}
              onClick={() => c.reanalyze()}
            >
              保留输入并重新整理
            </Button>
          ) : (
            <Button
              variant="outline"
              disabled={busy}
              onClick={() => void c.activate(true)}
            >
              查询或重试原激活
            </Button>
          )}
        </WorkspaceInfo>
      )}
      <div className="creation-layout">
        <div className="creation-main">
          {index === 0 && (
            <>
              {worldTabs.length > 1 && <Segment
                label="生活世界来源"
                value={visibleWorldTab}
                onChange={value => { worldTabChosen.current = true; setWorldTab(value); }}
                items={worldTabs}
              />}
              <RadioGroup aria-label="选择生活世界" value={worldChoice} disabled={busy || locked} className="creation-world-choice"
                onValueChange={value=>{
                  setNewWorldSelected(value==='new');
                  if(value==='new')return;
                  if(value==='daily'){m.chooseWorld(null);return;}
                  const existing=visibleWorldTab==='existing',row=worldRows.find(row=>rowValue(row,existing)===value);
                  if(row)(existing?m.chooseExistingWorld(row):m.chooseWorld(row));
                }}>
              {visibleWorldTab === "daily" ? (
                <div className="creation-world-grid">
                <label
                  className={
                    "creation-world-card creation-daily creation-radio-card" +
                    (worldChoice==='daily'
                      ? " selected"
                      : "")
                  }
                >
                  <div>
                    <WorldArt kind="city" />
                    <RadioGroupItem id={worldRadioId+'-daily'} value="daily" aria-label="使用日常生活世界" className="creation-card-radio"/>
                    <Badge variant="outline">轻松开始</Badge>
                  </div>
                  <section>
                    <h3>日常生活世界</h3>
                    <p>
                      确认后建立包含居所、商店、公共地点与社区 NPC 的日常生活世界。
                    </p>
                    <footer>使用日常生活世界</footer>
                  </section>
                </label>
                {newWorldCard}
                </div>
              ) : (
                <>
                  <div className="creation-world-toolbar">
                    <span>
                      {visibleWorldTab === "existing"
                        ? "加入同一世界，开启自己的生活"
                        : "采用明确的已发布版本"}
                    </span>
                    <div className="creation-search">
                      <Search size={15} />
                      <FieldInput
                        aria-label="搜索世界名字"
                        type="search"
                        value={search}
                        onChange={(e) => setSearch(e.target.value)}
                        placeholder="搜索世界名字"
                      />
                    </div>
                  </div>
                  {visibleWorldTab === "existing" && m.existingWorldLoading && (
                    <LoadingState label="正在读取已有世界…" />
                  )}
                  {visibleWorldTab === "resource" && m.sourceLoading && (
                    <LoadingState label="正在读取已发布的世界底稿…" />
                  )}
                  {(visibleWorldTab === "existing"
                    ? m.existingWorldError
                    : m.sourceError) && (
                    <InlineFeedback role="alert">
                      {visibleWorldTab === "existing"
                        ? m.existingWorldError
                        : m.sourceError}
                      <Button
                        variant="outline"
                        disabled={m.existingWorldLoading}
                        onClick={() =>
                          void (visibleWorldTab === "existing"
                            ? m.loadExistingWorlds(true)
                            : m.retrySources("world"))
                        }
                      >
                        重新读取世界
                      </Button>
                    </InlineFeedback>
                  )}
                  {visibleWorldTab === "existing" &&
                    !m.existingWorldLoading &&
                    m.worldsConfirmed &&
                    !m.existingWorlds.length && (
                      <WorkspaceInfo>
                        已确认没有已有生活世界，可以选择已发布底稿、日常生活世界，或先创建世界设定。
                      </WorkspaceInfo>
                    )}
                  <div className="creation-world-grid">
                    {worldRows.map((row) => {
                      const existing = visibleWorldTab === "existing",
                        selected = worldChoice === rowValue(row, existing);
                      return (
                        <label
                          className={
                            "creation-world-card creation-radio-card" +
                            (selected ? " selected" : "")
                          }
                          key={(row.fluctlightId || "resource") + ":" + row.id +
                            (existing ? "" : ":" + row.published_version)}
                        >
                          <div>
                            <WorldArt
                              seed={row.id}
                              kind={
                                /森林|forest/i.test(row.name)
                                  ? "forest"
                                  : "city"
                              }
                            />
                            <RadioGroupItem value={rowValue(row,existing)} aria-label={row.name} className="creation-card-radio"
                              disabled={busy || locked || row.unavailable || (!existing && !row.publication)}/>
                            <Badge variant="outline">
                              {existing ? "共享世界" : "世界底稿"}
                            </Badge>
                          </div>
                          <section>
                            <h3>{row.name}</h3>
                            <p>
                              {row.background ||
                                row.description ||
                                row.publication?.body?.background ||
                                row.publication?.body?.description ||
                                row.publicationError ||
                                "选择这份已读配置，核对后让新角色加入这个世界。"}
                            </p>
                            <footer>
                              <span>
                                {existing
                                  ? row.characterName ? "已有成员：" + row.characterName : "暂无角色，世界与 NPC 已保留"
                                  : row.published_version + " · 已发布"}
                              </span>
                              <span>{existing ? "加入共享世界" : "固定版本"}</span>
                            </footer>
                          </section>
                        </label>
                      );
                    })}
                    {newWorldCard}
                  </div>
                  {visibleWorldTab === "resource" && m.worldCursor && (
                    <Button
                      className="creation-source-action"
                      variant="outline"
                      onClick={() => void m.loadSources("world", true)}
                    >
                      读取更多世界
                    </Button>
                  )}
                </>
              )}
              </RadioGroup>
              {newWorldSelected && canCreateWorld && <WorkspaceInfo>
                <p>角色草稿会自动保留。先创建并发布底稿，再从「角色库」的「继续创建」返回，选择已发布的世界底稿后继续。</p>
                <Button asChild disabled={busy || locked}><a href="#/studio/edit/new?kind=world">去创作中心创建<ArrowRight size={14}/></a></Button>
              </WorkspaceInfo>}
              {hasWorldChoice && !(newWorldSelected && canCreateWorld) && (
                <WorkspaceInfo>
                  {d.worldSource
                    ? `将加入「${d.worldSource.name}」的同一世界；地点与 NPC 身份共享，各角色的关系与记忆分别记录。`
                    : d.worldResourceId
                      ? `本次固定使用「${worldName} · ${d.worldResourceVersion}」。之后的底稿修改由你明确重新选择。`
                      : "将为 TA 准备一个日常生活世界"}
                </WorkspaceInfo>
              )}
              {m.selectedPublicationError && (
                <InlineFeedback role="alert">
                  {m.selectedPublicationError}
                  <Button variant="outline" onClick={m.readSelectedPublication}>
                    重新读取所选世界版本
                  </Button>
                </InlineFeedback>
              )}
              {m.selectedPublicationLoading && (
                <LoadingState label="正在读取所选世界的精确发布版本…" />
              )}
              {showExistingWorlds && <Button
                className="creation-source-action"
                variant="outline"
                disabled={m.existingWorldLoading}
                onClick={() => void m.loadExistingWorlds(true)}
              >
                <RefreshCw size={14} />
                重新读取已有世界
              </Button>}
            </>
          )}
          {index === 1 && (
            <div className="creation-stack">
              {d.rejectedPreviewText !== undefined && (
                <Surface className="creation-stack">
                  <h2>保留的预览副本</h2>
                  <p className="creation-muted">
                    之前预览中的修改保留在这里。可以修正或导出；使用副本时会重新整理与审阅，不能直接跳过校验创建。
                  </p>
                  <Textarea
                    className="creation-json"
                    aria-label="保留的预览副本 JSON"
                    rows={10}
                    disabled={busy || locked}
                    value={d.rejectedPreviewText}
                    onChange={(event) => {
                      d.rejectedPreviewText = event.target.value;
                      c.persist();
                    }}
                  />
                  <div className="creation-action-row">
                    <Button
                      variant="outline"
                      disabled={busy || locked}
                      onClick={() => {
                        c.changeMode("json");
                        d.json = d.rejectedPreviewText;
                        c.persist();
                      }}
                    >
                      使用副本作为 JSON 输入
                    </Button>
                    <Button
                      variant="ghost"
                      onClick={() =>
                        downloadText(
                          d.rejectedPreviewText,
                          "character-preview-copy.json",
                        )
                      }
                    >
                      导出保留的副本
                    </Button>
                  </div>
                </Surface>
              )}
              <div
                className="creation-source-grid"
                role="group"
                aria-label="创建方式"
              >
                {sources.map(([value, label, note, Icon]) => (
                  <button
                    type="button"
                    key={value}
                    disabled={busy || locked}
                    aria-pressed={d.mode === value}
                    className={
                      "creation-source" + (d.mode === value ? " selected" : "")
                    }
                    onClick={() => c.changeMode(value)}
                  >
                    <Icon size={20} />
                    <strong>{label}</strong>
                    <small>{note}</small>
                    {d.mode === value && <Check size={12} />}
                  </button>
                ))}
              </div>
              {m.configured===false&&!(m.error&&m.feedback?.type==='configuration')&&['description','json','template'].includes(d.mode)&&<WorkspaceInfo className="creation-model-guidance"><strong>尚未配置通用模型</strong><p>{d.mode==='description'?'描述整理需要模型服务，原输入会保留。也可以选择从空白开始。':'完整标准资料可以直接校验；需要补全或整理其他格式时，请先配置模型。'}</p><Button variant="outline" asChild><a href={m.configHref('模型用途')}>配置通用模型</a></Button></WorkspaceInfo>}
              <Surface className="creation-input-panel">
                <fieldset disabled={busy || locked} className="creation-stack">
                  <div className="creation-form-grid">
                    <Label htmlFor="create-name">
                      {d.mode === "blank" ? "角色名字 *" : "角色名字（可选）"}
                      <FieldInput
                        id="create-name"
                        aria-invalid={!!m.fieldErrors.name}
                        aria-describedby={m.fieldErrors.name?'create-name-error':undefined}
                        aria-label="角色名字"
                        data-testid="wizard-name"
                        maxLength={200}
                        value={d.name}
                        onChange={(e) => edit("name", e.target.value)}
                        placeholder="你想怎么称呼对方？"
                      />
                      {m.fieldErrors.name&&<span id="create-name-error" className="creation-field-error" role="alert">{m.fieldErrors.name}</span>}
                      <small>
                        {d.mode === "blank"
                          ? "空白角色需要一个名字。"
                          : "填写后将作为这次创建的名字。"}
                      </small>
                    </Label>
                    <Label htmlFor="create-timezone">
                      生活时区 *
                      <Combobox
                        id="create-timezone"
                        invalid={!!m.fieldErrors.timezone}
                        describedBy={m.fieldErrors.timezone?'create-timezone-error':undefined}
                        label="生活时区"
                        value={d.timezone}
                        disabled={busy || locked}
                        allowCustom
                        options={timezoneOptions(d.timezone)}
                        onChange={(value) => edit("timezone", value)}
                      />
                      {m.fieldErrors.timezone&&<span id="create-timezone-error" className="creation-field-error" role="alert">{m.fieldErrors.timezone}</span>}
                      <small>日程与生活节奏都以这个时区为准。</small>
                    </Label>
                    <Label className="full-field">
                      角色分组
                      <ChoiceSelect contentPosition="popper" contentClassName="creation-select-content"
                        aria-label="角色分组"
                        disabled={m.groupsLoading}
                        value={d.groupId || ""}
                        onChange={(e) => {
                          d.groupId = e.target.value;
                          c.persist();
                        }}
                      >
                        <option value="">未分组</option>
                        {d.groupId &&
                          !m.groups.some((g) => g.id === d.groupId) && (
                            <option value={d.groupId}>
                              原选择（待读取核对）
                            </option>
                          )}
                        {m.groups.map((group) => (
                          <option key={group.id} value={group.id}>
                            {group.name}
                          </option>
                        ))}
                      </ChoiceSelect>
                    </Label>
                    {m.groupsLoading && (
                      <p className="creation-muted full-field" role="status">
                        正在读取角色分组…
                      </p>
                    )}
                    {m.groupsError && (
                      <InlineFeedback role="alert" className="full-field">
                        {m.groupsError}
                        <Button
                          type="button"
                          variant="outline"
                          onClick={() => void m.loadGroups()}
                        >
                          重新读取分组
                        </Button>
                      </InlineFeedback>
                    )}
                  </div>
                  <div className="creation-divider" />
                  {d.mode === "blank" && (
                    <WorkspaceInfo>
                      <strong>把未知，留给以后的相处。</strong>
                      <p>
                        这条路径跳过分析，只确认名字与时区。更多认识会在后续生活中逐渐形成。
                      </p>
                    </WorkspaceInfo>
                  )}
                  {d.mode === "description" && (
                    <>
                      <div className="creation-section-heading">
                        <h2>说说这个人</h2>
                        <Button type="button" variant="ghost" size="sm" onClick={()=>edit('bio','雨禾在城里经营一家小书店，喜欢阅读和散步。她说话自然温和，重视彼此的边界，也愿意慢慢分享日常。')}>填入示例</Button>
                      </div>
                      <Textarea
                        id="create-bio"
                        aria-label="角色描述"
                        aria-invalid={!!m.fieldErrors.bio}
                        aria-describedby={m.fieldErrors.bio?'create-bio-error':undefined}
                        data-testid="wizard-description"
                        rows={8}
                        value={d.bio}
                        onChange={(e) => edit("bio", e.target.value)}
                        placeholder="TA 是谁，在哪里生活？有什么经历、性格、习惯，或者不愿被触碰的边界？"
                      />
                      {m.fieldErrors.bio&&<span id="create-bio-error" className="creation-field-error" role="alert">{m.fieldErrors.bio}</span>}
                      <div className="creation-field-foot">
                        <span>
                          可以写身份、性格、经历、生活偏好与相处方式。
                        </span>
                        <span>{[...d.bio].length} 字</span>
                      </div>
                      <Disclosure title="还有一些相处期待？">
                        <div className="creation-form-grid">
                          <Label>
                            性格期待
                            <FieldInput
                              aria-label="性格期待"
                              value={d.traits || ""}
                              onChange={(e) => edit("traits", e.target.value)}
                            />
                          </Label>
                          <Label>
                            说话方式
                            <FieldInput
                              aria-label="说话方式"
                              value={d.speakingStyle || ""}
                              onChange={(e) =>
                                edit("speakingStyle", e.target.value)
                              }
                            />
                          </Label>
                          <Label className="full-field">
                            核心价值观
                            <FieldInput
                              aria-label="核心价值观期望"
                              value={d.coreValues || ""}
                              onChange={(e) =>
                                edit("coreValues", e.target.value)
                              }
                            />
                          </Label>
                        </div>
                      </Disclosure>
                    </>
                  )}
                  {d.mode === "json" && (
                    <>
                      <div className="creation-section-heading">
                        <h2>结构化的角色设定</h2>
                        <div className="creation-action-row">
                        <Button variant="ghost" size="sm" asChild>
                          <a
                            href="/templates/yaoguang-character-init-template.v2.json"
                            download
                          >
                            下载模板
                          </a>
                        </Button>
                        <Button type="button" variant="outline" size="sm" onClick={()=>jsonFileInput.current?.click()}>选择文件</Button>
                          <input
                            ref={jsonFileInput}
                            hidden
                            aria-label="选择 JSON 文件"
                            type="file"
                            accept="application/json,.json"
                            onChange={(e) =>
                              void c.importFile(e.target.files?.[0])
                            }
                          />
                        </div>
                      </div>
                      <Textarea
                        id="create-json"
                        className="creation-json"
                        aria-label="创建 JSON"
                        data-testid="wizard-json"
                        rows={12}
                        spellCheck={false}
                        value={d.json}
                        onChange={(e) => edit("json", e.target.value)}
                      />
                      <div className="creation-field-foot">
                        <span>{d.fileName || "也可以直接粘贴并修正 JSON"}</span>
                        <span>
                          {new TextEncoder()
                            .encode(d.json)
                            .length.toLocaleString()}{" "}
                          / 60,000 字节
                        </span>
                      </div>
                      <p className="creation-muted">
                        填写已知的人物资料，保留模板结构；不要导入聊天存档或分析凭证。
                      </p>
                      <Button type="button" variant="ghost" onClick={()=>void fillJsonExample()}>填入完整示例</Button>
                      {exampleError&&<InlineFeedback>{exampleError}</InlineFeedback>}
                    </>
                  )}
                  {d.mode === "template" && (
                    <>
                      <div className="creation-section-heading">
                        <h2>已发布的角色模板</h2>
                        <Button variant="ghost" size="sm" asChild>
                          <a href="#/studio/edit/new?kind=character_template">
                            <Plus size={14} />
                            创建模板
                          </a>
                        </Button>
                      </div>
                      <div className="creation-template-list">
                        {m.templates.map((t) => (
                          <button
                            type="button"
                            className={d.templateId === t.id ? "selected" : ""}
                            aria-pressed={d.templateId === t.id}
                            key={t.id}
                            disabled={!t.publication}
                            onClick={() =>
                              m.templateChanged({ target: { value: t.id } })
                            }
                          >
                            <span className="creation-template-icon">
                              <BookOpen size={19} />
                            </span>
                            <span>
                              <strong>{t.name}</strong>
                              <small>
                                {t.publication?.body?.description ||
                                  t.publicationError ||
                                  "已发布的角色底稿"}
                              </small>
                            </span>
                            <Badge variant="outline">
                              {t.published_version}
                            </Badge>
                            {d.templateId === t.id && <Check size={14} />}
                          </button>
                        ))}
                      </div>
                      {d.templateId && (
                        <WorkspaceInfo>
                          使用精确发布版本 {d.templateVersion}
                        </WorkspaceInfo>
                      )}
                      {m.templateError && (
                        <InlineFeedback role="alert">
                          {m.templateError}
                          <Button
                            variant="outline"
                            onClick={() =>
                              void m.retrySources("character_template")
                            }
                          >
                            重新读取模板
                          </Button>
                        </InlineFeedback>
                      )}
                      {m.templateLoading && (
                        <LoadingState label="正在读取已发布的角色模板…" />
                      )}
                      {!m.templates.length &&
                        !m.templateError &&
                        !m.templateLoading && (
                          <p className="creation-muted">
                            还没有读到已发布模板，可重新读取或选择其他方式。
                          </p>
                        )}
                      {m.templateCursor && (
                        <Button
                          variant="outline"
                          onClick={() =>
                            void m.loadSources("character_template", true)
                          }
                        >
                          读取更多模板
                        </Button>
                      )}
                    </>
                  )}
                </fieldset>
              </Surface>
              {step === "analysis" && (
                <Surface className="creation-analyzing">
                  <LoaderCircle className="animate-spin" size={24} />
                  <div>
                    <strong>正在整理这次的角色设定…</strong>
                    <p>
                      原输入保留，已等待{" "}
                      {Math.max(
                        0,
                        Math.floor(
                          (m.analysisNow -
                            (m.analysisStartedAt || m.analysisNow)) /
                            1000,
                        ),
                      )}{" "}
                      秒。
                    </p>
                  </div>
                  <Button variant="ghost" onClick={() => c.cancelAnalysis()}>
                    停止本次等待
                  </Button>
                </Surface>
              )}
            </div>
          )}
          {index === 2 &&
            (d.mode === "blank" ? (
              <Surface className="creation-blank-preview">
                <span>
                  <UserRound size={30} />
                </span>
                <h2>{d.name}</h2>
                <p>一位等待慢慢认识的新朋友</p>
                <div>
                  <KeyValue label="生活时区">{timezoneLabel(d.timezone)}</KeyValue>
                  <KeyValue label="生活世界">{worldName}</KeyValue>
                  <KeyValue label="角色分组">{groupName}</KeyValue>
                </div>
                <WorkspaceInfo>
                  空白初始化不携带分析来源或完整人物设定。名字与时区确认后，分组和世界按各自准备流程完成。
                </WorkspaceInfo>
              </Surface>
            ) : (
              mobile ? <div className="creation-mobile-review"><Surface className="creation-mobile-person"><UserRound/><h2>{name}</h2><p>按主题确认这位新朋友的资料。</p></Surface><div className="creation-mobile-groups">{sections.map(([key,label]) => <Button key={key} variant="outline" onClick={() => {setReviewTab(key);setReviewOpen(true);}}><span>{label}</span><ChevronRight/></Button>)}</div>
                <DetailSheet open={reviewOpen} onOpenChange={setReviewOpen} title={sections.find(([key]) => key===reviewTab)?.[1] || '资料'} busy={busy} footer={<Button onClick={() => setReviewOpen(false)} disabled={busy || !!structured}>完成，返回资料</Button>}>{reviewContent}</DetailSheet>
              </div> : reviewContent
            ))}
          {index === 3 && (
            <>
              {m.recoveryPending?.map((entry) => (
                <WorkspaceInfo key={entry.key}>
                  <p>
                    原「{entry.title}
                    」恢复提交仍待核对，当前准备状态与原提交结果分别保留。
                  </p>
                  {entry.error ? (
                    <InlineFeedback role="alert">{entry.error}</InlineFeedback>
                  ) : (
                    <>
                      <JsonDetails
                        value={entry.original.value}
                        title="原恢复提交"
                      />
                      <Button
                        variant="outline"
                        disabled={busy}
                        onClick={(event) => {
                          recoveryTrigger.current = event.currentTarget;
                          void (entry.original.rejection
                            ? c.reviewRejectedRecovery(entry)
                            : c.recoverStage(entry));
                        }}
                      >
                        {entry.original.rejection
                          ? "核对已拒绝的恢复提交"
                          : "核对原恢复提交"}
                      </Button>
                      {entry.original.rejection && (
                        <p>
                          原恢复因版本冲突明确被拒绝，需要核对最新版本后继续。
                        </p>
                      )}
                    </>
                  )}
                </WorkspaceInfo>
              ))}
              <Surface className="creation-preparation">
                <div className="creation-progress-heading">
                  <div>
                    <span className="replica-eyebrow">生活正在展开</span>
                    <h2>
                      {m.progress?.complete
                        ? `${name}的故事，从这里开始。`
                        : `为${name}准备第一天`}
                    </h2>
                    <p>
                      {m.progress?.complete
                        ? "每一项准备均已读回确认。"
                        : `${done} / 7 项已确认完成`}
                    </p>
                  </div>
                  <span className="creation-progress-number">
                    {done}
                    <small> / 7</small>
                  </span>
                </div>
                {m.progress ? (
                  <PreparationSteps
                    stages={m.progress.stages}
                    compact={mobile}
                    busy={busy}
                    onRecover={c.recoverStage}
                    onSkip={(stage, trigger) => {
                      skipTrigger.current = trigger;
                      setSkipStage(stage);
                    }}
                    replica
                    onOpenTask={(taskId, trigger) => {
                      taskTrigger.current = trigger;
                      setSelectedTask({ taskId, returnTo: globalThis.location?.hash || "#/library/create" });
                    }}
                  />
                ) : pending && !busy ? (
                  <WorkspaceInfo>
                    原创建结果尚未确认。请在上方核对原提交，原身份与输入保持。
                  </WorkspaceInfo>
                ) : (
                  <LoadingState
                    label={
                      pending ? "正在核对原创建结果…" : "正在读取实际准备进度…"
                    }
                  />
                )}
                {Object.keys(d.preparationDeferrals || {}).length > 0 && <WorkspaceInfo>
                  已跳过本次等待。原任务、未完成状态和恢复入口均已保留，可以随时回来继续准备。
                </WorkspaceInfo>}
                {d.worldSource && !worldBindingConfirmed && (
                  <WorkspaceInfo>
                    <p>
                      角色已建立。世界配置复用仍需核对，原角色与原请求保留。
                    </p>
                    {m.worldSourceReview ? (
                      <>
                        <SemanticTree value={m.worldSourceReview.preview} />
                        <Button
                          variant="outline"
                          disabled={busy}
                          onClick={() => void c.confirmWorldSourceReview()}
                        >
                          确认新版配置并继续复用
                        </Button>
                      </>
                    ) : (
                      <Button
                        variant="outline"
                        disabled={busy}
                        onClick={() => void c.reviewWorldSource()}
                      >
                        核对已有世界的最新配置
                      </Button>
                    )}
                  </WorkspaceInfo>
                )}
                {d.activatedId && worldBindingConfirmed && (
                  <div className="creation-meet">
                    <div>
                      <strong>
                        {m.progress?.complete
                          ? "这一次，换你说你好。"
                          : preparationBlocker
                            ? "角色与世界已建立，初始化仍需处理"
                            : "角色与世界已建立，可以先前往聊天"}
                      </strong>
                      <p>
                        {m.progress?.complete
                          ? "你的第一句话，会成为这个故事的一部分。"
                          : preparationBlocker
                            ? `当前需要处理「${preparationBlocker.title}」；后续初始化将在恢复后继续。`
                            : "其余初始化环节仍在准备，实际进度会继续保留。"}
                      </p>
                    </div>
                    <Button size="lg" asChild>
                      <a
                        href={
                          "#/c/" + encodeURIComponent(d.activatedId) + "/chat"
                        }
                      >
                        {m.progress?.complete ? "去见" + name : "先前往聊天"}
                        <ArrowRight size={15} />
                      </a>
                    </Button>
                  </div>
                )}
              </Surface>
              <div className="creation-progress-actions">
                <Button
                  variant="outline"
                  onClick={(e) => {
                    snapshotTrigger.current = e.currentTarget;
                    setSnapshotOpen(true);
                  }}
                >
                  查看创建资料
                </Button>
                <Button variant="ghost" asChild>
                  <a href="#/library">保留进度，返回角色库</a>
                </Button>
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button ref={resetTrigger} variant="ghost">
                      更多准备操作 <ChevronDown size={15} />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent
                    align="end"
                    collisionPadding={8}
                    className="min-w-40"
                    onCloseAutoFocus={(event) => {
                      if (resetOpeningFromMenu.current) {
                        event.preventDefault();
                        resetOpeningFromMenu.current = false;
                      }
                    }}
                  >
                    <DropdownMenuItem
                      disabled={busy || !d.activatedId}
                      onSelect={() => void c.refreshProgress()}
                    >
                      重新读取进度
                    </DropdownMenuItem>
                    {d.activatedId && (
                      <DropdownMenuItem asChild>
                        <a
                          href={
                            "#/c/" + encodeURIComponent(d.activatedId) + "/profile"
                          }
                        >
                          角色详情
                        </a>
                      </DropdownMenuItem>
                    )}
                    {d.activatedId && !c.archived && !pending && (
                      <DropdownMenuItem
                        disabled={busy}
                        onSelect={() => {
                          resetOpeningFromMenu.current = true;
                          setResetOpen(true);
                        }}
                      >
                        开启另一段相识
                      </DropdownMenuItem>
                    )}
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            </>
          )}
        </div>
        {!mobile && <aside className="creation-aside">{summaryContent}</aside>}
        <DetailSheet open={mobile && summaryOpen} onOpenChange={setSummaryOpen} title="这次相遇的摘要">{summaryContent}</DetailSheet>
      </div>
      {index < 3 && (
        <footer className="creation-footer">
          <div>
            <span className="creation-saved-notice">
              <ShieldCheck size={13} />
              草稿自动保留
            </span>
            <small>
              {structured ? "分组修改已保留，请先应用或取消。" : index === 2
                ? "确认后将创建角色，并开始准备生活。"
                : "返回与切换页面，保留这次输入。"}
            </small>
          </div>
          <div className="creation-action-row">
            {index > 0 && (
              <Button
                variant="outline"
                disabled={busy || locked || !!structured}
                onClick={back}
              >
                <ArrowLeft size={15} />
                上一步
              </Button>
            )}
            <Button
              size="lg"
              disabled={
                busy ||
                locked ||
                m.draftSaveError ||
                !!structured ||
                !m.canContinue ||
                (index === 0 && newWorldSelected && canCreateWorld) ||
                (index === 1 &&
                  m.configured === false &&
                  d.mode === "description") ||
                (index === 2 && d.previewJsonText !== undefined)
              }
              data-testid={
                index === 0
                  ? "wizard-world-next"
                  : index === 1
                    ? "wizard-analyze"
                    : "wizard-activate"
              }
              onClick={next}
            >
              {busy && <LoaderCircle className="animate-spin" size={15} />}{" "}
              {index === 0
                ? "继续，认识角色"
                : index === 1
                  ? d.mode === "blank"
                    ? "预览空白角色"
                    : "整理并预览"
                  : "确认，准备相遇"}
              <ArrowRight size={15} />
            </Button>
          </div>
        </footer>
      )}
      {selectedTask && <TaskRecordDialog
        taskId={selectedTask.taskId}
        returnTo={selectedTask.returnTo}
        presentation="sheet"
        returnFocus={() => taskTrigger.current}
        onClose={() => setSelectedTask(null)}
      />}
      <WorkspaceDialog open={!!skipStage} onOpenChange={open => !open && setSkipStage(null)}
        title={skipStage ? `暂时跳过「${skipStage.title}」` : '暂时跳过此环节'}
        description="跳过本次等待，原任务与恢复入口保留。此操作不会将未完成的准备标记为完成，后续依赖仍需在恢复后继续。"
        returnFocus={() => skipTrigger.current}
        footer={<><Button variant="outline" onClick={() => setSkipStage(null)}>继续处理</Button><Button disabled={busy} onClick={() => {
          if (!c.deferStage(skipStage)) return;
          setSkipStage(null);
          const path = worldBindingConfirmed ? '/c/' + encodeURIComponent(d.activatedId) + '/chat' : '/library';
          if (m.w?.navigatePath) m.w.navigatePath(path);
          else globalThis.location.hash = '#' + path;
        }}>保留进度并跳过</Button></>}>
        <p>已有角色、世界、原恢复请求和执行记录都会保留。{worldBindingConfirmed ? '接下来先前往聊天。' : '接下来返回角色库，之后可继续准备。'}</p>
      </WorkspaceDialog>
      <WorkspaceDialog
        open={!!m.recoveryReview}
        onOpenChange={(open) => {
          if (!open) c.recoveryReview.value = null;
        }}
        title="核对最新准备状态"
        description="原恢复已经明确拒绝。解除旧记录后，按最新准备状态决定是否再次恢复。"
        className="replica-creation"
        returnFocus={() => recoveryTrigger.current}
        footer={
          <>
            <Button
              variant="outline"
              onClick={() => (c.recoveryReview.value = null)}
            >
              取消
            </Button>
            <Button
              disabled={busy}
              onClick={() => void c.confirmRejectedRecovery()}
            >
              已核对，解除被拒绝的恢复提交
            </Button>
          </>
        }
      >
        <SemanticTree value={m.recoveryReview?.actual} />
        <JsonDetails
          value={m.recoveryReview?.original}
          title="已拒绝的原恢复提交"
        />
      </WorkspaceDialog>
      <WorkspaceDialog
        open={snapshotOpen}
        onOpenChange={setSnapshotOpen}
        title="这次相遇的起点"
        description="查看已保存的原创建请求，返回不会再次创建角色。"
        wide
        className="replica-creation"
        returnFocus={() => snapshotTrigger.current}
        footer={
          (d.activationSnapshot || pending?.value) && (
            <Button
              variant="outline"
              onClick={() =>
                download(
                  d.activationSnapshot || pending.value,
                  "creation-snapshot.json",
                )
              }
            >
              导出原创建资料
            </Button>
          )
        }
      >
        {d.activationSnapshot || pending?.value ? (
          <div className="creation-stack">
            <SemanticTree value={d.activationSnapshot || pending.value} />
            <JsonDetails
              value={d.activationSnapshot || pending.value}
              title="原请求完整 JSON"
            />
          </div>
        ) : (
          <WorkspaceInfo>
            这条历史创建尚未保留原请求快照。可以查看现有角色资料和实际准备状态。
          </WorkspaceInfo>
        )}
      </WorkspaceDialog>
      <WorkspaceDialog
        open={resetOpen}
        onOpenChange={setResetOpen}
        title="开启另一段新的相识"
        description="已创建角色及其准备进度保留，接下来使用新的创建草稿。"
        className="replica-creation"
        returnFocus={() => resetTrigger.current}
        footer={
          <>
            <Button variant="outline" onClick={() => setResetOpen(false)}>
              取消
            </Button>
            <Button
              onClick={() => {
                m.newDraft();
                setResetOpen(false);
                setReviewTab("identity");
                setWorldTab("existing");
              }}
            >
              开始新的创建
            </Button>
          </>
        }
      >
        <p>可以稍后从原角色的初始化进度继续核对。</p>
      </WorkspaceDialog>
    </div>
  );
}
