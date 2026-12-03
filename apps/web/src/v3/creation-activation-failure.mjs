import {deterministicCommandFailure} from './providers/persistent-command.mjs';

// Activation replays are idempotent on the server: replaying a committed
// creation returns that character. These codes therefore prove the original
// request never took effect and never will, so its pending identity is released.
export const ACTIVATION_TERMINAL_CODES=Object.freeze([
 'initial_world_not_found','initial_world_template_not_found','world_choice_required','initial_world_choice_invalid',
 'activation_analysis_conflict','activation_request_conflict',
]);
const worldCodes=new Set(['initial_world_not_found','initial_world_template_not_found','world_choice_required','initial_world_choice_invalid']);
const messages={
 initial_world_not_found:'所选的生活世界已不存在，角色尚未创建。请返回世界步骤选择其他世界后再创建。',
 initial_world_template_not_found:'所选的世界底稿已不存在或已停用，角色尚未创建。请返回世界步骤选择其他世界后再创建。',
 world_choice_required:'已经有生活世界了，角色尚未创建。请返回世界步骤明确选择加入哪个世界。',
 initial_world_choice_invalid:'生活世界的选择不完整，角色尚未创建。请返回世界步骤重新选择。',
 activation_analysis_conflict:'这份人物分析已用于创建其他角色，本次未创建角色。原输入已保留，请重新整理后再创建。',
 activation_request_conflict:'原创建请求与当前内容不一致，本次未创建角色。请核对资料预览后重新创建。',
};

// Returns how the wizard recovers from a deterministic activation failure, or
// null when the outcome is still unknown and the original command must replay.
export function activationTerminalFailure(error){
 if(!deterministicCommandFailure(error,ACTIVATION_TERMINAL_CODES))return null;
 const code=typeof error?.code==='string'?error.code:'';
 return {
  code,
  step:worldCodes.has(code)?'world':code==='activation_request_conflict'?'preview':'person',
  invalidateAnalysis:code==='activation_analysis_conflict',
  message:messages[code]||'这次创建无法完成，角色尚未创建。原输入已保留，请核对后重新创建。',
 };
}

// Every world choice travels with activation so the server binds it inside the
// creation transaction; persona preparation never waits on a later browser step.
export function activationWorldFields(draft){
 if(draft?.worldSource?.worldId)return {worldId:draft.worldSource.worldId};
 if(draft?.useDefaultWorld)return draft.worldChoiceConfirmed?{useDefaultWorld:true}:{};
 if(draft?.worldResourceId&&draft?.worldResourceVersion)return {worldResourceId:draft.worldResourceId,worldResourceVersion:draft.worldResourceVersion};
 return {};
}
