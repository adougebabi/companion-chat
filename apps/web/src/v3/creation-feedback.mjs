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

export function creationFeedback(error,{mode}={}){
 const details=object(error?.details),validation=object(details.validation_error);
 const code=diagnosticWord(error?.code)||'initialization_unavailable';
 const path=diagnosticPath(validation.path),validationType=diagnosticWord(validation.type);
 const messages={
  initialization_response_truncated:'模型以长度终止状态结束了本次整理，完整的人物资料尚未确认。原输入已保留，可以重试本次整理。',
  initialization_role_unconfigured:'人物初始化的通用模型尚未就绪。请核对模型用途和服务连接，原输入已保留。',
  initialization_response_invalid_json:'模型返回的人物资料格式不完整。原描述已保留，可以重试整理。',
  initialization_provider_timeout:'整理人物资料等待超时。原输入已保留，可以检查模型连接后重试。',
  initialization_provider_cancelled:'本次整理已中断，原输入仍保留，可重新核对进度。',
  activation_analysis_stale:'已有更新的人物分析，请保留输入并重新整理后审阅。',
  initialization_response_semantic_empty:'模型尚未返回可用的人物内容。原描述已保留，可以重新分析，或选择空白开始后逐步补充。',
  initialization_provider_unavailable:'初始化模型暂时不可用。可以先保存草稿，在服务连接中确认认知模型后继续。',
  initialization_input_budget_exceeded:'当前初始化输入超过模型实际可用窗口。请核对认知模型的窗口与输出设置，原描述已保留。',
  browser_request_timeout:'等待分析结果超时。先核对本次关联记录；已保存的分析来源可恢复使用，草稿保持。',
 };
 const fallback='人物资料暂未整理完成，可以返回编辑或重新整理。';
 let message=messages[code]||(error?.code?fallback:errorMessage(error,fallback));
 if(code==='initialization_persona_invalid'||code==='activation_persona_invalid')message=invalidProfileMessage(path,validationType,mode);
 const inputValidation=code==='initialization_input_invalid'||code==='invalid_request'&&validation.type==='input';
 if(inputValidation)message=initializationFieldLabel(path)?`${initializationFieldLabel(path)}还需要补充，请返回编辑后重新整理。`:'输入资料还需要补充，请返回编辑后重新整理。';
 return {message,code,correlationId:diagnosticCorrelation(details.correlation_id)||diagnosticCorrelation(error?.correlationId),path,validationType,type:code==='initialization_role_unconfigured'?'configuration':validationType,retryable:typeof details.retryable==='boolean'?details.retryable:null};
}

// Deliberately project identifiers only: no user description, provider body,
// request headers, stack or arbitrary details are copied into a support record.
export function creationDiagnostic(feedback) {
 return {code:feedback.code,correlation_id:feedback.correlationId,
  validation_error:{type:Object.hasOwn(feedback,'validationType')?feedback.validationType:feedback.type,path:feedback.path},retryable:feedback.retryable};
}

export function initializationWarnings(value){
 if(!Array.isArray(value))return value==null?[]:[{path:'extensions.initialization_warnings',message:'补充说明的格式不完整，原值保留在完整预览中，可继续审阅。'}];
 return value.map((warning,index)=>warning&&typeof warning==='object'&&typeof warning.message==='string'?{path:typeof warning.path==='string'?warning.path:'initialization',message:warning.message}:{path:`extensions.initialization_warnings[${index}]`,message:'此条补充说明的格式不完整，原值保留在完整预览中，可继续审阅。'});
}
