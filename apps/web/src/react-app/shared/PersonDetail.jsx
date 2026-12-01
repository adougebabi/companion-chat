import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Switch } from "@/components/ui/switch";
import {
  Badge,
  ChoiceSelect,
  Disclosure,
  FieldInput,
  Textarea,
} from "../controls";
import WorkspaceDialog from "./WorkspaceDialog";
import WorkspaceCommandDialog from "./WorkspaceCommandDialog";
import WorkspaceInfo from "./WorkspaceInfo";
import {Feedback} from './Presentation';
import useWorkspaceRead from "./useWorkspaceRead";
import { PeopleFact, PeopleReader } from "./PeopleParts";
import JsonDetails from "./JsonDetails";
import { validTimeRange } from "./schedule-presentation.mjs";
import DateTimeField from "./DateTimeField";
import PersonRecords from "./PersonRecords";
import { afterPaint } from "../page";
import {
  npcDraft,
  npcWrite,
  acknowledgeNpcDraft,
  rebaseNpcDraft,
  encounterWrite,
} from "@/approved-ui/people-commands.mjs";
import {
  relationshipFor,
  relationshipRoleLabel,
  npcLocation,
} from "@/approved-ui/people-presentation.mjs";
import { isInternalId } from "@/v3/internal-id.mjs";
import { userInstant } from "@/v3/presentation-time.mjs";
import { errorMessage } from "@/v3/domain-presentation.mjs";
const routineDays = new Map([
  ["daily", "每天"],
  ["weekday", "工作日"],
  ["weekend", "周末"],
]);
const relationTrends = new Map([
  ["new", "新建立"],
  ["improving", "改善"],
  ["stable", "稳定"],
  ["declining", "下滑"],
]);
const routineTime = (value) =>
  typeof value === "string" && /^(?:[01]?\d|2[0-3]):[0-5]\d$/.test(value)
    ? value.padStart(5, "0")
    : "";

