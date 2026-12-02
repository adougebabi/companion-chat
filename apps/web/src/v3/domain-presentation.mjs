import {enumLabel} from '../lib/fluctlight-display.ts';
const states={cancel_requested:'正在取消',passed:'检查通过',reviewing:'审核中',fulfilled:'已交付',missing:'尚未建立',not_configured:'尚未配置',source_unavailable:'来源暂不可用',available:'可使用',initial_saved:'首次保存',idle:'等待新的经历',dead_letter:'重试已用尽，需要处理',retry:'等待重试',planned:'计划',scheduled:'已安排',started:'已开始',running:'执行中',submitting:'正在提交',reviewed_ready:'已核对，等待交付',submission_unknown:'接单状态待人工核对',queued:'排队中',ready:'已就绪',failed:'执行失败',no_op:'本次无新增操作',completed_noop:'本轮结束，无新增操作',awaiting_review:'等待人工评审',awaiting_trigger:'等待触发条件',retry_wait:'等待重试',blocked:'暂时受阻',skipped:'已跳过，未完成验证',succeeded:'已完成',processing:'处理中',due:'待执行',in_progress:'正在执行',qualified:'已具备执行条件',not_required:'本次无需执行',vision_disabled:'视觉检验未启用',goal_created:'目标已创建','goal created':'目标已创建',goal_updated:'目标已更新','goal updated':'目标已更新',source_review:'初始化来源审查',reviewed:'已审查',retained:'已保留',rejected:'未采纳',adopted:'已采纳',accepted:'已接受',pending:'等待处理'};
const kinds={studio:'创作内容生成','persona.compile':'人格资料整理',persona_compile:'人格整理',activity_resolution:'活动判定',conversation_daily_memory_intent:'每日记忆整理',conversation_segment_intent:'对话片段整理',cognition_intent:'回应处理',schedule_intent:'今日日程准备',reflection_intent:'回顾与自我认识',visual_identity_intent:'人物形象准备',wake_up_intent:'日常唤醒',wardrobe_initialize:'初始穿搭准备',persona_compilation:'人格资料整理',wardrobe_preparation:'初始穿搭准备',schedule_generation:'日程生成',conversation_summary:'累计对话摘要',conversation_segment:'对话片段归纳',conversation_daily_memory:'每日对话归纳',cognition:'回应处理',wardrobe:"穿搭准备",cognitive_assessment:'认知分析',media_prompt:'图像提示整理',takeover_judge:'人格接管判断',visual_identity_patch:'视觉身份修正',initialization:'人物初始化',visual_identity:'形象准备',schedule:'日程安排',wake_up:'日常唤醒',reflection:'回顾与自我认识',goal:'目标评估',goal_planner:'目标规划',media:'媒体生成',conversation:'交流处理',conversation_reply:'交流表达',generic_llm:'认知与通用分析',embedding:'记忆向量',vision_understanding:'视觉理解'};
const names={'reply.media_delivery.checked':'回复发送前的图片状态检查','studio.generate':'创作内容生成',"world.events.generate":"世界事件时钟",'diary.generate':'日记生成','schedule.owner':'日程安排请求','wardrobe.initialize':'初始穿搭准备',moment_suggestion:'动态发布建议',media_generate:'图片生成请求',item_photo:'物品图片请求',wardrobe_wear:'换装请求',item_use:'物品使用请求',schedule_item_suggestion:'日程建议',promise:'约定提议',promise_reschedule:'约定改期',inventory_borrow:'物品借入请求',inventory_return:'物品归还请求',inventory_remove:'脱下衣物请求',inventory_outfit:'穿搭应用请求','schedule.current_day':'今日日程准备','wake_up.current':'日常唤醒','reflection.run':'回顾与自我认识','goal.evaluate':'目标进展评估','goal.plan':'独立目标规划','visual_identity.initialize':'人物形象准备','media.generate':'媒体生成'};
const phases={dispatched:'已交给执行器',activity_started:'开始执行',completed:'本轮已完成',completed_noop:'本轮结束，无新增操作',failed:'执行失败',cancelled:'已取消',retry_scheduled:'已安排重试',started:'已开始',queued:'排队中',continued:'继续处理',scheduled:'已安排',paused:'已暂停',resumed:'已恢复'};
export function stateLabel(value,fallback='状态待确认'){
 if(!value)return fallback;
 if(states[value])return states[value];
 if(typeof value==='string'&&states[value.toLowerCase()])return states[value.toLowerCase()];
 const common=enumLabel(value);if(common!=='未分类')return common;
 if(typeof value==='string'){const normalized=enumLabel(value.toLowerCase());if(normalized!=='未分类')return normalized;}
 return /[\u3400-\u9fff]/u.test(String(value))?String(value):fallback;
}
export function domainName(value,fallback='运行记录'){
 if(!value)return fallback;
 if(names[value])return names[value];if(kinds[value])return kinds[value];
 if(states[value])return states[value];
 if(typeof value==='string'&&states[value.toLowerCase()])return states[value.toLowerCase()];
 const parts=String(value).replace(/^lifecycle\./,'').split('.');
 if(kinds[parts[0]])return [kinds[parts[0]],phases[parts.slice(1).join('.')]||phases[parts.at(-1)]].filter(Boolean).join(' · ');
 return /[\u3400-\u9fff]/u.test(String(value))?String(value):fallback;
}

