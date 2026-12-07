import { model as defaultModel, cell as defaultCell } from "./view-model.ts";
import {
  checkpointCreation,
  checkpointCreationAnalysis,
  selectCreationWorld,
} from "../v3/creation-draft.mjs";
import {
  parseCreationInput,
  parseCreationAnalysis,
  creationAnalysisRequest,
} from "../v3/creation-json.mjs";
import { finishCreationWorld } from "../v3/creation-world.mjs";
import { persistentCommand } from "../v3/providers/persistent-command.mjs";
import { ACTIVATION_TERMINAL_CODES, activationTerminalFailure, activationWorldFields } from "../v3/creation-activation-failure.mjs";
import { creationFeedback } from "../v3/creation-feedback.mjs";
import { errorMessage } from "../v3/domain-presentation.mjs";
import { reviewWorldReuse, confirmWorldReuse } from "../v3/reuse-world.mjs";
import { randomId } from "../random-id.mjs";
import {
  creationRecovery,
  creationHistoryKey,
} from "../approved-ui/creation-recovery.mjs";
import {
  profileFields,
  profileChanges,
  applyProfileChanges,
} from "../approved-ui/profile-fields.mjs";
import { readApprovedCreationProgress } from "../approved-ui/creation-progress.mjs";
const clone = (value) => JSON.parse(JSON.stringify(value));
export function createCreationController({
  owner,
  model = defaultModel,
  cell = defaultCell,
  client,
  directory,
  storage,
  analysisToActivation,
  ownerCurrent,
  refreshDirectory = async () => {},
  label,
  query = new URLSearchParams(),
  today = (zone) =>
    new Intl.DateTimeFormat("en-CA", {
      timeZone: zone,
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
    }).format(new Date()),
}) {
  const recovery = creationRecovery({ owner, storage, query }),
    draft = model(recovery.read()),
    busy = cell(false),
    error = cell(""),
    feedback = cell(null),
    draftSaveError = cell(false),
    progress = cell(null),
    previewFields = cell([]),
    fieldErrors = cell({}),
    analysisStartedAt = cell(null),
    worldSourceReview = cell(null),
    recoveryPending = cell([]),
    recoveryReview = cell(null),
    step = cell(
      draft.activatedId
        ? "progress"
        : draft.analysis
          ? "preview"
          : draft.v62Step || "world",
    );
  let active = true,
    readEpoch = 0,
    analysisEpoch = 0,
    fileReadEpoch = 0,
    analysisAbort = null;
  const live = () => active && ownerCurrent(),
    savedCurrent = (requestId) =>
      live() && recovery.read().requestId === requestId;
  const unconfirmedDraftMessage="当前草稿的保存状态无法确认，请先重新保存草稿。";
  const persist = () => {
    if (live()) {
      draft.v62Step = step.value;
      draft.step =
        step.value === "world"
          ? 0
          : step.value === "person"
            ? 1
            : step.value === "preview"
              ? 2
              : 3;
      try {
        const wasUnconfirmed=draftSaveError.value;
        recovery.save(clone(draft));
        if (draft.activatedId)
          storage.setItem(creationHistoryKey(owner, draft.activatedId), JSON.stringify(draft));
        draftSaveError.value = false;
        if(wasUnconfirmed&&error.value===unconfirmedDraftMessage)error.value="";
      } catch (cause) {
        draftSaveError.value = true;
        throw cause;
      }
    }
  };
  const activation = persistentCommand({
    key: recovery.commandKey,
    storage: () => storage,
    preAdmissionConflicts: ["activation_analysis_stale"],
    terminalCodes: ACTIVATION_TERMINAL_CODES,
    execute: async (value) => {
      if (!live()) throw Error("所有者已变化，原创建请求已保留");
      const result = await directory.activate(value.body);
      if (!ownerCurrent())
        throw Error("所有者已变化，原激活结果仍需以原身份核对");
      checkpointCreation(recovery, value, result, ownerCurrent);
      return result;
    },
  });
  const pending = cell(activation.pending());
  if (pending.value) step.value = "progress";
  if (
    !pending.value &&
    !draft.activatedId &&
    draft.v62Step === "analysis"
  ) {
    // A persisted screen cannot restore an in-memory request or AbortController.
    step.value = "person";
    draft.requestId = randomId();
    error.value = "上次整理已停止等待，原输入已保留，请重新整理并审阅。";
    feedback.value = creationFeedback({code:"initialization_provider_cancelled"}, {mode:draft.mode});
  }
  if (
    query.get("worldResourceId") &&
    query.get("worldVersion") &&
    selectCreationWorld(draft, {
      resourceId: query.get("worldResourceId"),
      version: query.get("worldVersion"),
      pending: !!pending.value,
    })
  ) {
    draft.previewDraft = [];
    delete draft.previewJsonText;
    delete draft.previewJsonBase;
    step.value = "person";
  }
  if (
    query.get("template") &&
    query.get("version") &&
    !draft.activatedId &&
    !pending.value
  ) {
    draft.mode = "template";
    draft.templateId = query.get("template");
    draft.templateVersion = query.get("version");
    step.value = "person";
  }
  function initializePreview() {
    if (!draft.analysis) return;
    if (
      !draft.analysis.core_persona.identity.timezone &&
      !draft.previewDefinitionEdited
    )
      draft.analysis.core_persona.identity.timezone = draft.timezone;
    previewFields.value = profileFields(draft.analysis.core_persona, label);
    const restored = new Map(
      (draft.previewDraft || []).map((f) => [JSON.stringify(f.path), f.value]),
    );
    for (const field of previewFields.value)
      if (restored.has(JSON.stringify(field.path)))
        field.value = restored.get(JSON.stringify(field.path));
  }
  if (draft.activatedId && !draft.activationDate)
    draft.activationDate = today(draft.timezone);
  if (!draft.timezone?.trim() && !draft.previewDefinitionEdited && !draft.timezoneEdited && !draft.activatedId && !pending.value)
    draft.timezone = "Asia/Shanghai";
  initializePreview();
  persist();
  syncRecoveryPending();
  function syncRecoveryPending() {
    if (!live()) return;
    const entries = [];
    if (draft.activatedId)
      for (const [key, title] of Object.entries({
        world: "人格与世界",
        persona: "人格资料",
        wardrobe: "初始衣柜",
        schedule: "初始日程",
        reference: "形象参考图",
        sheet: "角色设定图",
      })) {
        const slot = `fluctlight-creation:${owner}:${draft.activatedId}:recover:${key}`;
        try {
          if (!storage.getItem(slot)) continue;
          const record = persistentCommand({
            key: slot,
            storage: () => storage,
            execute() {
              throw Error("此处只读取原恢复提交。");
            },
          }).pending();
          if (record)
            entries.push({
              key,
              title,
              original: record,
              personaCanRecover: ["world", "persona"].includes(key),
            });
        } catch (cause) {
          entries.push({ key, title, error: errorMessage(cause) });
        }
      }
    recoveryPending.value = entries;
  }
  function fail(cause) {
    if (live()) {
      if (draftSaveError.value) {
        feedback.value = null;
        error.value = unconfirmedDraftMessage;
        return;
      }
      if (draft.activatedId) {
        feedback.value = null;
        error.value = errorMessage(
          cause,
          "角色已建立，这一步结果尚未确认，原请求已保留。",
        );
        pending.value = activation.pending();
        return;
      }
      const original = activation.pending();
      if (original) {
        pending.value = original;
        feedback.value = null;
        error.value = original.rejection
          ? "原创建因分析版本变化被拒绝，请保留输入并重新整理。"
          : `创建请求结果尚未确认：${unconfirmedCause(cause)}。原身份与输入已保留，可以查询或重试原激活。`;
        return;
      }
      feedback.value = creationFeedback(cause, {mode:draft.mode});
      error.value = feedback.value.message;
      pending.value = activation.pending();
    }
  }
  // The Owner must see why the original command is still unconfirmed; a fixed
  // message makes every retry look like nothing happened.
  function unconfirmedCause(cause) {
    const detail = cause?.details?.cause, code = cause?.code;
    const text = errorMessage(cause, "服务暂未返回结果");
    const extra = [code, detail].filter((value) => typeof value === "string" && value && !text.includes(value));
    return extra.length ? `${text}（${extra.join("：")}）` : text;
  }
  function invalidate() {
    if (draft.activatedId || pending.value) return;
    preserveRejectedPreview();
    fieldErrors.value = {};
    error.value = "";
    feedback.value = null;
    draft.analysis = null;
    draft.analysisText = "";
    delete draft.previewDefinitionEdited;
    draft.previewDraft = [];
    delete draft.previewJsonText;
    delete draft.previewJsonBase;
    draft.templateReviewed = false;
    draft.requestId = randomId();
    previewFields.value = [];
    persist();
  }
  function preserveRejectedPreview() {
    // Keep the Owner's edited data, without retaining rejected analysis authority.
    if (draft.mode !== "blank" && draft.analysis)
      draft.rejectedPreviewText = draft.previewJsonText ?? JSON.stringify(previewDefinition(), null, 2);
  }
  function useRejectedPreview() {
    if (!live() || busy.value || pending.value || draft.activatedId) return false;
    const copy = draft.rejectedPreviewText;
    if (typeof copy !== "string") return false;
    // Switching mode archives the current preview into the copy; the Owner's
    // edited copy is the input they asked for and must win.
    changeMode("json");
    draft.json = copy;
    draft.rejectedPreviewText = copy;
    persist();
    return true;
  }
  function clearWorldFieldError() {
    if (!fieldErrors.value.world) return;
    const { world: _resolved, ...rest } = fieldErrors.value;
    fieldErrors.value = rest;
    error.value = Object.values(rest)[0] || "";
  }
  function selectWorld(world) {
    if (draft.activatedId || pending.value) return;
    preserveRejectedPreview();
    clearWorldFieldError();
    const hadSource = !!draft.worldSource;
    draft.worldSource = null;
    if (!world) {
      if (!draft.useDefaultWorld || hadSource) {
        draft.useDefaultWorld = true;
        draft.worldResourceId = "";
        draft.worldResourceVersion = "";
        draft.worldName = "";
        invalidate();
      }
    } else if (
      selectCreationWorld(draft, {
        resourceId: world.id,
        version: world.published_version,
        pending: !!pending.value,
      })
    ) {
      draft.worldName = world.name;
      draft.previewDraft = [];
      delete draft.previewJsonText;
      delete draft.previewJsonBase;
      previewFields.value = [];
    }
    draft.worldChoiceConfirmed = true;
    persist();
  }
  function selectExistingWorld(world) {
    if (draft.activatedId || pending.value) return;
    draft.useDefaultWorld = false;
    draft.worldResourceId = "";
    draft.worldResourceVersion = "";
    draft.worldSource = {
      worldId: world.id,
      fluctlightId: world.fluctlightId,
      revision: world.revision,
      name: world.name,
    };
    draft.worldName = world.name;
    draft.worldChoiceConfirmed = true;
    invalidate();
    persist();
  }
  function changeMode(mode) {
    if (busy.value || pending.value || draft.activatedId) return;
    preserveRejectedPreview();
    draft.modeDrafts ??= {};
    draft.modeDrafts[draft.mode] = {
      bio: draft.bio,
      json: draft.json,
      fileName: draft.fileName,
      traits: draft.traits,
      speakingStyle: draft.speakingStyle,
      coreValues: draft.coreValues,
    };
    draft.mode = mode;
    Object.assign(
      draft,
      {
        bio: "",
        json: "",
        fileName: "",
        traits: "",
        speakingStyle: "",
        coreValues: "",
      },
      draft.modeDrafts[mode],
    );
    invalidate();
  }
  function next() {
    error.value = "";
    if (step.value === "world") {
      if (
        !draft.useDefaultWorld &&
        !draft.worldSource &&
        (!draft.worldResourceId || !draft.worldResourceVersion)
      ) {
        error.value = "请选择一份已发布的世界底稿，或使用日常生活世界。";
        return;
      }
      step.value = "person";
      persist();
    }
  }
  async function importFile(file) {
    if (!file||!live()||busy.value||pending.value||draft.activatedId) return;
    const mode=draft.mode,attempt=++fileReadEpoch;
    let expectedRequest=draft.requestId;
    try {
      if (file.size > 60000) throw Error("JSON 文件超过 60000 UTF-8 字节上限");
      const raw = await file.text();
      if (!live() || attempt!==fileReadEpoch||busy.value||pending.value || draft.activatedId||draft.mode!==mode||draft.requestId!==expectedRequest) return;
      draft.json = raw;
      draft.fileName = file.name;
      invalidate();
      expectedRequest=draft.requestId;
      parseCreationInput(raw);
      draft.jsonValid = true;
      persist();
      error.value = "";
    } catch (cause) {
      if (live()&&attempt===fileReadEpoch&&!busy.value&&!pending.value&&!draft.activatedId&&draft.mode===mode&&draft.requestId===expectedRequest) {
        draft.jsonValid = false;
        // A file that cannot be read or parsed is a local input problem,
        // never a model failure.
        fieldErrors.value = { json: errorMessage(cause, "这个 JSON 文件暂时无法读取，请检查后重新选择。") };
        feedback.value = null;
        error.value = draftSaveError.value ? unconfirmedDraftMessage : fieldErrors.value.json;
        persist();
      }
    }
  }
  // Local input problems belong to their field; they are not model failures,
  // never send a request and never offer a model re-run as the remedy.
  const inputField = (key, message) =>
    Object.assign(new Error(message), { creationField: key });
  const sourceField = () =>
    draft.mode === "json" ? "json" : draft.mode === "template" ? "template" : "bio";
  async function analyze() {
    if (!live() || busy.value || pending.value || draft.activatedId) return;
    const attempt = ++analysisEpoch;
    let requestId;
    error.value = "";
    feedback.value = null;
    try {
      fieldErrors.value = {};
      if (!draft.timezone?.trim())
        fieldErrors.value.timezone = "请填写生活时区。";
      if (draft.mode === "blank" && !draft.name.trim())
        fieldErrors.value.name = "请填写角色名字。";
      if (draft.mode === "description" && !draft.bio.trim())
        fieldErrors.value.bio = "请写一段人物描述。";
      if (Object.keys(fieldErrors.value).length)
        throw Error(Object.values(fieldErrors.value)[0]);
      try {
        new Intl.DateTimeFormat("zh-CN", { timeZone: draft.timezone });
      } catch {
        fieldErrors.value.timezone =
          "请选择有效的生活时区，也可以输入自定义时区后重新核对。";
        throw Error(fieldErrors.value.timezone);
      }
      if (draft.mode === "blank") {
        if (!draft.name.trim()) throw Error("请填写角色名字。");
        step.value = "preview";
        persist();
        return;
      }
      if (
        !draft.useDefaultWorld &&
        !draft.worldSource &&
        (!draft.worldResourceId || !draft.worldResourceVersion)
      )
        throw inputField("world", "还没有选择生活世界。请先回到第一步选择世界，再整理人物资料。");
      let request;
      try {
        request = creationAnalysisRequest(draft);
      } catch (cause) {
        throw inputField(sourceField(), errorMessage(cause, "当前输入还不能用于整理，请检查后再试。"));
      }
      busy.value = true;
      analysisStartedAt.value = Date.now();
      analysisAbort = new AbortController();
      // Retain the last review until a fresh response is parsed and persisted.
      // A new observer identity also fences late results from another mount.
      const previewCopy = draft.analysis
        ? draft.previewJsonText ?? JSON.stringify(previewDefinition(), null, 2)
        : undefined;
      requestId = draft.requestId = randomId();
      step.value = "analysis";
      persist();
      if (request.description) {
        if (draft.speakingStyle?.trim())
          request.description +=
            "\n说话方式期望：" + draft.speakingStyle.trim();
        if (draft.coreValues?.trim())
          request.description += "\n核心价值观期望：" + draft.coreValues.trim();
        if (draft.worldSource) {
          // Worlds are Owner-held; a kept world may have no member character.
          const source =
            typeof client.ownerWorld === "function"
              ? await client.ownerWorld(draft.worldSource.worldId)
              : await client.catalogWorld(
                  draft.worldSource.fluctlightId,
                  draft.worldSource.worldId,
                );
          if (!savedCurrent(requestId)) return;
          const world = source.world || {};
          request.description +=
            "\n所选世界设定：" +
            JSON.stringify({
              name: world.name,
              body: {
                background: world.background,
                rules: world.rules,
                description: world.description,
                flavor: world.flavor,
                places: (source.places || []).map((place) => ({
                  name: place.name,
                  description: place.desc || place.description,
                  atmosphere: place.atmosphere,
                  floor: place.floor,
                })),
              },
            });
        } else if (draft.worldResourceId) {
          const world = await directory.publication(
            draft.worldResourceId,
            draft.worldResourceVersion,
          );
          if (!savedCurrent(requestId)) return;
          request.description +=
            "\n所选世界设定：" +
            JSON.stringify({ name: world.name, body: world.body });
        }
        if (new TextEncoder().encode(request.description).length > 60000)
          throw inputField(
            "bio",
            "描述与所选世界设定合计超过 60000 UTF-8 字节，请缩短描述后再整理。",
          );
      }
      const result = await directory.analyze(request, {
        signal: analysisAbort.signal,
      });
      if (attempt !== analysisEpoch) return;
      const analysis = parseCreationAnalysis(JSON.stringify(result)),
        saved = recovery.read();
      if (saved.requestId === requestId && saved.name?.trim())
        analysis.core_persona.identity.name = saved.name.trim();
      if (
        !checkpointCreationAnalysis(
          recovery,
          requestId,
          analysis,
          ownerCurrent,
          {previewCopy},
        ) ||
        !savedCurrent(requestId)
      )
        return;
      const checkpoint = recovery.read();
      Object.assign(draft, checkpoint);
      for (const key of ["previewDefinitionEdited", "previewJsonText", "previewJsonBase", "structureDraft", "relationshipPreviewSource"])
        if (!Object.hasOwn(checkpoint, key)) delete draft[key];
      draft.name = analysis.core_persona.identity.name || draft.name;
      initializePreview();
      step.value = "preview";
      persist();
    } catch (cause) {
      if (live() && attempt === analysisEpoch && !draftSaveError.value && (cause?.creationField || Object.keys(fieldErrors.value).length)) {
        if (cause?.creationField)
          fieldErrors.value = { ...fieldErrors.value, [cause.creationField]: cause.message };
        feedback.value = null;
        error.value = Object.values(fieldErrors.value)[0];
        step.value = "person";
        try { persist(); } catch { /* draftSaveError keeps the failed save visible. */ }
      } else if (live() && attempt === analysisEpoch) {
        let current = !requestId;
        try { current ||= savedCurrent(requestId); }
        catch {
          draftSaveError.value = true;
          step.value = "person";
          fail(cause);
          return;
        }
        if (current || draftSaveError.value) {
          step.value = "person";
          fail(cause);
          if (current) try { persist(); } catch { /* draftSaveError keeps the failed save visible. */ }
        }
      }
    } finally {
      if (live() && attempt === analysisEpoch) {
        busy.value = false;
        analysisStartedAt.value = null;
        analysisAbort = null;
      }
    }
  }
  function abortAnalysisObservation() {
    analysisEpoch++;
    analysisAbort?.abort();
    analysisAbort = null;
    busy.value = false;
    analysisStartedAt.value = null;
  }
  function cancelAnalysis() {
    if (
      !live() ||
      !busy.value ||
      step.value !== "analysis" ||
      draft.activatedId
    )
      return;
    try {
      if (!savedCurrent(draft.requestId)) return;
      abortAnalysisObservation();
      step.value = "person";
      draft.requestId = randomId();
      feedback.value = creationFeedback({code:"initialization_provider_cancelled"}, {mode:draft.mode});
      error.value = "已停止等待这次整理，原输入已保留。";
      persist();
    } catch (cause) {
      abortAnalysisObservation();
      step.value = "person";
      draftSaveError.value = true;
      fail(cause);
    }
  }
  function editAnalysisInput() {
    if (!live() || busy.value || pending.value || draft.activatedId) return false;
    step.value = "person";
    error.value = "";
    feedback.value = null;
    try { persist(); } catch { return false; }
    return true;
  }
  function reviewAnalysis() {
    if (!live() || busy.value || pending.value || draft.activatedId || !draft.analysis) return false;
    try {
      if (!savedCurrent(draft.requestId)) return false;
      const saved = recovery.read();
      if (saved.analysis?.analysis_id !== draft.analysis.analysis_id) return false;
      step.value = "preview";
      error.value = "";
      feedback.value = null;
      persist();
      return true;
    } catch (cause) {
      draftSaveError.value = true;
      fail(cause);
      return false;
    }
  }
  function persistPreview() {
    if (step.value !== "preview" || pending.value || draft.activatedId) return;
    draft.previewDraft = previewFields.value.map((f) => ({
      path: [...f.path],
      value: f.value,
    }));
    persist();
  }
  function applyPreview() {
    if (draft.mode === "blank") return;
    const changes = profileChanges(
      draft.analysis.core_persona,
      previewFields.value,
    );
    const next = applyProfileChanges(draft.analysis.core_persona, changes);
    draft.analysis = { ...draft.analysis, core_persona: next };
    draft.analysisText = JSON.stringify(draft.analysis, null, 2);
    draft.name =
      typeof next.identity?.name === "string" ? next.identity.name : "";
    draft.timezone =
      typeof next.identity?.timezone === "string" ? next.identity.timezone : "";
    draft.requestId = randomId();
    persist();
  }
  function previewDefinition() {
    if (!draft.analysis) return null;
    const value = clone(draft.analysis);
    value.core_persona = applyProfileChanges(
      value.core_persona,
      profileChanges(value.core_persona, previewFields.value),
    );
    delete value.analysis_id;
    delete value.correlation_id;
    return value;
  }
  function updatePreviewDefinition(value, { consumeJson = false } = {}) {
    if (
      !live() ||
      busy.value ||
      pending.value ||
      draft.activatedId ||
      step.value !== "preview" ||
      draft.mode === "blank"
    )
      return false;
    try {
      if (draft.previewJsonText !== undefined && !consumeJson)
        throw Error("请先应用或还原完整 JSON 修改，再编辑其他结构。");
      if (!value || typeof value !== "object" || Array.isArray(value))
        throw Error("完整设定须为 JSON 对象。");
      const source = draft.analysis;
      for (const key of ["analysis_id", "correlation_id", "schema_version"])
        if (Object.hasOwn(value, key) && value[key] !== source[key])
          throw Error("原分析来源和版本保持不变，请核对完整设定。");
      const next = parseCreationAnalysis(
        JSON.stringify({
          ...value,
          analysis_id: source.analysis_id,
          correlation_id: source.correlation_id,
          schema_version: source.schema_version,
        }),
      );
      draft.analysis = next;
      draft.previewDefinitionEdited = true;
      draft.name =
        typeof next.core_persona.identity.name === "string"
          ? next.core_persona.identity.name
          : "";
      draft.timezone =
        typeof next.core_persona.identity.timezone === "string"
          ? next.core_persona.identity.timezone
          : "";
      draft.analysisText = JSON.stringify(next, null, 2);
      draft.previewDraft = [];
      delete draft.previewJsonText;
      delete draft.previewJsonBase;
      draft.requestId = randomId();
      initializePreview();
      fieldErrors.value = {};
      error.value = "";
      feedback.value = null;
      persist();
      return true;
    } catch (cause) {
      fail(cause);
      return false;
    }
  }
  async function finishWorld() {
    const requestId = draft.requestId,
      fid = draft.activatedId;
    if (!fid || !live()) return;
    const current = () =>
      savedCurrent(requestId) && recovery.read().activatedId === fid;
    // The world comes first: persona preparation waits on the world binding,
    // while a group is only directory placement and must never block it.
    let result;
    try {
      result = await finishCreationWorld({
        client,
        recovery,
        storage,
        owner,
        ownerCurrent: current,
      });
    } catch (cause) {
      if (current()) {
        Object.assign(draft, recovery.read());
        draft.worldStepError = errorMessage(cause, "世界步骤未完成，原选择已保留。");
        persist();
      }
      throw cause;
    }
    if (!current() || result.stale) return;
    Object.assign(draft, recovery.read());
    if (result.configured) delete draft.worldStepError;
    else {
      draft.worldStepError = result.warning || "世界步骤未完成，原选择已保留。";
      error.value = draft.worldStepError;
    }
    persist();
    if (!draft.groupConfirmed) {
      try {
        await directory.move(fid, draft.activationGroupId || "");
        if (!current()) return;
        Object.assign(draft, recovery.read());
        draft.groupConfirmed = true;
        delete draft.groupStepError;
      } catch (cause) {
        if (!current()) return;
        Object.assign(draft, recovery.read());
        draft.groupStepError = errorMessage(cause, "分组未能确认，可稍后在角色目录调整。");
      }
      persist();
    }
  }
  async function activate(retry = false) {
    if (!live() || busy.value || draftSaveError.value) return;
    busy.value = true;
    error.value = "";
    feedback.value = null;
    try {
      if (!draft.activatedId) {
        let value;
        if (retry) value = activation.pending()?.value;
        else {
          if (draft.previewJsonText !== undefined)
            throw Error("请先应用或还原完整 JSON 修改，再确认创建。");
          applyPreview();
          if (!draft.name?.trim()) throw Error("请在资料预览中填写角色名字。");
          if (!draft.timezone?.trim())
            throw Error("请在资料预览中填写生活时区。");
          try {
            new Intl.DateTimeFormat("zh-CN", { timeZone: draft.timezone });
          } catch {
            throw Error("请选择有效的生活时区，也可以输入自定义时区后重新核对。");
          }
          const analysis =
            draft.includeGoals === false
              ? { ...draft.analysis, initial_goals: [], initial_intentions: [] }
              : draft.analysis;
          value = {
            body:
              draft.mode === "blank"
                ? {
                    requestId: draft.requestId,
                    initializationMode: "blank_slate",
                    name: draft.name.trim(),
                    initializationTimezone: draft.timezone,
                  }
                : analysisToActivation(
                    clone(analysis),
                    draft.name.trim(),
                    draft.requestId,
                    draft.timezone,
                  ),
            groupId: draft.groupId,
            worldResourceId: draft.worldResourceId,
            worldResourceVersion: draft.worldResourceVersion,
            useDefaultWorld: !!draft.useDefaultWorld,
            ...(draft.worldSource
              ? { worldSource: clone(draft.worldSource) }
              : {}),
          };
          // Every world choice is bound inside the creation transaction, so
          // persona preparation never waits on a later browser step.
          value.body = { ...value.body, ...activationWorldFields(draft) };
        }
        if (!value) throw Error("原创建请求尚未读取，请保留草稿核对。");
        const result = retry
          ? await activation.retry()
          : await activation.submit(clone(value));
        if (!savedCurrent(value.body.requestId)) return;
        Object.assign(draft, recovery.read());
        draft.activatedId = result.id;
        draft.activationDate ??= today(draft.timezone);
        persist();
      }
      step.value = "progress";
      persist();
      await finishWorld();
      if (live()) await refreshDirectory();
    } catch (cause) {
      if (
        live() &&
        !draft.activatedId &&
        !activation.pending() &&
        [400, 422].includes(cause?.status)
      ) {
        // A definitive pre-admission rejection is editable. Never discard an
        // unknown command outcome, which must keep its original identity.
        preserveRejectedPreview();
        invalidate();
        step.value = "person";
        persist();
      }
      const terminal =
        live() && !draft.activatedId && !activation.pending() && activationTerminalFailure(cause);
      fail(cause);
      if (terminal) {
        // A deterministic rejection released the original command: nothing was
        // created, so leave "progress" for the step that can fix the cause.
        pending.value = null;
        if (terminal.invalidateAnalysis) invalidate();
        step.value = terminal.step;
        persist();
        error.value = terminal.message;
        feedback.value = { ...(feedback.value || {}), message: terminal.message, code: terminal.code, retryable: false };
      }
    } finally {
      if (live()) {
        busy.value = false;
        pending.value = activation.pending();
        if (pending.value && !draft.activatedId) {
          step.value = "progress";
          persist();
        }
        if (draft.activatedId) await refreshProgress();
      }
    }
  }
  async function refreshProgress() {
    if (!live() || !draft.activatedId) return;
    const token = ++readEpoch,
      requestId = draft.requestId;
    syncRecoveryPending();
    try {
      const result = await readApprovedCreationProgress(client, clone(draft));
      if (!savedCurrent(requestId) || token !== readEpoch) return;
      progress.value = result;
      step.value = result.complete ? "complete" : "progress";
      persist();
    } catch (cause) {
      if (live() && token === readEpoch) fail(cause);
    }
  }
  function reanalyze() {
    try {
      if (busy.value || draft.activatedId) return;
      if (activation.pending()) activation.releaseRejected();
      pending.value = null;
      preserveRejectedPreview();
      step.value = "person";
      invalidate();
      error.value = "输入已保留，请重新整理并审阅。";
    } catch (cause) {
      fail(cause);
    }
  }
  function deferStage(stage) {
    if (!live() || busy.value || pending.value || !draft.activatedId) return false;
    const current = progress.value?.stages.find((entry) => entry.key === stage?.key);
    if (!current || current.key === 'world' || !['failed', 'blocked'].includes(current.state)) return false;
    const previous = draft.preparationDeferrals;
    try {
      // This is a display preference for leaving the wait, never task authority.
      draft.preparationDeferrals = {...previous, [current.key]: new Date().toISOString()};
      persist();
      return true;
    } catch (cause) {
      if (previous === undefined) delete draft.preparationDeferrals;
      else draft.preparationDeferrals = previous;
      fail(cause);
      return false;
    }
  }
  async function recoverStage(stage) {
    if (!live() || busy.value || !draft.activatedId) return;
    const fid = draft.activatedId,
      key = `fluctlight-creation:${owner}:${fid}:recover:${stage.key}`;
    let command;
    busy.value = true;
    try {
      if (
        stage.key === "persona" ||
        stage.personaCanRecover ||
        (stage.key === "world" &&
          recoveryPending.value.some(
            (entry) => entry.key === "world" && entry.original,
          ))
      ) {
        command = persistentCommand({
          key,
          storage: () => storage,
          execute: (value, idempotencyKey) =>
            client.recoverPersonaPreparation(fid, { ...value, idempotencyKey }),
        });
        if (command.pending()) await command.retry();
        else await command.submit({ expectedRevision: stage.revision });
      } else if (stage.key === "world") await finishWorld();
      else if (stage.key === "schedule") {
        command = persistentCommand({
          key,
          storage: () => storage,
          execute: (value, idempotencyKey) =>
            client.recoverInitialSchedule(fid, { ...value, idempotencyKey }),
        });
        if (command.pending()) await command.retry();
        else await command.submit({ reason: "恢复原角色的初始日程任务" });
      } else if (stage.key === "wardrobe") {
        command = persistentCommand({
          key,
          storage: () => storage,
          execute: (value, idempotencyKey) =>
            client.prepareInventory(fid, { ...value, idempotencyKey }),
        });
        if (command.pending()) await command.retry();
        else {
          const wardrobe = await client.wardrobe(fid);
          if (!live()) return;
          await command.submit({
            expectedRevision: wardrobe.revision,
            reason: "恢复原角色的初始穿搭准备",
          });
        }
      } else if (["reference", "sheet"].includes(stage.key)) {
        command = persistentCommand({
          key,
          storage: () => storage,
          execute: (value, idempotencyKey) =>
            client.generateVisualIdentity(fid, { ...value, idempotencyKey }),
        });
        if (command.pending()) await command.retry();
        else {
          const [identity, brief] = await Promise.all([
            client.visualIdentityManagement(fid),
            client.visualBrief(fid),
          ]);
          if (!live()) return;
          await command.submit({
            expectedVisualRevision: identity.current_revision,
            expectedBriefRevision: brief.revision,
            reason: "恢复原角色的形象准备",
            ...(identity.session?.status === "awaiting_review"
              ? { supersedeSessionId: identity.session.id }
              : {}),
          });
        }
      }
      error.value = "";
    } catch (cause) {
      if (live()) {
        feedback.value = null;
        error.value = errorMessage(
          cause,
          "本次恢复结果尚未确认，原请求已保留，可重新读取或重试。",
        );
      }
    } finally {
      if (live()) {
        busy.value = false;
        syncRecoveryPending();
        await refreshProgress();
      }
    }
  }
  async function reviewRejectedRecovery(entry) {
    if (!live() || busy.value || !draft.activatedId) return;
    const fid = draft.activatedId,
      requestId = draft.requestId,
      key = `fluctlight-creation:${owner}:${fid}:recover:${entry.key}`;
    const channel = persistentCommand({
      key,
      storage: () => storage,
      execute() {
        throw Error("此处只核对已拒绝的恢复提交。");
      },
    });
    busy.value = true;
    try {
      const original = channel.pending();
      if (!original?.rejection || original.attempts !== 1)
        throw Error("原恢复尚未确认无效果，请先核对原提交。");
      let actual;
      if (["world", "persona"].includes(entry.key)) {
        const detail = await client.detail(fid);
        actual = {
          current_revision: detail.current_revision,
          persona_preparation: detail.persona_preparation,
        };
      } else if (entry.key === "wardrobe") {
        const [preparation, wardrobe] = await Promise.all([
          client.inventoryPreparation(fid),
          client.wardrobe(fid),
        ]);
        actual = { preparation, revision: wardrobe.revision };
      } else if (["reference", "sheet"].includes(entry.key)) {
        const [identity, brief] = await Promise.all([
          client.visualIdentityManagement(fid),
          client.visualBrief(fid),
        ]);
        actual = { identity, brief };
      } else
        actual = await client.schedules(fid, {
          from: draft.activationDate,
          to: draft.activationDate,
        });
      if (
        !live() ||
        draft.activatedId !== fid ||
        draft.requestId !== requestId ||
        channel.pending()?.idempotencyKey !== original.idempotencyKey
      )
        return;
      recoveryReview.value = {
        fid,
        requestId,
        key,
        stageKey: entry.key,
        title: entry.title,
        idempotencyKey: original.idempotencyKey,
        original: clone(original.value),
        actual: clone(actual),
      };
      error.value = "";
    } catch (cause) {
      if (live()) fail(cause);
    } finally {
      if (live()) busy.value = false;
    }
  }
  async function confirmRejectedRecovery() {
    const review = recoveryReview.value;
    if (
      !live() ||
      busy.value ||
      !review ||
      draft.activatedId !== review.fid ||
      draft.requestId !== review.requestId
    )
      return;
    try {
      const channel = persistentCommand({
          key: review.key,
          storage: () => storage,
          execute() {
            throw Error("此处只解除已明确拒绝的原提交。");
          },
        }),
        original = channel.pending();
      if (
        original?.idempotencyKey !== review.idempotencyKey ||
        JSON.stringify(original.value) !== JSON.stringify(review.original)
      )
        throw Error("原恢复记录已变化，请重新读取核对。");
      channel.releaseRejected();
      recoveryReview.value = null;
      syncRecoveryPending();
      error.value = "";
      await refreshProgress();
    } catch (cause) {
      if (live()) fail(cause);
    }
  }
  async function reviewWorldSource() {
    if (!live() || busy.value) return;
    if (!draft.activatedId) {
      // Before creation there is no world binding to review; the original
      // create request is the only thing to confirm.
      error.value = pending.value
        ? "角色尚未建立，请先查询或重试原激活；世界选择会随原创建一起绑定。"
        : "角色尚未建立，请先完成创建；世界选择会随创建一起绑定。";
      return;
    }
    if (!hasRejectedWorldReuse()) {
      // Nothing was rejected: re-run the idempotent join/readback instead of
      // demanding a review that has no subject.
      busy.value = true;
      try {
        await finishWorld();
        if (live() && !draft.worldStepError) error.value = "";
      } catch (e) {
        fail(e);
      } finally {
        if (live()) {
          busy.value = false;
          await refreshProgress();
        }
      }
      return;
    }
    busy.value = true;
    try {
      worldSourceReview.value = await reviewWorldReuse({
        client,
        recovery,
        storage,
        owner,
        ownerCurrent: live,
      });
      error.value = "";
    } catch (e) {
      fail(e);
    } finally {
      if (live()) busy.value = false;
    }
  }
  function hasRejectedWorldReuse() {
    for (const name of ["shared-world-command", "reused-world-command"]) {
      const raw = storage.getItem(`fluctlight-creation:${owner}:${draft.activatedId}:${name}`);
      if (!raw) continue;
      try {
        if (JSON.parse(raw)?.rejection) return true;
      } catch {
        return true; // A damaged record goes through review, which reports it.
      }
    }
    return false;
  }
  async function confirmWorldSourceReview() {
    if (!live() || busy.value || !worldSourceReview.value) return;
    busy.value = true;
    try {
      confirmWorldReuse(
        { client, recovery, storage, owner, ownerCurrent: live },
        worldSourceReview.value,
      );
      Object.assign(draft, recovery.read());
      worldSourceReview.value = null;
      await finishWorld();
      error.value = "";
    } catch (e) {
      fail(e);
    } finally {
      if (live()) {
        busy.value = false;
        await refreshProgress();
      }
    }
  }
  function newDraft() {
    if (
      !live() ||
      busy.value ||
      !draft.activatedId ||
      pending.value ||
      recovery.archived
    )
      return false;
    recovery.clear();
    const next = recovery.read();
    for (const key of Object.keys(draft)) delete draft[key];
    Object.assign(draft, next);
    progress.value = null;
    step.value = "world";
    pending.value = null;
    previewFields.value = [];
    error.value = "";
    feedback.value = null;
    fieldErrors.value = {};
    worldSourceReview.value = null;
    recoveryPending.value = [];
    recoveryReview.value = null;
    persist();
    return true;
  }
  return {
    draft,
    step,
    busy,
    error,
    feedback,
    draftSaveError,
    fieldErrors,
    archived: !!recovery.archived,
    progress,
    previewFields,
    pending,
    live,
    persist,
    persistPreview,
    previewDefinition,
    updatePreviewDefinition,
    invalidate,
    selectWorld,
    selectExistingWorld,
    worldSourceReview,
    recoveryPending,
    recoveryReview,
    reviewRejectedRecovery,
    confirmRejectedRecovery,
    reviewWorldSource,
    confirmWorldSourceReview,
    changeMode,
    next,
    importFile,
    analyze,
    editAnalysisInput,
    reviewAnalysis,
    cancelAnalysis,
    useRejectedPreview,
    analysisStartedAt,
    activate,
    refreshProgress,
    deferStage,
    recoverStage,
    reanalyze,
    newDraft,
    dispose() {
      const current = savedCurrent(draft.requestId);
      if (step.value === "analysis") {
        abortAnalysisObservation();
        if (current) {
          step.value = "person";
          draft.requestId = randomId();
        }
      }
      if (current) persist();
      active = false;
      readEpoch++;
    },
  };
}