function field(label, child) {
  return (
    <label key={label} className="replica-field">
      <span>{label}</span>
      {child}
    </label>
  );
}
export default function PersonDetail({
  model: m,
  npcId,
  onClose,
  initialEdit = false,
}) {
  const { w, fid, owner } = m,
    places = m.catalog.extra.places || [],
    [action, setAction] = useState(null),
    [manage, setManage] = useState(false),
    [error, setError] = useState("");
  const editTrigger = useRef(null),
    managementEditTrigger = useRef(null),
    encounterTrigger = useRef(null),
    removeTrigger = useRef(null),
    requestedEdit = useRef(false),
    detailRef = useRef(null),
    deleted = useRef(false);
  const check = (row) => {
    if (
      !row?.id ||
      row.id !== npcId ||
      row.world_id !== m.catalog.extra.world?.id
    )
      throw Error("人物与当前世界范围不匹配。");
    return row;
  };
  const read = async () => check(await w.client.runtimeNPC(fid, npcId));
  const detail = useWorkspaceRead({
    identity: ["person-detail", npcId, m.catalog.extra.world?.id],
    enabled: !!m.catalog.extra.world,
    read: async () => ({ items: [await read()], next_cursor: "" }),
  });
  detailRef.current = detail;
  const npc = detail.items[0],
    profile = m.profile.items[0],
    relation = relationshipFor(
      npc?.relationship_context?.relationships || profile?.relationships,
      npc?.actor_id,
      profile?.personality_runtime?.active_profile_id,
      fid,
    ),
    location = npc ? npcLocation(npc, places) : null;
  function placeName(id) {
    const place = id && places.find((p) => p.id === id);
    return [place?.alias, place?.name].find(
      (name) => typeof name === "string" && name.trim() && name.trim() !== id && !isInternalId(name),
    );
  }
  const presencePlace = location?.source === npc?.current_presence
    ? placeName(npc?.current_presence?.place_id)
    : undefined;
  const plan = npc?.planned_position;
  const plannedPlace = placeName(plan?.place_id);
  const plannedWindow = validTimeRange(plan?.window_start, plan?.window_end);
  const homePlace = !plan?.place_id && !presencePlace
    ? placeName(npc?.home_place_id)
    : undefined;
  const confirmedPlace = placeName(npc?.confirmed_place_id);
  const confirmedAt = Number.isFinite(Date.parse(npc?.confirmed_at))
    ? userInstant(npc.confirmed_at)
    : "";
  const relationRole = relationshipRoleLabel(relation?.role, "");
  const relationTrend = relationTrends.get(relation?.trend);
  function base(identity) {
    return {
      identity,
      scope: ["people", fid, npcId, identity],
      storageKey: `fluctlight-people:${owner}:${fid}:npc:${npcId}:${identity}`,
    };
  }
  function edit() {
    if (!npc) return;
    m.assertWritable();
    setAction({
      ...base("edit"),
      returnFocus: () =>
        manage ? managementEditTrigger.current : editTrigger.current,
      title: "编辑世界人物",
      description: "保存当前世界的局部人物资料，关系与实际接触分别保留。",
      submitLabel: "保存人物",
      initial: npcDraft(npc),
      validate: npcWrite,
      build: npcWrite,
      afterAcknowledged: acknowledgeNpcDraft,
      execute: async (body, key) => {
        m.assertWritable();
        const r = await w.client.updateRuntimeNPC(fid, npcId, {
          ...body,
          idempotencyKey: key,
        });
        if (
          r.id !== npcId ||
          !Number.isSafeInteger(r.revision) ||
          r.actor_id !== npc.actor_id
        )
          throw Error("人物保存回执尚未完整确认。");
        return r;
      },
      readLatest: read,
      adoptLatest: rebaseNpcDraft,
      onSaved: async (r) => {
        const fresh = await read();
        if (fresh.revision < r.revision) throw Error("人物的新版本尚未读回。");
        if (m.live()) {
          detailRef.current.adopt({ items: [fresh], next_cursor: "" });
          await m.adoptNpc(fresh);
        }
      },
      fields: (d, change) => (
        <NpcFields draft={d} edit={change} places={places} />
      ),
    });
  }
  useEffect(() => {
    if (initialEdit && npc && !requestedEdit.current && !m.readOnly) {
      requestedEdit.current = true;
      edit();
    }
  }, [npc?.id, initialEdit]);
  async function record() {
    if (!npc) return;
    m.assertWritable();
    setError("");
    try {
      const authority = await m.readProfile();
      if (!m.live()) return;
      if (!authority.context?.context_revision)
        throw Error("生活上下文版本尚未完整读到。");
      setAction({
        ...base("encounter"),
        returnFocus: () => encounterTrigger.current,
        title: "记录已实际发生的接触",
        description:
          "仅记录你确认在角色生活中已经发生的接触，保存会产生事件、关系与记忆。",
        wide: true,
        submitLabel: "确认记录实际接触",
        initial: {
          placeId: "",
          summary: "",
          startAt: "",
          endAt: "",
          zone: Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC",
          exact: false,
          evidence: "owner_confirmation",
          confirmed: false,
          lifeRevision: authority.context.context_revision,
        },
        validate: encounterWrite,
        build: encounterWrite,
        execute: async (body, key) => {
          m.assertWritable();
          const r = await w.client.recordNPCEncounter(fid, npcId, {
            ...body,
            idempotencyKey: key,
          });
          if (
            r.status !== "recorded" ||
            !r.event_id ||
            !r.relationship_id ||
            !r.memory_id ||
            r.npc_id !== npcId ||
            !r.id
          )
            throw Error("实际接触回执尚未完整确认。");
          return r;
        },
        readLatest: m.readProfile,
        adoptLatest: (d, row) => ({
          ...d,
          lifeRevision: row.context?.context_revision,
        }),
        onSaved: async (r) => {
          const [fresh, authority, event, memory] = await Promise.all([
            read(),
            m.readProfile(),
            w.client.worldLifeEvent(fid, r.event_id),
            w.client.managedMemory(r.memory_id),
          ]);
          const related = [
            ...(fresh.relationship_context?.relationships || []),
            ...(authority.relationships || []),
          ].some(
            (row) =>
              row.id === r.relationship_id &&
              row.target_actor_id === fresh.actor_id,
          );
          if (
            event.id !== r.event_id ||
            event.fluctlight_id !== fid ||
            event.result?.npc_id !== npcId ||
            memory.id !== r.memory_id ||
            memory.owner_fluctlight_id !== fid ||
            !memory.event_refs?.includes(r.event_id) ||
            !related
          )
            throw Error("实际接触的事件、关系或记忆来源尚未完整读回。");
          if (m.live()) {
            detailRef.current.adopt({ items: [fresh], next_cursor: "" });
            m.profile.adopt({ items: [authority], next_cursor: "" });
            await m.adoptNpc(fresh);
          }
        },
        fields: (d, change) => (
          <div className="replica-profile replica-people companion-form-stack lp-wide">
            <p className="companion-caption">
              时间按 {d.zone}{" "}
              填写。本次实际确认会记录为来源，已有记录引用可在证据字段补充。
            </p>
            {field(
              "接触地点",
              <ChoiceSelect
                aria-label="接触地点"
                value={d.placeId}
                onChange={(e) => change({ placeId: e.target.value })}
              >
                <option value="">选择实际地点</option>
                {places
                  .filter((p) => p.status === "active")
                  .map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.alias || p.name}
                    </option>
                  ))}
              </ChoiceSelect>,
            )}
            <div className="companion-edit-grid">
              {["startAt", "endAt"].map((key) =>
                field(
                  key === "startAt" ? "开始时间" : "结束时间",
                  d.exact ? (
                    <FieldInput
                      aria-label={key === "startAt" ? "开始时间" : "结束时间"}
                      value={d[key]}
                      placeholder="2026-10-28T12:00:00+08:00"
                      onChange={(e) => change({ [key]: e.target.value })}
                    />
                  ) : (
                    <DateTimeField
                      aria-label={key === "startAt" ? "开始时间" : "结束时间"}
                      value={d[key]}
                      onChange={(e) => change({ [key]: e.target.value })}
                    />
                  ),
                ),
              )}
            </div>
            <label className="companion-checkbox-row">
              <Checkbox
                checked={d.exact}
                onCheckedChange={(value) =>
                  change({ exact: !!value, startAt: "", endAt: "" })
                }
              />
              使用含时区偏移的时间
            </label>
            {field(
              "实际经过",
              <Textarea
                aria-label="实际经过"
                value={d.summary}
                onChange={(e) => change({ summary: e.target.value })}
              />,
            )}
            {field(
              "证据引用（每行一条）",
              <Textarea
                aria-label="证据引用"
                value={d.evidence}
                onChange={(e) => change({ evidence: e.target.value })}
              />,
            )}
            <label className="companion-checkbox-row">
              <Checkbox
                aria-label="确认接触实际发生"
                checked={d.confirmed}
                onCheckedChange={(value) => change({ confirmed: !!value })}
              />
              我确认这次接触在角色生活中实际发生，并同意记录到生活历史
            </label>
          </div>
        ),
      });
    } catch (cause) {
      if (m.live()) setError(errorMessage(cause));
    }
  }
  function remove() {
    if (!npc) return;
    m.assertWritable();
    setAction({
      ...base("remove"),
      returnFocus: () => removeTrigger.current,
      title: "移除「" + npc.name + "」？",
      description:
        "仅移除没有历史引用的人物。存在关系、记忆或接触等记录时，请使用归档并保留历史。",
      submitLabel: "确认移除人物",
      initial: { revision: npc.revision, reason: "" },
      preAdmissionConflicts: ["revision_conflict", "resource_referenced"],
      validate: (d) => {
        if (!d.reason.trim() || [...d.reason.trim()].length > 1000)
          throw Error("请填写移除说明，最多1000个字符。");
      },
      build: (d) => ({ expectedRevision: d.revision, reason: d.reason.trim() }),
      execute: async (body, key) => {
        m.assertWritable();
        const r = await w.client.deleteRuntimeNPC(fid, npcId, {
          ...body,
          idempotencyKey: key,
        });
        if (
          r.id !== npcId ||
          r.status !== "deleted" ||
          (r.actor_id && r.actor_id !== npc.actor_id)
        )
          throw Error("人物移除回执未完整确认。");
        return r;
      },
      readLatest: async () => {
        const view = await w.client.catalogWorld(fid, npc.world_id),
          row = view.npcs?.find((p) => p.id === npcId);
        if (view.world?.fluctlight_id !== fid || !row)
          throw Error("原人物未读到，请核对原操作结果。");
        return row;
      },
      adoptLatest: (d, row) => ({ ...d, revision: row.revision }),
      onSaved: async () => {
        const view = await w.client.catalogWorld(fid, npc.world_id);
        if (
          view.world?.fluctlight_id !== fid ||
          view.npcs.some((p) => p.id === npcId)
        )
          throw Error("人物移除结果尚未读回。");
        if (m.live()) {
          const page = await m.readCatalog();
          if (m.live()) {
            m.catalog.adopt(page);
            deleted.current = true;
          }
        }
      },
      fields: (d, edit) =>
        field(
          "移除说明",
          <Textarea
            aria-label="人物移除说明"
            value={d.reason}
            onChange={(e) => edit({ reason: e.target.value })}
          />,
        ),
    });
  }
  return (
    <>
      <WorkspaceDialog
        className="replica-profile replica-people replica-person-detail"
        open={!action && !manage}
        title={npc?.name || "人物详情"}
        description={npc?.role || "读取实际人物、来源与接触记录。"}
        onOpenChange={(v) => {
          if (!v) onClose();
        }}
        returnFocus={() => m.trigger.current}
        footer={
          npc && (
            <>
              <Button
                ref={editTrigger}
                variant="outline"
                disabled={m.readOnly}
                onClick={edit}
              >
                编辑人物资料
              </Button>
              <Button
                variant="outline"
                disabled={m.readOnly}
                onClick={() => setManage(true)}
              >
                人物管理
              </Button>
              <Button
                ref={encounterTrigger}
                variant="outline"
                disabled={m.readOnly || npc.status !== "active" || !npc.enabled}
                onClick={record}
              >
                记录实际接触
              </Button>
              <Button
                onClick={() =>
                  w.navigatePath("/c/" + encodeURIComponent(fid) + "/worlds")
                }
              >
                查看所在世界
              </Button>
            </>
          )
        }
      >
        <div className="companion-form-stack">
          <PeopleReader source={detail} label="人物详情" />
          {error && <Feedback kind="error" title="接触资料暂未读全" actions={<Button variant="outline" disabled={m.readOnly} onClick={()=>void record()}>重新读取接触资料</Button>} details={<pre>{error}</pre>}>人物详情仍可查看，当前没有提交接触记录。</Feedback>}
          {npc && (
            <>
              <Badge variant="outline">
                {relation ? "已经结识" : "尚未读到当前人格的结识记录"}
              </Badge>
              {npc.bio?.trim() && <PeopleFact label="人物背景">{npc.bio}</PeopleFact>}
              {presencePlace && <PeopleFact label="已读在场地点">{presencePlace}</PeopleFact>}
              {presencePlace && validTimeRange(npc.current_presence?.start_at, npc.current_presence?.end_at) && (
                <PeopleFact label="已读在场时段">
                  <time dateTime={npc.current_presence.start_at}>{userInstant(npc.current_presence.start_at)}</time>
                  {" 至 "}
                  <time dateTime={npc.current_presence.end_at}>{userInstant(npc.current_presence.end_at)}</time>
                </PeopleFact>
              )}
              {plannedPlace && <PeopleFact label="预计地点">{plannedPlace}</PeopleFact>}
              {plannedWindow && (
                <PeopleFact label="预计时段">
                  <time dateTime={plan.window_start}>{userInstant(plan.window_start)}</time>
                  {" 至 "}
                  <time dateTime={plan.window_end}>{userInstant(plan.window_end)}</time>
                </PeopleFact>
              )}
              {plan?.activity?.trim() && <PeopleFact label="预计活动">{plan.activity}</PeopleFact>}
              {homePlace && <PeopleFact label="默认地点">{homePlace}</PeopleFact>}
              {confirmedPlace && <PeopleFact label="上次确认地点">{confirmedPlace}</PeopleFact>}
              {confirmedAt && (
                <PeopleFact label="上次实际接触">
                  <time dateTime={npc.confirmed_at}>{confirmedAt}</time>
                </PeopleFact>
              )}
              <PersonRoutine routine={npc.routine} placeName={placeName} />
              {npc.source_resource_id && (
                <a
                  href={
                    "#/studio/edit/" +
                    encodeURIComponent(npc.source_resource_id)
                  }
                >
                  查看人物定义
                </a>
              )}
              {relationRole && !isInternalId(relationRole) && (
                <PeopleFact label="关系称谓">{relationRole}</PeopleFact>
              )}
              {relation?.summary?.trim() && (
                <PeopleFact label="关系摘要">{relation.summary}</PeopleFact>
              )}
              {relationTrend && <PeopleFact label="关系趋势">{relationTrend}</PeopleFact>}
              {typeof relation?.emotional_association === "string" &&
                relation.emotional_association.trim() && (
                  <PeopleFact label="情感联想">{relation.emotional_association}</PeopleFact>
              )}
              <WorkspaceInfo>
                目录、预计位置、在场与实际结识分别记录，浏览不会建立关系。
              </WorkspaceInfo>
              <PersonRecords
                key={npc.id + ":" + npc.revision}
                model={m}
                npc={npc}
                placeName={placeName}
                onUpdated={async () => {
                  const [fresh, authority] = await Promise.all([
                    read(),
                    m.readProfile(),
                  ]);
                  if (m.live()) {
                    detailRef.current.adopt({
                      items: [fresh],
                      next_cursor: "",
                    });
                    m.profile.adopt({ items: [authority], next_cursor: "" });
                    await m.adoptNpc(fresh);
                  }
                }}
              />
              <JsonDetails value={npc} title="原始人物记录（诊断）" downloadOnly />
            </>
          )}
        </div>
      </WorkspaceDialog>
      <WorkspaceDialog
        className="replica-profile replica-people"
        open={manage && !action}
        title="人物管理与治理"
        description={npc?.name || "当前世界人物"}
        onOpenChange={setManage}
        returnFocus={() => m.trigger.current}
      >
        <div className="companion-form-stack">
          <WorkspaceInfo>
            归档会保留已有关系、记忆与历史。移除须通过后端的完整引用检查。
          </WorkspaceInfo>
          <Button
            ref={managementEditTrigger}
            variant="outline"
            disabled={m.readOnly}
            onClick={edit}
          >
            编辑出现、位置规律与归档
          </Button>
          <Button
            ref={removeTrigger}
            variant="destructive"
            disabled={m.readOnly}
            onClick={remove}
          >
            移除无引用人物
          </Button>
        </div>
      </WorkspaceDialog>
      {action && (
        <WorkspaceCommandDialog
          key={action.identity}
          action={action}
          onClose={() => {
            setAction(null);
            if (deleted.current) {
              deleted.current = false;
              onClose();
              return;
            }
            void afterPaint(() => {
              const source = action.returnFocus?.();
              if (source?.isConnected) source.focus({ preventScroll: true });
            });
          }}
          returnFocus={action.returnFocus}
        />
      )}
    </>
  );
}
function PersonRoutine({ routine, placeName }) {
  const slots = (Array.isArray(routine) ? routine : []).flatMap((slot, index) => {
    const start = routineTime(slot?.start);
    const end = routineTime(slot?.end);
    const time = start && end ? start + "–" + end : start || end;
    const details = [
      routineDays.get(slot?.day),
      time,
      placeName(slot?.place_id),
      typeof slot?.activity === "string" && slot.activity.trim() && slot.activity,
    ].filter(Boolean);
    return details.length ? [{ index, details }] : [];
  });
  if (!slots.length) return null;
  return (
    <PeopleFact label="生活规律">
      <ul>
        {slots.map(({ index, details }) => <li key={index}>{details.join(" · ")}</li>)}
      </ul>
    </PeopleFact>
  );
}

