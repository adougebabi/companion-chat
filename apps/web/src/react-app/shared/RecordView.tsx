import {domainName,stateLabel} from '@/v3/domain-presentation.mjs';
import {timezoneLabel} from '@/v3/presentation-time.mjs';
import {formatChineseInstant} from '@/lib/instant';
import {taskModelFailureReason} from '@/approved-ui/task-presentation.mjs';
import {callFieldLabels} from '@/approved-ui/call-record-presentation.mjs';
import {readingFieldLabel} from '@/v3/proto/components/reading-fields.js';
import {isInternalId} from '@/v3/internal-id.mjs';
import {Fragment} from 'react';
const labels:Record<string,string>={affected_count:'影响数量',event_type:'记录类型',agent_id:'执行场景',occurred_at:'发生时间',data:'记录内容',kind:'记录类型',ref:'记录引用',context:'请求上下文',text:'正文',content:'内容',message:'说明',summary:'摘要',result:'结果',status:'状态',role:'消息角色',name:'名称',description:'描述',type:'类型',source:'来源',value:'记录值',reason:'原因',error:'错误',code:'错误代码',detail:'详细说明',details:'详情',model:'模型',model_id:'模型',created_at:'记录时间',started_at:'开始时间',completed_at:'完成时间',revision:'版本',foundation_revision:'身份版本',runtime_revision:'运行版本',core_persona:'身份核心',provenance:'来源说明',initialization_source:'创建来源',foundation_revisions:'身份修订',persona_switch_history:'人格切换历史',persona_compilation:'人格整理',working_personas:'当前人格',structured:'结构化结果',arguments:'参数',tool_calls:'工具请求',executed_tool_calls:'已执行工具',image_url:'图片',usage:'用量',finish_reason:'结束原因',trend:'变化趋势（记录量表）',strength:'强度（记录量表）',stability:'稳定性（记录量表）',request_id:'请求标识'};
const kindLabels:Record<string,string>={'model-runs':'模型调用','media-prompts':'媒体调用','workflow-intents':'工作流任务','owner-request':'请求处理',events:'诊断事件',turns:'对话回合',links:'关联执行',audit:'审计记录','business-character':'角色档案','business-world':'世界设定','business-relationship':'人物关系','business-memory':'记忆记录','business-goal':'目标记录','business-schedule':'日程记录','business-diary':'日记记录','business-wardrobe':'衣柜记录'};
export const diagnosticKindLabel=(kind:string)=>Object.hasOwn(kindLabels,kind)?kindLabels[kind]:'诊断记录';
const hiddenDiagnosticKeys=new Set(['ref','id','turn_id','turnId','correlation_id','correlationId','stack','fluctlight_id','owner_actor_id','actor_id','world_id','conversation_id','message_id','request_id','task_id','workflow_id','intent_id','logical_run_id','parent_run_id','endpoint_id','source_id','foundation_revision_id','trace_id','traceId','record_id']);
const diagnosticFields:Record<string,string>={task_type:'任务类型',intent_type:'任务类型',purpose:'模型用途',logical_role:'模型角色',binding_role:'绑定用途',scenario:'执行场景',sequence:'调用序号',stage:'调用阶段',latency_ms:'耗时（毫秒）',prompt:'请求内容',response:'返回内容',validation_error:'校验信息',retryable:'可否重试',failure:'失败信息',read_failure:'读取失败',readFailure:'读取失败',record:'业务记录',task:'任务',original_input:'原提交内容',readback_error:'读回失败',review:'待核对',error_code:'错误说明',record_kind:'记录类型',reason_code:'原因说明',last_error:'最近一次失败原因',timestamp:'时间',finish_reason:'结束原因',transport:'请求信息',path:'路径',method:'方法',headers:'响应头',identifiers:'追踪信息',at:'时间',updated_at:'更新时间',accepted_at:'受理时间',expires_at:'过期时间',due_at:'计划触发时间',start_at:'开始时间',end_at:'结束时间',template_id:'事件模板',world_event_id:'世界事件',run_id:'执行编号',attempt_count:'执行尝试次数',codeSource:'错误来源',life_profile:'生活设定',personality_system:'人格系统',appearance:'外貌设定',wardrobe:'衣柜设定',wardrobe_items:'初始衣物',preferences:'偏好设定',media_preferences:'媒体偏好',social_background:'社会背景',initial_relationships:'初始关系',initial_goals:'初始目标',initial_intentions:'初始意图',relationship_seeds:'关系线索',life_habits:'生活习惯',character_constraints:'行为边界',recurring_commitments:'日常约定',habits:'习惯',constraints:'边界',payload:'请求内容',outcome:'执行结果',retry_count:'重试次数',attempts:'尝试次数',metadata:'扩展信息',schema_version:'结构版本',policy_version:'策略版本',model_role:'模型用途',prompt_tokens:'输入词元数',completion_tokens:'输出词元数',total_tokens:'总词元数',error_message:'错误说明',reason_text:'原因说明',target:'目标对象',operation:'操作类型',changes:'变更内容',before:'变更前',after:'变更后',timezone:'时区',zone:'时区',display_name:'显示名称',nickname:'昵称',avatar:'头像',mode:'人格模式',profiles:'人格档案',active_profile_id:'当前人格',switching:'切换规则',rules:'规则',conflict_resolution:'分歧处理',influence:'人格间影响',extensions:'扩展资料',background:'背景经历',family:'家庭背景',education:'教育经历',occupation:'职业',hobbies:'爱好',hair:'发型',hair_style:'发型',eyes:'眼睛 / 瞳色',body_type:'体态',metrics:'初始指标',scope:'适用范围',importance:'重要度',urgency:'紧迫度',action:'意图',confidence:'把握程度',severity:'级别',category:'分类',slot:'穿着部位',ownership:'归属',available:'是否可用',currently_worn:'是否正在穿着',enabled:'是否启用',title:'标题',label:'标签',version:'版本',completed:'是否完成',accepted:'是否受理',messages:'消息列表',tools:'可用工具',response_format:'输出格式',temperature:'随机度',max_tokens:'上限配置'};
const states:Record<string,string>={completed:'已完成',failed:'失败',pending:'等待中',running:'进行中',ready:'已就绪',unknown:'待确认',cancelled:'已取消',not_applied:'未应用',applied:'已应用',accepted:'已受理',rejected:'已拒绝',recorded:'已记录',system:'运行规则',developer:'任务规则',user:'用户',assistant:'模型',tool:'工具',moment_suggestion:'动态建议','cognition.processing':'认知处理中',adk_run_failed:'执行未能完成',provider_request_failed:'模型服务暂时无法连接',provider_unavailable:'模型服务暂不可用',fixture_worker_failed:'后台任务执行未能完成',fixture_write_failed:'保存未能完成',revision_conflict:'资料版本已更新，请重新读取后再试',template_check_failed:'世界事件模板校验未通过'};
const exactMessages:Record<string,string>={'The request did not produce a committed result.':'请求未产生已提交的业务结果。','The request did not produce a committed result':'请求未产生已提交的业务结果'};
const recordFields:Record<string,string>={
 decided_by:'决定者',decision_reason:'决定依据',decided_at:'决定时间',target_type:'目标类型',
 owner_switch_status:'人格切换评估状态',usage_source:'用量来源',result_refs:'结果引用',
 source_kind:'来源类型',source_refs:'来源引用',evidence_refs:'依据引用',values:'记录值',
};
const recordValues:Record<string,string>={
 agent:'角色代理',owner:'使用者',core_persona_assessment:'人格评估',processed:'已处理',
 display_avatar:'展示头像',lower_body:'下装',upper_body:'上装',full_body:'全身',
 assessment_required:'需要评估',not_reported_by_provider:'模型服务未提供',
};
const authoredFields=new Set(['text','title','description','summary','content','name','message','reason','decision_reason','reason_text','note']);
const opaqueRecordRef=/^(?:(?:asset_media_intent|inbox|life_ctx|human|visual_identity_session|turn)_[a-z0-9][a-z0-9_-]*|(?:turn|cognition_intent):[a-z0-9][a-z0-9:_-]*)$/i;