const visualStages={session_created:'生成任务已登记',seed_requested:'正在整理外观设定',seed_ready:'外观设定已整理',image_requested:'正在生成候选图',image_ready:'候选图已生成',vision_requested:'正在检查形象一致性',vision_ready:'形象检查已返回',patch_requested:'正在整理修正',patch_ready:'修正内容已准备',regenerate:'正在重新生成',accepted:'规范参考图已接受',character_sheet_requested:'正在生成角色设定图',character_sheet_ready:'角色设定图已生成',completed:'视觉准备已完成',failed:'本次生成失败'};
export function visualStageLabel(value,fallback='生成阶段记录'){return visualStages[value]||fallback;}

export const errorRecordTitle='原始错误记录（诊断）';
export const olderHistoryReadMessage='更早的对话记录暂时无法读取，请重试。';

// Error.message and Error.stack are own properties but are not enumerable.
export function errorRecord(error){return captureError(error,new WeakSet());}
function captureError(error,seen){
 if(error==null||error==='')return null;
 if(typeof error!=='object')return {message:String(error)};
 if(seen.has(error))return {name:error.name,message:error.message,circular_cause:true};
 seen.add(error);
 const keys=Object.getOwnPropertyNames(error);
 if(!keys.length&&!error.name)return null;
 const value={...Object.fromEntries(keys.map(key=>[key,error[key]])),name:error.name,message:error.message,stack:error.stack,code:error.code};
 if(error.cause!=null)value.cause=captureError(error.cause,seen);
 return value;
}
export function feedbackDiagnostic(cause){
 return {name:cause?.name,code:cause?.code,status:cause?.status,message:String(cause?.message??cause??''),requestId:cause?.requestId??cause?.details?.request_id,correlationId:cause?.correlationId??cause?.details?.correlation_id,stack:cause?.stack};
}
export function readErrorMessage(error, fallback='读取失败，请稍后重试。'){
 return presentError(error,fallback,true);
}
export function errorMessage(error, fallback='操作未完成，请稍后重试。') {
 return presentError(error,fallback,false);
}
function presentError(error,fallback,reading) {
 const text=String(error?.message ?? error ?? ''), code=String(error?.code ?? '');
 const source=code+' '+text;
 if(code==='browser_request_timeout')return reading||error?.details?.method==='GET'?'读取超时，请稍后重试。':'提交等待超时，结果尚未确认，请先核对原提交结果。';
 if(/diagnostic_debug_read_disabled|FLUCTLIGHT_DIAGNOSTIC_DEBUG_READ/.test(source))return '诊断读取未开启，需要管理员在服务端开启后再查看。';
 if(reading){
  if(error?.status===401||code==='unauthorized')return '登录状态已失效，请重新登录后再读取。';
  if(error?.status===403||code==='forbidden')return '当前账户没有读取此内容的权限。';
  if(error?.status===408||error?.status===504||/request_timeout|gateway_timeout|context deadline exceeded|timed? ?out|TimeoutError/i.test(source))return '读取超时，请稍后重试。';
 }
 if(/persona_preparation_failed/.test(source))return '人格资料准备失败，暂时无法聊天。请继续准备人格，完成后再发送；当前输入会保留。';
 if(/persona_preparation_pending/.test(source))return '人格资料正在准备，完成后即可聊天。当前输入会保留，请稍后重新读取准备状态。';
 if(/direct_media_delivery_unresolved|direct_media_delivery_unverified|direct_media_delivery_stale/.test(source))return '回复未发送：图片发送状态与回复内容未能通过核对。请查看被拦内容、判断依据和实际图片记录后重试。';
 if(/direct_media_delivery_check_failed/.test(source))return '回复未发送：图片发送状态检查失败，原消息已保留。';
 if(/direct_media_reply_stalled|direct_reply_arguments_unresolved/.test(source))return '回复未发送：模型多次未能完成回复处理，已停止重复尝试。请查看本次运行。';
 if(/conversation_reply_retry_unavailable/.test(source))return '这条回复当前无法补发，请查看原回合状态。';
 if(/adk_run_failed|agent_run_failed/.test(source))return '回复处理失败；模型生成内容或任务结束不代表消息已发送。请查看同一回合的失败环节。';
 if(/vision_disabled/.test(source))return '视觉理解未启用；候选图片已保存，尚未经视觉检验。请到设置开启视觉理解并选择独立视觉模型，或提交人工评审。';
 if(/diary_model_snapshot_missing/.test(source))return '旧日记任务未记录原模型配置，未继续生成。已保存的素材和阶段结果仍在，可核对模型设置后重试。';
 if(/diary_model_snapshot_invalid/.test(source))return '日记任务的模型配置快照无法核对，未继续生成。请查看运行记录并核对模型设置。';
 if(/studio_model_snapshot_missing/.test(source))return '旧创作任务未记录原模型配置，未继续生成。原草稿和已完成结果仍在，可核对模型设置后重试。';
 if(/studio_model_snapshot_invalid/.test(source))return '创作任务的模型配置快照无法核对，未继续生成。请查看运行记录并核对模型设置。';
 const providerRole=source.match(/provider role ([\w.-]+) (unavailable|preflight failed)/);
 if(/initialization_role_unconfigured|wardrobe_provider_unconfigured/.test(source)||providerRole){
  const model=({generic_llm:'通用模型',cognitive_assessment:'通用模型',initialization:'通用模型',conversation_reply:'聊天回复模型',vision_understanding:'视觉理解模型',embedding:'记忆检索模型'})[providerRole?.[1]]||'任务需要的通用模型';
  const reason=providerRole?.[2]==='preflight failed'?/timeout|deadline exceeded/.test(source)?'连接检查超时':'连接检查未通过':'尚未就绪';
  return model+reason+'。请核对模型用途和服务连接，原资料与已完成步骤会保留。';
 }
 if(/media_subject_not_authorized/.test(source))return '图片中的人物范围未通过校验，生成尚未开始。请核对原任务中的人物引用后恢复。';
 if(/media_prompt_reference_forbidden/.test(source))return '模型给出的参考图引用不适用于本次任务，尚未提交渲染。';
 if(/media_workflow_unclassified_lora_forbidden/.test(source))return '工作流中有 LoRA 未分类或不适用于本次图片，尚未提交渲染。请核对启用的槽位和分类。';
 if(/memory_embedding_unconfigured/.test(source))return '记忆正文已保存；尚未配置记忆检索向量模型，向量索引未完成。请到模型用途配置后恢复原任务。';
 if(/structured_response_truncated/.test(source))return '模型以长度终止状态结束了本次处理，完整结果尚未确认，请查看原任务后重试。';
 if(/\b(?:INSERT|UPDATE|SELECT|DELETE|SQLSTATE|constraint|pgconn)\b|fluctlight_wardrobe_|outfit_item_insert_failed/.test(source))return '服装或搭配的保存没有完成，请重新读取衣柜后再试；详细原因已保留在运行诊断。';
 if(/gateway_timeout|\b524\b/.test(source))return '模型中转服务等待超时，请检查模型通道后重试。原消息和提交记录已保留。';
 if(error?.status===401||/\b401\b|invalid_password|invalid_credentials/.test(source))return '登录未成功，请检查密码并重新登录。';
 if(error?.status===403||/\b403\b|forbidden/.test(source))return '当前账户没有执行此操作的权限。';
 if(error?.status===404||/resource not found|could not be read|not_found/.test(source))return '没有找到这条记录，请返回列表核对。';
 if(code==='resource_referenced')return '这条记录已有资料或历史引用，暂不能移除。请保留原记录并核对引用来源。';
 if(code==='domain_plugin_disabled')return '该能力已停用，新请求未受理。可在管理中心的能力插件设置中启用。';
 if(error?.status===409||/current_facts_stale|actor_context_stale|version_conflict|revision_conflict|resource revision conflict/.test(source))return '资料版本已变化，草稿已保留，请重新读取后核对。';
 if(/prompt_(?:required_|context_|tool_result_)?budget_exceeded/.test(source))return '要读取的资料超过模型输入上限，请在模型设置核对可用上下文。';
 if(/adk_final_(?:output|repair)|structured_response_invalid/.test(source))return '模型返回的内容格式不完整，请检查模型服务后重试。';
 if(/context canceled|context_cancelled|request_cancelled/.test(source))return '本次处理已中断，请刷新进度确认结果。';
 if(/request_timeout|context deadline exceeded|timed? ?out|TimeoutError/.test(source))return '模型服务响应超时。原消息和提交记录已保留，请刷新进度或检查模型服务。';
 if(code==='history_temporarily_unavailable')return olderHistoryReadMessage;
 if(/request_failed|Failed to fetch|NetworkError|fetch failed|unavailable/.test(source))return '服务暂时无法连接，请稍后重新读取。';
 if(/[\u3400-\u9fff]/u.test(text)){
  const hasErrorTrace=/\b[\w.]*(?:Error|Exception)\b|(?:^|\n)\s*at\s/i.test(text);
  const hasAddress=/\b[a-z][a-z\d+.-]*:\/\/|\b(?:localhost|[\w.-]+\.(?:local|internal)|(?:\d{1,3}\.){3}\d{1,3})\b|\b[\w.-]+:\d{2,5}\b/i.test(text);
  const hasEnvironmentName=/\b[A-Z][A-Z0-9]*_[A-Z0-9_]+\b/.test(text);
  const hasCode=code&&text.includes(code);
  if(hasErrorTrace||hasAddress||hasEnvironmentName||hasCode||(reading&&error?.name==='BrowserApiError'))return fallback;
  const namedField=/\b[a-z][a-z0-9]*_[a-z0-9_]+\b/gi;
  return reading&&namedField.test(text)?fallback:text.replace(namedField,'（详情见技术记录）');
 }
 return fallback;
}
