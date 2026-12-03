import {errorMessage} from './domain-presentation.mjs';
const diagnosticWord = value => typeof value === 'string' && /^[a-z][a-z0-9_]{0,95}$/.test(value) ? value : null;
const diagnosticPath = value => typeof value === 'string' && value.length <= 512 && /^[a-z_][a-z0-9_]*(?:\.[a-z_][a-z0-9_]*|\[\d+\])*$/.test(value) ? value : null;
const diagnosticCorrelation = value => typeof value === 'string' && /^[a-zA-Z0-9][a-zA-Z0-9:._-]{0,199}$/.test(value) ? value : null;
const object = value => value && typeof value === 'object' && !Array.isArray(value) ? value : {};
const labels = {
 core_persona:'人物设定', identity:'身份与背景', personality:'性格与表达',
 behavioral_policy:'交流习惯', life_profile:'生活设定', personality_system:'人格与关系',
 developing_self:'自我认知', extensions:'补充资料', actor_user:'关于你的资料', background:'背景资料',
 name:'角色名字', nickname:'昵称', timezone:'生活时区', mode:'人格模式',
 profiles:'人格档案', active_profile_id:'当前人格', takeover_rules:'接管规则',
 relationship_seeds:'人物关系', initial_relationships:'初始关系',
 initial_goals:'初始目标', initial_intentions:'初始行动',
 target_actor_id:'关系对象', profile_id:'人格视角', id:'标识',
 source_profile_id:'来源人格', target_profile_id:'目标人格', enabled:'是否启用',
 goal_index:'关联目标', description:'说明', action:'具体行动', role:'关系称呼', metrics:'关系指标',
};

// Only known schema segments become page copy. Unknown extension names and
// provider values belong in diagnostics, never in a guessed field translation.
export function initializationFieldLabel(path) {
 if (!diagnosticPath(path)) return null;
 const parts=path.match(/[a-z_][a-z0-9_]*|\[\d+\]/g), result=[];
 for (const part of parts) {
  if (part.startsWith('[')) {
   const index=Number(part.slice(1,-1));
   if (!result.length || !Number.isSafeInteger(index) || index===Number.MAX_SAFE_INTEGER) return null;
   result[result.length-1]+=`的第 ${index+1} 条`;
  } else {
   if (!Object.hasOwn(labels,part)) return null;
   result.push(labels[part]);
  }
 }
 // Container names add no useful location once the more specific field is known.
 return result.slice(-2).join(' · ');
}

function invalidProfileMessage(path,type,mode) {
 const source=mode==='description'?'模型整理的人物资料':mode==='json'?'导入的人物资料':mode==='template'?'所选模板的人物资料':'人物资料';
 const field=initializationFieldLabel(path);
 if (!field) return `${source}中有些内容还无法用于创建。`;
 const reasons={type_invalid:'格式不完整，暂时无法采用',structure:'格式不完整，暂时无法采用',
  required_value_missing:'缺少必要信息',required:'缺少必要信息',
  reference_invalid:'与当前人物资料的关联不一致',duplicate_identity:'有重复的标识，无法区分对应内容',
  profile_cardinality_invalid:'数量与所选人格模式不一致',value_invalid:'包含无法采用的内容'};
 const reason=path==='core_persona.identity.timezone'&&type==='value_invalid'?'不是有效的生活时区':reasons[type]||'尚未整理完整，暂时无法采用';
 return `${source}中，${field}${reason}。`;
}