const npcAdjustmentText = (a) =>
  a.mode === "day_off"
    ? "今天不上班" + (a.activity ? "：" + a.activity : "")
    : a.mode === "work_hours"
      ? `今天工作时间改为 ${a.start_clock}–${a.end_clock}`
      : `今天 ${a.start_clock}–${a.end_clock}：${a.activity || "外出"}`;

// A work profile derives the routine (work, home, sleep) on the server; world
// events can still change a single day. Hand-written slots apply only without it.
function NpcWorkFields({ draft: d, edit, places }) {
  const work = d.work || {};
  const set = (patch) => edit({ work: { ...work, ...patch } });
  const active = places.filter((p) => p.status === "active" || p.id === work.workPlaceId);
  const time = (label, key) =>
    field(
      label,
      <FieldInput
        type="time"
        aria-label={label}
        value={work[key] || ""}
        onChange={(e) => set({ [key]: e.target.value })}
      />,
    );
  const adjustments = Array.isArray(d.source?.day_adjustments) ? d.source.day_adjustments : [];
  return (
    <Disclosure title="工作与作息">
      <label className="companion-checkbox-row">
        <Switch
          aria-label="按工作地点与作息生成日程"
          checked={!!work.enabled}
          onCheckedChange={(enabled) => set({ enabled })}
        />
        按工作地点与作息生成日程
      </label>
      {work.enabled ? (
        <>
          <div className="companion-edit-grid">
            {field(
              "工作地点",
              <ChoiceSelect
                aria-label="工作地点"
                value={work.workPlaceId || ""}
                onChange={(e) => set({ workPlaceId: e.target.value })}
              >
                <option value="">请选择</option>
                {active.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.alias || p.name}
                  </option>
                ))}
              </ChoiceSelect>,
            )}
            {field(
              "上班的日子",
              <ChoiceSelect
                aria-label="上班的日子"
                value={work.day || "daily"}
                onChange={(e) => set({ day: e.target.value })}
              >
                <option value="daily">每天</option>
                <option value="weekday">工作日</option>
                <option value="weekend">周末</option>
              </ChoiceSelect>,
            )}
            {time("上班", "start")}
            {time("下班", "end")}
            {time("就寝", "sleepStart")}
            {time("起床", "sleepEnd")}
          </div>
          {field(
            "工作内容",
            <FieldInput
              aria-label="工作内容"
              value={work.activity || ""}
              onChange={(e) => set({ activity: e.target.value })}
            />,
          )}
          <p className="companion-caption">
            “常在的地点”作为住处：下班回家、睡觉都在那里；未设定住处时，下班后不出现在世界的地点里。开启后生活规律由作息自动生成，世界事件可以临时改变某一天（加班、休息、外出）。
          </p>
        </>
      ) : null}
      {adjustments.length ? (
        <ul className="companion-caption" aria-label="今天的日程调整">
          {adjustments.map((a) => (
            <li key={a.id}>
              {npcAdjustmentText(a)}
              {a.note ? `（${a.note}）` : ""}
            </li>
          ))}
        </ul>
      ) : null}
    </Disclosure>
  );
}