function diagnosticFieldLabel(key:string){
 for(const dictionary of [labels,diagnosticFields,recordFields,callFieldLabels] as Record<string,string>[]){
  if(Object.hasOwn(dictionary,key))return dictionary[key];
 }
 return readingFieldLabel(key);
}
function inline(text:string){return text.split(/(\*\*[^*]+\*\*|`[^`]+`)/g).map((part,index)=>part.startsWith('**')?<strong key={index}>{part.slice(2,-2)}</strong>:part.startsWith('`')?<code key={index} className="rounded bg-muted px-1">{part.slice(1,-1)}</code>:part);}
export function ReadableText({text}:{text:string}){return <div className="readable-prose min-w-0 whitespace-pre-wrap break-words text-sm leading-7">{text.split('\n').map((line,index)=>/^#{1,6}\s/.test(line)?<p key={index} className="mt-3 font-semibold">{inline(line.replace(/^#{1,6}\s+/,''))}</p>:/^[-*]\s/.test(line)?<p key={index} className="pl-3">• {inline(line.slice(2))}</p>:<Fragment key={index}>{inline(line)}{index<text.split('\n').length-1?'\n':''}</Fragment>)}</div>;}
export default function RecordView({value,emptyText='尚未记录',hideEmpty=false,technical=false,diagnosticReading=false,field=''}:{value:any;emptyText?:string;hideEmpty?:boolean;technical?:boolean;diagnosticReading?:boolean;field?:string}){
 if(value==null||value===''||Array.isArray(value)&&!value.length||typeof value==='object'&&!Array.isArray(value)&&!Object.keys(value).length)return hideEmpty?null:<p className="text-sm text-muted-foreground">{emptyText}</p>;
 if(typeof value==='string'){
  if(diagnosticReading){
   const encoded=/^\s*[\[{]/.test(value);
   if(encoded&&!authoredFields.has(field)){
    try{return <RecordView value={JSON.parse(value)} emptyText={emptyText} hideEmpty={hideEmpty} technical={technical} diagnosticReading field={field}/>;}catch{/* Keep malformed text readable. */}
   }
   if(Object.hasOwn(exactMessages,value))return <span>{exactMessages[value]}</span>;
   if(!authoredFields.has(field)){
    if(Object.hasOwn(recordValues,value))return <span>{recordValues[value]}</span>;
    if(opaqueRecordRef.test(value)||isInternalId(value))return <span>内部标识（见原始 JSON）</span>;
    if(['timezone','zone'].includes(field)||(/^[A-Za-z_]+\/[A-Za-z_]+(?:\/[A-Za-z_]+)?$/.test(value)&&timezoneLabel(value)!=='时区未确认'))return <span>{timezoneLabel(value)}</span>;
    if(['code','error_code','reason_code','last_error'].includes(field))return <span>{Object.hasOwn(states,value)?states[value]:taskModelFailureReason({error_code:value})}</span>;
    if(['task_type','intent_type','purpose','logical_role','binding_role','scenario','event_type'].includes(field)){
     const meaning=Object.hasOwn(states,value)?states[value]:domainName(value,'其他已记录类型');
     return <span>{typeof meaning==='string'?meaning:'其他已记录类型'}</span>;
    }
    if(['kind','record_kind'].includes(field)&&Object.hasOwn(kindLabels,value))return <span>{kindLabels[value]}</span>;
    if(/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d/.test(value)&&Number.isFinite(Date.parse(value)))return <time dateTime={value}>{formatChineseInstant(value)}</time>;
    if(Object.hasOwn(states,value))return <span>{states[value]}</span>;
    const meaning=stateLabel(value,'');
    if(typeof meaning==='string'&&meaning)return <span>{meaning}</span>;
   }
   return <ReadableText text={value}/>;
  }
  if(/^\s*[\[{]/.test(value)){try{return <RecordView value={JSON.parse(value)} emptyText={emptyText} hideEmpty={hideEmpty} technical={technical} diagnosticReading={diagnosticReading} field={field}/>;}catch{}}return <ReadableText text={['status','role','call_status','application_status'].includes(field)?(Object.hasOwn(states,value)?states[value]:value):value}/>;}
 if(typeof value!=='object')return <span>{typeof value==='boolean'?(value?'是':'否'):String(value)}</span>;
 if(Array.isArray(value))return <ul className="grid min-w-0 gap-3">{value.map((entry,index)=><li key={index} className="min-w-0 rounded-md border border-border p-3"><RecordView value={entry} hideEmpty={hideEmpty} technical={technical} diagnosticReading={diagnosticReading} field={field}/></li>)}</ul>;
 if(value.type==='image_url'&&value.image_url?.url)return <img src={value.image_url.url} alt="请求中的图片" className="max-h-80 max-w-full object-contain"/>;
 if(value.type==='text'&&typeof value.text==='string')return <ReadableText text={value.text}/>;
 let unknownFields=0;
 return <dl className="record-facts grid min-w-0 gap-3">{Object.entries(value).filter(([key])=>!diagnosticReading||!hiddenDiagnosticKeys.has(key)).map(([key,item])=>{
  const label=diagnosticReading?diagnosticFieldLabel(key)||`扩展字段 ${++unknownFields}`:Object.hasOwn(labels,key)?labels[key]:null;
  return <div key={key} className="grid min-w-0 gap-1 border-b border-border/60 pb-3 last:border-0"><dt className="break-words text-sm font-medium">{label||<code className="break-all font-mono text-xs">{key}</code>}</dt><dd className="m-0 min-w-0"><RecordView value={item} hideEmpty={hideEmpty} technical={technical} diagnosticReading={diagnosticReading} field={key}/></dd></div>;
 })}</dl>;
}