// Codes the Core analysis and activation routes actually emit (see
// core/app.go, httpapi/server.go, httpapi/browser/routes.go). Each entry states
// what happened; whether the page draft is kept is said by the view, which
// knows if the local save is confirmed. No entry promises a server-side
// restore that the API cannot perform.
const messages={
 initialization_response_truncated:'模型以长度终止状态结束了本次整理，完整的人物资料尚未确认。',
 initialization_response_invalid_json:'模型返回的人物资料格式不完整，无法读取。',
 initialization_response_semantic_empty:'模型没有返回可用的人物内容。可以补充描述细节，或选择空白开始后逐步补充。',
 initialization_provider_timeout:'整理人物资料时等待模型超时，本次没有得到结果。',
 initialization_provider_cancelled:'本次整理已中断，没有得到结果。',
 initialization_provider_unavailable:'人物初始化模型暂时无法连接，本次没有得到结果。',
 initialization_role_unconfigured:'人物初始化使用的通用模型尚未就绪。需要先在模型设置中为模型用途指定可用的模型和服务连接。',
 initialization_input_budget_exceeded:'这次输入超过了当前模型实际可用的上下文窗口。可以缩短输入，或在模型设置中核对窗口与输出设置。',
 initialization_prompt_budget_invalid:'当前模型的上下文窗口与输出设置互相冲突，人物初始化无法开始。请在模型设置中核对窗口与输出设置。',
 initialization_source_persistence_failed:'人物资料已经整理，但服务端没能保存这次分析来源，暂时不能用它继续创建。',
 initialization_template_analysis_failed:'所选模板暂时无法整理成人物资料。',
 initialization_mode_invalid:'创建请求的人物初始化方式无效，服务端没有创建角色。',
 activation_request_id_required:'创建请求缺少请求标识，服务端没有创建角色。',
 activation_request_conflict:'原创建请求与当前内容不一致，本次没有创建角色。',
 activation_analysis_stale:'已有更新的人物分析，这份预览不能再用于创建，需要重新整理后审阅。',
 activation_analysis_required:'这份预览缺少有效的分析来源，需要重新整理后再创建。',
 activation_analysis_invalid:'这份预览的分析来源已失效，需要重新整理后再创建。',
 activation_analysis_conflict:'这份预览与服务端保存的分析来源不一致，需要重新整理后再创建。',
 activation_persistence_failed:'创建时没能保存人物资料，角色尚未建立。',
 browser_request_timeout:'等待分析结果超时，本次没有得到可用的人物资料。',
};
const titles={
 initialization_role_unconfigured:'人物初始化模型尚未配置',
 initialization_input_budget_exceeded:'输入超过模型可处理的长度',
 initialization_prompt_budget_invalid:'模型窗口设置需要核对',
};
// Fixes that live in model settings: re-running the same request fails identically.
const configurationCodes=new Set(['initialization_role_unconfigured','initialization_input_budget_exceeded','initialization_prompt_budget_invalid']);
// The request itself is rejected before any model work; only an edit helps.
const inputCodes=new Set(['initialization_description_too_large','description_invalid']);
// A fresh model run produces a new result, so model-produced data stays
// retryable even when Core marks that specific response as not retryable.
const modelOutputCodes=new Set(['initialization_persona_invalid','activation_persona_invalid','initialization_response_invalid_json','initialization_response_semantic_empty','initialization_response_truncated']);

export function creationEditLabel(mode){
 return mode==='description'?'返回编辑描述':mode==='json'?'返回编辑 JSON':'返回编辑资料';
}

function inputMessage(mode){
 const source=mode==='json'?'导入的 JSON':mode==='template'?'所选模板的内容':'描述';
 return [`${source}长度超出上限`,`${source}为空或超过 60000 字节上限（约 2 万个汉字），服务端没有开始整理。`];
}

export function creationFeedback(error,{mode}={}){
 const details=object(error?.details),validation=object(details.validation_error);
 const code=diagnosticWord(error?.code)||'initialization_unavailable';
 const path=diagnosticPath(validation.path),validationType=diagnosticWord(validation.type);
 const retryable=typeof details.retryable==='boolean'?details.retryable:null;
 const persona=code==='initialization_persona_invalid'||code==='activation_persona_invalid';
 // Unknown server codes never echo provider or server text; uncoded browser
 // errors keep their presentation-layer wording.
 const unknown='这次没有得到可用的人物资料，原因暂未识别。';
 let title='人物资料暂未整理完成';
 let message=Object.hasOwn(messages,code)?messages[code]:error?.code?unknown:errorMessage(error,unknown);
 if(persona)message=invalidProfileMessage(path,validationType,mode);
 if(inputCodes.has(code))[title,message]=inputMessage(mode);
 if(Object.hasOwn(titles,code))title=titles[code];
 const configuration=configurationCodes.has(code)||validationType==='configuration';
 const modelSourced=mode!=='json'&&modelOutputCodes.has(code);
 const recovery=configuration?'configure'
  :inputCodes.has(code)||!modelSourced&&(retryable===false||modelOutputCodes.has(code))?'edit':'retry';
 return {message,title,code,
  ...(Number.isInteger(error?.status)&&error.status>0?{status:error.status}:{}),
  ...(error?.codeSource?{codeSource:error.codeSource}:{}),
  correlationId:diagnosticCorrelation(details.correlation_id)||diagnosticCorrelation(error?.correlationId),
  path,validationType,type:configuration?'configuration':validationType,retryable,recovery,
  settings:configuration||code==='initialization_provider_unavailable'};
}

// Deliberately project identifiers only: no user description, provider body,
// request headers, stack or arbitrary details are copied into a support record.
export function creationDiagnostic(feedback) {
 return {code:feedback.code,...(feedback.status?{status:feedback.status}:{}),...(feedback.codeSource?{codeSource:feedback.codeSource}:{}),correlation_id:feedback.correlationId,
  validation_error:{type:Object.hasOwn(feedback,'validationType')?feedback.validationType:feedback.type,path:feedback.path},retryable:feedback.retryable};
}

export function initializationWarnings(value){
 if(!Array.isArray(value))return value==null?[]:[{path:'extensions.initialization_warnings',message:'补充说明的格式不完整，原值保留在完整预览中，可继续审阅。'}];
 return value.map((warning,index)=>warning&&typeof warning==='object'&&typeof warning.message==='string'?{path:typeof warning.path==='string'?warning.path:'initialization',message:warning.message}:{path:`extensions.initialization_warnings[${index}]`,message:'此条补充说明的格式不完整，原值保留在完整预览中，可继续审阅。'});
}