function NpcFields({ draft: d, edit, places }) {
  const input = (label, key, long = false) =>
    field(
      label,
      long ? (
        <Textarea
          aria-label={label}
          value={d[key]}
          onChange={(e) => edit({ [key]: e.target.value })}
        />
      ) : (
        <FieldInput
          aria-label={label}
          value={d[key]}
          onChange={(e) => edit({ [key]: e.target.value })}
        />
      ),
    );
  const locationOptions = (
    <>
      <option value="">未设定</option>
      {places
        .filter((p) => p.status === "active" || p.id === d.homePlaceId)
        .map((p) => (
          <option key={p.id} value={p.id}>
            {p.alias || p.name}
            {p.status === "archived" ? "（已归档）" : ""}
          </option>
        ))}
    </>
  );
  return (
    <div className="replica-profile replica-people companion-form-stack lp-wide">
      {input("名字", "name")}
      {input("职业 / 身份", "role")}
      {field(
        "常在的地点",
        <ChoiceSelect
          aria-label="常在的地点"
          value={d.homePlaceId}
          onChange={(e) => edit({ homePlaceId: e.target.value })}
        >
          {locationOptions}
        </ChoiceSelect>,
      )}
      {input("背景与性格", "background", true)}
      <NpcWorkFields draft={d} edit={edit} places={places} />
      <Disclosure title="生活规律、出现与归档">
        <div className="companion-edit-grid">
          {field(
            "位置模式",
            <ChoiceSelect
              aria-label="位置模式"
              value={d.positionMode}
              onChange={(e) => edit({ positionMode: e.target.value })}
            >
              <option value="unknown">未知</option>
              <option value="routine">按生活规律预计</option>
              <option value="fixed">固定地点预计</option>
            </ChoiceSelect>,
          )}
          {field(
            "人物状态",
            <ChoiceSelect
              aria-label="人物状态"
              value={d.status}
              onChange={(e) => edit({ status: e.target.value })}
            >
              <option value="active">启用</option>
              <option value="archived">归档并保留历史</option>
            </ChoiceSelect>,
          )}
        </div>
        <label className="companion-checkbox-row">
          <Switch
            aria-label="在世界里出现"
            checked={d.enabled}
            onCheckedChange={(enabled) => edit({ enabled })}
          />
          在世界里出现
        </label>
        <p className="companion-caption">
          规律用于预计位置，实际在场和接触以运行记录为准。
        </p>
        {d.routine.map((slot, index) => (
          <div className="people-routine-row" key={index}>
            <ChoiceSelect
              aria-label={"规律" + (index + 1) + "适用日"}
              value={slot.day}
              onChange={(e) =>
                edit({
                  routine: d.routine.map((s, i) =>
                    i === index ? { ...s, day: e.target.value } : s,
                  ),
                })
              }
            >
              <option value="daily">每天</option>
              <option value="weekday">工作日</option>
              <option value="weekend">周末</option>
            </ChoiceSelect>
            {["start", "end", "activity"].map((key) => (
              <FieldInput
                key={key}
                aria-label={
                  "规律" +
                  (index + 1) +
                  { start: "开始", end: "结束", activity: "活动" }[key]
                }
                placeholder={key === "activity" ? "活动" : "HH:mm"}
                value={slot[key]}
                onChange={(e) =>
                  edit({
                    routine: d.routine.map((s, i) =>
                      i === index ? { ...s, [key]: e.target.value } : s,
                    ),
                  })
                }
              />
            ))}
            <ChoiceSelect
              aria-label={"规律" + (index + 1) + "地点"}
              value={slot.place_id}
              onChange={(e) =>
                edit({
                  routine: d.routine.map((s, i) =>
                    i === index ? { ...s, place_id: e.target.value } : s,
                  ),
                })
              }
            >
              {locationOptions}
            </ChoiceSelect>
            <Button
              type="button"
              variant="ghost"
              onClick={() =>
                edit({ routine: d.routine.filter((_, i) => i !== index) })
              }
            >
              移除规律
            </Button>
          </div>
        ))}
        <Button
          type="button"
          variant="outline"
          disabled={d.routine.length >= 42}
          onClick={() =>
            edit({
              routine: [
                ...d.routine,
                {
                  day: "daily",
                  start: "09:00",
                  end: "17:00",
                  place_id: d.homePlaceId || "",
                  activity: "",
                },
              ],
            })
          }
        >
          添加生活规律
        </Button>
        {d.routine.length > 0 && (
          <JsonDetails value={d.routine} title="原始生活规律记录（诊断）" downloadOnly />
        )}
      </Disclosure>
    </div>
  );
}
