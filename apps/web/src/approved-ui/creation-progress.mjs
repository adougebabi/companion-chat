import { readInitializationProgress } from "../v3/initialization-progress.mjs";
import { errorMessage } from "../v3/domain-presentation.mjs";
import { wardrobePreparationStage } from './wardrobe-preparation.mjs';
async function part(run) {
  try {
    return { state: "ready", value: await run() };
  } catch (error) {
    return { state: "unknown", error, errorMessage: errorMessage(error) };
  }
}
const failed = (status) =>
  ["failed", "cancelled", "dead_letter", "deadletter"].includes(status);
const statusOf = (status) =>
  failed(status)
    ? "failed"
    : ["running", "started", "generating", "character_sheet_pending"].includes(
          status,
        )
      ? "running"
      : "pending";
export async function readApprovedCreationProgress(client, draft) {
  const fid = draft.activatedId;
  const [visual, wardrobe, schedule, lifecycle, world,detail] = await Promise.all([
    readInitializationProgress(client, fid),
    part(() => client.inventoryPreparation(fid)),
    part(() =>
      client.schedules(fid, {
        from: draft.activationDate,
        to: draft.activationDate,
      }),
    ),
    part(() => client.lifecycleDiagnostics({ fluctlightId: fid, limit: 100 })),
    part(() => client.world(fid)),
    part(() => client.detail(fid)),
  ]);
  const identity =
      visual.identity.state === "ready" ? visual.identity.value : null,
    session = identity?.session,
    waitingForReview = session?.status === "awaiting_review",
    task = visual.task.state === "ready" ? visual.task.value : null,
    visualState = statusOf(session?.status || task?.status),
    visualReason =
      failed(session?.status) || failed(task?.status)
        ? errorMessage(
            {
              code:
                session?.error_code ||
                session?.last_error ||
                task?.lastError ||
                task?.error_code,
            },
            "形象准备尚未完成，请检查图片服务后恢复。",
          )
        : visual.identity.state === "failed"
          ? visual.identity.message
          : "";
  const avatarGeneration = visual.avatar.value?.generation,
    sheetReview = identity?.generated_reviews?.character_sheet;
  const [reference, sheet, generatedAvatar] = await Promise.all([
    identity?.canonical_asset_id
      ? part(() => client.ownerMediaAsset(identity.canonical_asset_id, fid))
      : null,
    identity?.character_sheet_asset_id
      ? part(() =>
          client.ownerMediaAsset(identity.character_sheet_asset_id, fid),
        )
      : null,
    avatarGeneration?.status === "accepted" && avatarGeneration.candidate_asset_id
      ? part(() => client.ownerMediaAsset(avatarGeneration.candidate_asset_id, fid))
      : null,
  ]);
  const imageStage = (key, title, asset) => ({
    key,
    title,
    state: asset?.value?.readable
      ? "ready"
      : asset?.state === "unknown"
        ? "unknown"
        : visual.identity.state === "failed"
          ? "unknown"
          : key === "sheet" && sheetReview?.status === "failed"
            ? "failed"
            : key === "sheet" && sheetReview?.status === "awaiting_review"
              ? "pending"
          : visualState,
    note: asset?.value?.readable
      ? "已读回可以显示的图片"
      : asset?.errorMessage || (key === "sheet" && sheetReview?.status === "awaiting_review" ? "角色设定图已生成，等待人工审核。" : "") || visualReason || (waitingForReview
        ? key === "reference"
          ? "当前候选等待明确评审；接受后才会成为规范参考。"
          : "等待候选被接受后，继续准备角色设定图。"
        : "等待实际图片任务与产物"),
    href: `#/c/${encodeURIComponent(fid)}/media/identity`,
    linkLabel: (waitingForReview || (key === "sheet" && sheetReview?.status === "awaiting_review")) && !asset?.value?.readable && asset?.state !== "unknown"
      ? "前往审阅候选" : undefined,
    configSection: "图片（ComfyUI）",
    retryable: visualState === "failed" && !!identity,
  });
  const scheduleTask = lifecycle.value?.workflowIntents
      ?.filter((t) => t.intentType === "schedule.current_day")
      .sort(
        (a, b) =>
          Date.parse(b.createdAt || b.startedAt || 0) -
          Date.parse(a.createdAt || a.startedAt || 0),
      )[0],
    accepted = schedule.value?.days?.find(
      (d) => d.local_date === draft.activationDate,
    )?.schedule;
  const preparation = wardrobe.value;
  const wardrobeTask=preparation?.task_id&&typeof client.diagnosticTask==='function'&&(['failed','cancelled','dead_letter'].includes(preparation.status)||preparation.can_recover)?await part(async()=>{const value=await client.diagnosticTask(preparation.task_id);if(value.task_id!==preparation.task_id||value.fluctlight_id&&value.fluctlight_id!==fid)throw Error('任务记录与当前初始衣柜范围不匹配。');return value;}):null;
  const persona=detail.value?.persona_preparation;
  const stages = [
    {
      key: "analysis",
      title: draft.mode === "blank" ? "确认空白角色资料" : "整理人物设定",
      state: "ready",
      note:
        draft.mode === "blank"
          ? "使用服务端空白初始设定"
          : "已确认本次审阅的资料",
    },
    worldStage(draft, world, detail, persona),
    wardrobePreparationStage(preparation,wardrobe.errorMessage,wardrobeTask?.value),
    imageStage("reference", "形象参考图", reference),
    imageStage("sheet", "角色设定图", sheet),
    {
      key: "avatar",
      title: "显示头像",
      state:
        visual.avatar.state === "failed"
          ? "unknown"
          : generatedAvatar?.value?.readable
            ? "ready"
            : generatedAvatar?.state === "unknown"
              ? "unknown"
              : avatarGeneration?.status === "failed"
                ? "failed"
                : avatarGeneration?.status === "generating"
                  ? "running"
                  : "pending",
      note:
        visual.avatar.state === "failed"
          ? visual.avatar.message
          : generatedAvatar?.value?.readable
            ? "已读回通过审核的独立头像"
            : avatarGeneration?.status === "awaiting_review"
              ? "头像已生成，等待人工审核。"
              : avatarGeneration?.status === "failed"
                ? "头像生成未完成，请查看头像页面。"
                : generatedAvatar?.errorMessage || "等待独立头像生成并审核",
      href: `#/c/${encodeURIComponent(fid)}/media/${avatarGeneration?.status === "awaiting_review" ? "identity" : "avatar"}`,
      linkLabel: avatarGeneration?.status === "awaiting_review" ? "前往审核头像" : undefined,
      configSection: "图片（ComfyUI）",
    },
    {
      key: "schedule",
      title: "初始日程",
      state: accepted
        ? "ready"
        : schedule.state === "unknown"
          ? "unknown"
          : statusOf(scheduleTask?.status),
      note: accepted
        ? "已读回这一天的日程"
        : schedule.errorMessage || failed(scheduleTask?.status)
          ? schedule.errorMessage ||
            errorMessage(
              { code: scheduleTask?.lastError },
              "日程准备未完成，请查看原任务并恢复。",
            )
          : "等待已登记的日程任务",
      href: scheduleTask
        ? "#/diag/task/" + encodeURIComponent(scheduleTask.intentId)
        : undefined,
      configSection: "模型用途",
      retryable: !accepted && failed(scheduleTask?.status),
    },
  ];
  // Backend bootstrap is serial: persona -> wardrobe -> schedule -> images.
  // A missing renderer must not hold non-image life preparation indefinitely.
  stages.splice(3, 0, stages.pop());
  let blocker;
  for (const stage of stages) {
    if (blocker && stage.state === 'pending') {
      stage.state = 'blocked';
      stage.blockedBy = blocker.key;
      stage.note = `等待恢复「${blocker.title}」，此环节尚未开始。`;
      stage.retryable = false;
    }
    if (!blocker && stage.state === 'failed') blocker = stage;
  }
  return {
    fid,
    stages,
    complete: stages.every((s) => s.state === "ready"),
    blocker,
    visual,
    wardrobe,
    wardrobeTask,
    schedule,
    world,
  };
}

