import {catalogLabel} from '../v3/runtime-catalog.mjs';
// Read-only projection of the Core `failure_diagnosis` (latest failed ADK
// termination of the task's correlation) and of per-call Tool summaries.
// Codes and Core-authored feedback only; no prompts, responses or arguments.

const stopReasons={
 direct_reply_arguments_unresolved:'聊天回复连续多次没有通过校验，系统已停止重复尝试',
 direct_media_reply_stalled:'图片回复连续多次没有完成，系统已停止重复尝试',
 tool_progress_stalled:'模型反复调用工具但没有推进，系统已停止重复尝试',
 tool_discovery_no_progress:'模型反复查询可用工具但没有推进，系统已停止重复尝试',
 reply_media_no_progress:'图片回复没有进展，系统已停止重复尝试',
 tool_call_invalid:'模型返回的工具调用格式无法解析',
 adk_final_message_empty:'模型返回的内容为空',
 adk_final_output_invalid:'模型最终输出没有通过格式校验',
 adk_final_repair_invalid:'模型修正后的输出仍没有通过格式校验',
 structured_response_invalid:'模型输出无法解析',
 structured_response_truncated:'模型输出因长度限制被截断',
 request_timeout:'模型服务响应超时',
 reply_gateway_timeout:'模型中转服务等待超时',
 provider_gateway_timeout:'模型中转服务等待超时',
 request_cancelled:'本次处理被中断',
 provider_request_failed:'模型服务请求失败',
 provider_unavailable:'模型服务暂时不可用',
 provider_rate_limited:'模型服务限流',
 provider_overloaded:'模型服务过载',
 agent_run_failed:'模型处理失败（未记录更具体的原因）',
 adk_run_failed:'模型处理失败（未记录更具体的原因）',
};
const attemptReasons={
 invalid_arguments:'参数校验不通过',
 direct_reply_decision_invalid:'回复决定没有通过校验',
 direct_reply_decision_required:'缺少回复决定',
 capability_not_installed:'调用了未安装的工具',
 capability_unknown:'调用了不存在的工具',
 capability_not_authorized:'调用了本次不允许使用的工具',
 domain_plugin_disabled:'调用的能力已停用',
 tool_progress_stalled:'工具调用没有推进',
 life_context_stale:'生活状态已变化，需要重新读取',
 request_timeout:'工具执行超时',
 timeout:'工具执行超时',
 cancelled:'工具执行被中断',
 rejected:'工具调用被拒绝',
 failed:'工具执行失败',
};
const stageLabels={termination:'模型工具循环',provider_boundary:'模型输出校验'};

function own(map,key){return typeof key==='string'&&Object.hasOwn(map,key)?map[key]:'';}

/** Turn Core's English schema feedback into a readable Chinese hint. */
export function attemptDetailText(detail){
 if(typeof detail!=='string'||!detail.trim())return '';
 const text=detail.trim();
 let match=/^required field "([^"]+)"/.exec(text);if(match)return `缺少必填字段 ${match[1]}`;
 match=/^field "([^"]+)"\s*(.*)$/.exec(text);if(match)return `字段 ${match[1]} 不符合要求${match[2]?`（${match[2]}）`:''}`;
 if(/unexpected argument field/.test(text))return '包含工具未定义的字段';
 if(/arguments do not match tool schema/.test(text))return '参数与工具格式不符';
 if(/^arguments must be/.test(text)||/arguments_(?:invalid|json)/.test(text))return '参数不是有效的 JSON 对象';
 if(text.startsWith('{')){try{const value=JSON.parse(text);if(typeof value?.field==='string')return `字段 ${value.field} 不符合要求`;}catch{/* keep raw */}}
 return '';
}

export function toolProblemCode(tool){
 if(!tool||typeof tool!=='object')return '';
 if(['failed','rejected','cancelled','timeout'].includes(tool.status))return tool.error_code||tool.status;
 if(tool.status==='handled')return tool.warning_code||tool.error_code||'';
 return '';
}

export function attemptReason(code){
 return own(attemptReasons,code)||own(stopReasons,code)||(code?'未通过（原因代码见原始错误）':'未通过');
}

function stepTitle(capability){
 if(!capability)return '工具调用';
 const label=catalogLabel('tool',capability);
 return label&&label!==capability?label:'工具调用';
}
function stepLabel(capability){
 const title=stepTitle(capability);
 return capability&&title!=='工具调用'?`${title}（${capability}）`:capability||title;
}

/** @returns {null|{stop:string,code:string,stage:string,step:string,title:string,attempts:Array<{key:string,title:string,label:string,step:string,reason:string,hint:string,detail:string,code:string,modelSequence:number|null}>,summary:string,raw:any}} */
export function taskFailureDiagnosis(task){
 const raw=task?.failure_diagnosis;
 if(!raw||typeof raw!=='object')return null;
 const code=(typeof raw.reason==='string'&&raw.reason&&!['adk_run_failed','agent_run_failed'].includes(raw.reason)?raw.reason:'')||task?.source?.error_code||task?.error_code||raw.reason||'';
 const stop=own(stopReasons,code)||(code?'模型处理失败':'模型处理失败（未记录原因）');
 const results=Array.isArray(raw.failed_tool_results)?raw.failed_tool_results.filter(item=>item&&typeof item==='object'):[];
 const attempts=results.map((item,index)=>{
  const step=stepLabel(item.capability),hint=attemptDetailText(item.detail);
  return {key:item.call_id||String(index),title:stepTitle(item.capability),label:Number.isInteger(item.attempt)?`第 ${item.attempt} 次尝试`:`记录 ${index+1}`,step,reason:attemptReason(item.code),hint,detail:typeof item.detail==='string'?item.detail:'',code:typeof item.code==='string'?item.code:'',modelSequence:Number.isInteger(item.model_sequence)?item.model_sequence:null};
 });
 const last=attempts.at(-1);
 const step=last?.step||own(stageLabels,raw.stage)||'模型处理',title=last?.title||own(stageLabels,raw.stage)||'模型处理';
 const lastText=last?`${last.label}：${last.reason}${last.hint?`，${last.hint}`:''}`:'';
 // The summary is also shown on business surfaces: human labels only.
 const summary=[stop,last?`失败步骤：${title}`:'',lastText].filter(Boolean).join('；')+'。';
 return {stop,code,stage:own(stageLabels,raw.stage)||'',step,title,attempts,summary,raw};
}

/** Tool results of one physical call that did not complete. */
export function callToolProblems(call){
 const tools=Array.isArray(call?.tool_summaries)?call.tool_summaries:[];
 return tools.map(tool=>({tool,code:toolProblemCode(tool)})).filter(row=>row.code).map(({tool,code})=>({key:tool.call_id||code,step:stepLabel(tool.capability),reason:attemptReason(code),hint:attemptDetailText(tool.detail),detail:typeof tool.detail==='string'?tool.detail:'',code}));
}