// The world binding gates persona preparation. Each blocker is reported as
// it actually is, so a failed world/group step is never hidden behind a
// generic "waiting for persona" message.
function worldStage(draft, world, detail, persona) {
  const base = {
    key: "world",
    title: "创建角色与生活世界",
    personaCanRecover: !!persona?.can_recover,
    revision: detail.value?.current_revision,
  };
  if (world.state === "unknown" || detail.state === "unknown")
    return { ...base, state: "unknown", note: world.errorMessage || detail.errorMessage, retryable: true };
  const boundWorld = typeof world.value?.world?.id === "string" ? world.value.world.id.trim() : "";
  const groupNote = draft.groupStepError ? `分组未确认：${draft.groupStepError}` : "";
  if (!boundWorld)
    return {
      ...base,
      state: draft.worldStepError ? "failed" : "pending",
      note: draft.worldStepError
        ? `尚未加入生活世界：${draft.worldStepError}`
        : "尚未加入生活世界；人格资料整理会在加入世界后开始。",
      retryable: true,
    };
  const worldName = world.value?.world?.name ? `已加入「${world.value.world.name}」。` : "已加入生活世界。";
  const status = persona?.status, intent = persona?.intent_status, code = persona?.error_code;
  if (status === "failed")
    return { ...base, state: "failed", note: `${worldName}人格资料整理未完成${code ? `（${code}）` : ""}，可恢复后继续准备。`, retryable: !!persona?.can_recover };
  if (status === "ready")
    return { ...base, state: "ready", note: groupNote || "以实际加入或选用的世界为准", retryable: false };
  if (status === "running" || intent === "retry")
    return {
      ...base,
      state: "running",
      note: intent === "retry"
        ? `${worldName}人格资料整理遇到问题，正在自动重试${code ? `（${code}）` : ""}。`
        : `${worldName}正在后台整理人格资料。`,
      retryable: false,
    };
  return { ...base, state: "pending", note: `${worldName}等待后台开始整理人格资料。${groupNote}`, retryable: false };
}
