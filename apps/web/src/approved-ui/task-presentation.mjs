import {domainName,errorMessage,stateLabel} from '../v3/domain-presentation.mjs';
import {taskFailureDiagnosis,callToolProblems} from './task-failure-presentation.mjs';
// Every task belongs to exactly one group. Counts, filters and row presentation
// consume this projection together; an unrecognized backend state stays visible.
export const taskStatusGroups=Object.freeze([
 {id:'attention',label:'需要处理',hint:'失败、暂停或受阻的任务'},
 {id:'running',label:'正在执行',hint:'已开始和执行中的任务'},
 {id:'waiting',label:'等待中',hint:'排队、等待重试或下一轮的任务'},
 {id:'completed',label:'已经完成',filterLabel:'已完成',hint:'已完成的任务记录'},
 {id:'ended',label:'已经结束',hint:'取消、跳过或被替代的任务'},
 {id:'unknown',label:'状态待确认',hint:'未记录或尚未识别的任务状态'},
]);
const statusGroups={
 attention:['failed','dead_letter','deadletter','error','paused','blocked','timed_out','timeout'],
 running:['started','running','processing','generating','cancel_requested'],
 waiting:['pending','queued','waiting','retry','manual_prepared','awaiting_system_one'],
 completed:['completed','succeeded','success','admitted','no_event','applied'],
 ended:['cancelled','canceled','terminated','superseded','skipped','interrupted','expired','rejected','continued_as_new'],
};
const statusGroupByState=new Map(Object.entries(statusGroups).flatMap(([group,states])=>states.map(state=>[state,group])));
export const taskRunningStaleAfterMs=15*60*1000;
export function taskStatusPresentation(task={},now=Date.now()){
 const rawStatus=typeof task.status==='string'?task.status:'',kind=task.kind||task.intent_type||task.type;
 let status=rawStatus;
 const turnStatus=task.turn_status||task.source?.turn_status;
 if(kind==='cognition.processing'&&['failed','cancelled','pending','running','completed'].includes(turnStatus))status=turnStatus;
 if(kind==='world.events.generate'&&['started','running','processing','generating','waiting'].includes(status)){
  const cycle=task.payload?.cycle_status||task.source?.last_cycle_status||task.last_cycle_status;
  if(cycle==='generating')status='generating';
  else if(cycle&&(task.payload?.cycle_finished_at||task.source?.next_cycle_at||task.next_cycle_at))status='waiting';
  else if(!['waiting','generating'].includes(status))status='unknown'; // Workflow lifetime alone does not prove hourly generation.
 }
 const group=statusGroupByState.get(status)||'unknown';
 // A status refresh is not a new execution. Prefer the actual start, then the
 // original creation evidence; updated_at can move on every dispatcher read.
 const times=kind==='world.events.generate'?[task.payload?.cycle_started_at,task.source?.cycle_started_at,task.started_at,task.created_at]:[task.started_at,task.source?.started_at,task.payload?.started_at,task.created_at,task.source?.created_at,task.occurred_at,task.updated_at];
 const started=times.map(value=>Date.parse(value||'')).find(Number.isFinite);
 const stale=group==='running'&&Number.isFinite(started)&&now-started>taskRunningStaleAfterMs;
 const statusLabel=taskStatusLabel(status),groupLabel={attention:'需要处理',running:'进行中',waiting:'等待开始',completed:'已完成',ended:'已经结束'};
 let label=group==='unknown'?'状态待确认':status==='generating'?'生成中':status==='waiting'&&kind!=='world.events.generate'?'等待中':statusLabel==='状态待确认'?groupLabel[group]:statusLabel;
 const turnId=task.turn_id||task.source?.turn_id,delivered=task.reply_delivered??task.source?.reply_delivered;
 if(kind==='cognition.processing'&&turnId){
  if(status==='failed')label=delivered===true?'回复已发送，后续处理失败':'回复未发送';
  else if(status==='completed'&&delivered===true)label='回复已发送';
  else if(status==='completed'&&delivered===false)label='本轮未发送回复';
 }
 /** @type {'neutral'|'green'|'amber'|'red'|'blue'} */
 const tone=stale?'amber':({attention:'red',running:'blue',completed:'green',unknown:'amber'})[group]||'neutral';
 return {status,rawStatus,group,label,tone,stale,warning:stale?'运行超过 15 分钟，请核对执行记录':''};
}
export function taskStatusSummary(rows=[]){
 return taskStatusGroups.map(group=>({...group,count:rows.filter(row=>row.presentation.group===group.id).length}));
}
export function taskStatusLabel(status){
 const labels={waiting:'等待下一小时',generating:'正在生成',started:'进行中',admitted:'已通过审核',no_event:'本小时无事件',skipped:'已跳过',interrupted:'已中断',expired:'已过期',awaiting_system_one:'等待审核',awaiting_kev:'等待审核',rejected:'未采纳',pending:'等待开始',queued:'等待开始',running:'进行中',processing:'进行中',paused:'已暂停',completed:'已完成',succeeded:'已完成',failed:'需要处理',dead_letter:'需要处理',cancelled:'已取消'};
 if(Object.hasOwn(labels,status))return labels[status];
 const fallback=stateLabel(status);return typeof fallback==='string'?fallback:'状态待确认';
}
export function taskDisplayTitle(task,characters=[]){
 if(!task)return '任务详情';
 if(typeof task.title==='string'&&task.title&&task.title!==task.kind&&task.title!==task.type){const title=domainName(task.title,'');if(title)return title;}
 const character=characters.find(row=>row.id===task.fluctlight_id)?.name;
 return [character,domainName(task.kind||task.type||task.title,'后台任务')].filter(Boolean).join(' · ');
}
export function diagnosticInstant(value){
 const parts=diagnosticParts(value);if(!parts)return '未记录时间';
 return `${parts.year}-${parts.month}-${parts.day} ${parts.hour}:${parts.minute}:${parts.second}（北京时间）`;
}
function diagnosticParts(value){
 if(typeof value!=='string'||!Number.isFinite(Date.parse(value)))return null;
 return Object.fromEntries(new Intl.DateTimeFormat('en-CA',{timeZone:'Asia/Shanghai',year:'numeric',month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit',hourCycle:'h23'}).formatToParts(new Date(value)).map(part=>[part.type,part.value]));
}
export function diagnosticDateLabel(value,now=Date.now()){
 const parts=diagnosticParts(value);if(!parts)return '未记录时间';
 const today=diagnosticParts(new Date(now).toISOString());
 const sameDay=['year','month','day'].every(key=>parts[key]===today[key]);
 const date=sameDay?'今天':parts.year===today.year?`${parts.month}-${parts.day}`:`${parts.year}-${parts.month}-${parts.day}`;
 return `${date} ${parts.hour}:${parts.minute}`;
}
export function diagnosticTimeLabel(value){const parts=diagnosticParts(value);return parts?`${parts.hour}:${parts.minute}:${parts.second}`:'未记录时间';}
// Keep the original timestamp as evidence and explain its hourly slot without
// changing the backend clock or substituting a different lifecycle timestamp.
export function worldEventClockLabel(startedAt,slotAt,includeDate=false){
 const started=diagnosticParts(startedAt),slot=diagnosticParts(slotAt||startedAt);
 if(!slot)return '未记录时间';
 const label=`${slot.hour}:00 整点${started?`（${started.hour}:${started.minute} 开始）`:''}`;
 return includeDate?diagnosticDateLabel(slotAt||startedAt).replace(/\s\d{2}:\d{2}$/,'')+' '+label:label;
}

// Notifications and diagnostics read the same unresolved source, including
// older tasks outside the recent workflow page. Every page retains its cursor.
export async function readAttentionTasks(api){
 const items=[],seen=new Set();let cursor='',detailErrors=0;
 do{
  const page=await api.pending('','failed_task',cursor),group=page.groups?.find(row=>row.kind==='failed_task');
  if(group?.status!=='ok')throw Error(group?.message||'需要处理的任务来源尚未完整读到。');
  const records=await Promise.all((group.items||[]).map(async row=>{
   const workflow=row.href?.includes('/diag/task/');
   let task=null,detailError='';
   if(workflow&&typeof api.task==='function')try{task=await api.task(row.source_id||row.id.replace(/^workflow:/,''));}catch(cause){detailErrors++;detailError=errorMessage(cause,'任务详情暂未读到，待处理来源仍保留。');}
   // The pending snapshot owns membership and status. A concurrent recovery or
   // an unavailable detail must not silently change its count into a new total.
   return {ref:'attention:'+row.id,occurred_at:row.created_at,sourceHref:row.href,data:{...(task||row),status:row.status,kind:task?.kind||row.title,intent_id:task?.task_id||(workflow?row.source_id||row.id.replace(/^workflow:/,''):''),pending_source_id:row.source_id,task_detail_error:detailError}};
  }));
  items.push(...records);
  cursor=group.next_cursor||'';
  if(cursor&&seen.has(cursor))throw Error('需要处理的任务分页重复，请重新读取原来源。');
  seen.add(cursor);
 }while(cursor);
 return {items,next_cursor:'',detail_errors:detailErrors};
}
export function taskEventTitle(entry){
 const event=domainName(entry.event_type,'');
 if(event)return event;
 const stage=domainName(entry.name,'');
 if(stage)return stage+' · '+stateLabel(entry.status,'状态记录');
 return stateLabel(entry.status,'任务状态')+'记录';
}
export function taskEventText(entry){
 const title=taskEventTitle(entry),state=stateLabel(entry.status,'已记录');
 const label=typeof title==='string'?title:'任务记录',status=typeof state==='string'?state:'已记录';
 return label.split(' · ').includes(status)||label===status+'记录'?label:label+' · '+status;
}
export function taskStageRecords(task,preparation){
 if(!['wardrobe.initialize','wardrobe_initialize','wardrobe_preparation'].includes(task?.kind||task?.type)||!task?.fluctlight_id||preparation?.task_id!==task?.task_id||preparation?.fluctlight_id!==task.fluctlight_id)return [];
 const committed=preparation?.result?.inventory_committed===true,failed=['failed','dead_letter'].includes(preparation.status),cancelled=['cancelled','canceled'].includes(preparation.status);
 const source={task_id:preparation.task_id,fluctlight_id:preparation.fluctlight_id,status:preparation.status,result:preparation.result};
 return [{id:'inventory',name:'整理衣物与穿搭方案',status:committed?'completed':cancelled?'cancelled':failed?'failed':['generating','running'].includes(preparation.status)?'running':'pending',source},{id:'wear',name:'确认初始穿着',status:preparation.status==='completed'&&committed?'completed':failed&&committed?'failed':cancelled&&committed?'cancelled':failed||cancelled?'blocked':preparation.status==='awaiting_wear'&&committed?'running':'pending',source}];
}
// Media has no durable per-step state machine. Show only checkpoints that the
// media record actually proves, plus its current business result.
export function mediaTaskStageRecords(task,media){
 if((task?.kind||task?.type)!=='media.generation'||!media?.id||String(media.workflow_id||'').replace(/^go:/,'')!==String(task.workflow_id||'').replace(/^go:/,''))return [];
 const result=[];
 if(typeof media.provider_prompt==='string'&&media.provider_prompt.trim())result.push({id:'media-prompt',name:'保存生成提示词',status:'completed'});
 if(typeof media.provider_job_id==='string'&&media.provider_job_id)result.push({id:'media-submission',name:'提交生成请求',status:'completed',detail:'生成服务已返回任务编号，生成结果仍需核对。'});
 if(media.quality_checked_at&&media.quality_verdict)result.push({id:'media-quality',name:'记录质量检查结果',status:'completed',detail:media.quality_verdict==='pass'?'检查通过':['skip','skipped'].includes(media.quality_verdict)?'本次质量检查未执行或不可用':media.quality_verdict==='retry_accepted'?'复核未通过，结果按旧策略保留':media.quality_verdict==='reject'?'检查未通过':media.quality_verdict==='retry'?'检查未通过，需要重新生成':'已记录质量检查结论'});
 const status=media.status||task.status||'unknown';
 const failure=['failed','dead_letter','error','timeout'].includes(status)?taskFailureReason({...task,status}):'';
 result.push({id:'media-result',name:'媒体任务结果',status,detail:failure?`失败原因：${failure}`:undefined});
 return result;
}
export function taskNeedsModelConfiguration(task,preparation){
 const code=preparation?.error_code||task?.error_code;
 if(['wardrobe_preparation_context_failed','wardrobe_provider_assignment_unavailable'].includes(code))return false;
 if(['initialization_role_unconfigured','wardrobe_provider_unconfigured'].includes(code))return true;
 const cause=[task?.source?.last_error,task?.last_error].filter(Boolean).join(' ');
 return /initialization_role_unconfigured|wardrobe_provider_unconfigured|provider role [\w.-]+ preflight failed|provider role [\w.-]+ unavailable:[^\n]*no rows in result set/.test(cause);
}
function recordedProviderFailure(raw){
 // This marker is emitted by the Provider transport, not inferred from model
 // prose. Keep the recorded status while leaving URL/body/stack in downloads.
 const match=/\bprovider HTTP ([45]\d{2})\b/.exec(String(raw||''));
 return match?`模型服务${match[1][0]==='4'?'未接受本次请求':'处理本次请求时返回错误'}（HTTP ${match[1]}）。`:'';
}
function safeDiagnosticReason(raw,code,fallback){
 const transport=recordedProviderFailure(raw);if(transport)return transport;
 const text=typeof raw==='string'?raw:'';
 // Real model-run records carry only error_code. In a task/model-call context a
 // provider outage is the model service failing, not a read the owner can repeat.
 if(!text&&/^provider_(?:unavailable|request_failed|overloaded|rate_limited)$/.test(code||''))return '模型服务暂时不可用，本次请求未完成。';
 // An error containing Chinese can still carry a private endpoint or stack.
 // Keep an owned summary instead of editing pieces out of the original record.
 const technical=/https?:\/\/|\bsql:|\b(?:node path|stacktrace|traceback|sqlstate|goroutine)\b|(?:^|\n)\s*at\s+\S+|\/(?:Users|home|private|tmp)\//i.test(text);
 return errorMessage(technical?{code}:{message:text,code},fallback);
}
export function taskModelFailureReason(call){
 return safeDiagnosticReason(typeof call.error==='string'?call.error:call.error?.message,call.error_code||call.error?.code,'本次模型调用未完成，详细原因已保留在原始记录中。');
}
export function taskFailureReason(task,preparation,{diagnostic=false}={}){
 const current=preparation?.task_id===task?.task_id?preparation:null;
 const raw=task?.source?.error_code||task?.error_code||task?.source?.last_error||task?.last_error;
 const isMedia=(task?.kind||task?.type)==='media.generation';
 // The transport marker can sit in last_error while error_code holds a generic
 // code; the recorded HTTP status is the more precise cause.
 const transport=recordedProviderFailure(raw)||recordedProviderFailure(task?.source?.last_error||task?.last_error);if(transport)return transport;
 // A recorded ADK termination names the stop reason, step and attempt; prefer it
 // over the generic code message so the Owner sees why the run gave up.
 const diagnosis=taskFailureDiagnosis(task);
 if(diagnosis&&['failed','dead_letter'].includes(task?.status)){
  const delivered=task?.reply_delivered??task?.source?.reply_delivered;
  return ((task?.kind||task?.type)==='cognition.processing'&&delivered!==true?'回复未发送：':'')+diagnosis.summary;
 }
 if((task?.kind||task?.type)==='goal.plan'&&/^\s*sql:\s*no rows in result set\s*$/i.test(String(raw||'')))return ['failed','dead_letter'].includes(task?.status)?'规划任务没有找到对应资料，已停止。':'规划任务没有找到对应资料，请重新读取任务状态。';
 if(['wardrobe_preparation_context_failed','wardrobe_provider_assignment_unavailable','wardrobe_provider_unconfigured'].includes(current?.error_code)&&current?.result?.failure_reason)return current.result.failure_reason;
 if(taskNeedsModelConfiguration(task,current)){const reason=safeDiagnosticReason(raw,current?.error_code,diagnostic?'模型配置暂时无法读取，请核对原始记录。':'模型配置暂时无法读取，请检查模型配置后重试。').replace('原资料与已完成步骤会保留。','已有角色、世界与准备记录会保留。'),summary=reason.includes('已有角色、世界')?reason:reason+' 已有角色、世界与准备记录会保留。';return summary;}
 if(current?.result?.failure_reason)return current.result.failure_reason;
 const failed=['failed','dead_letter','error','timeout'].includes(task?.status);
 if(isMedia){
  if(raw)return safeDiagnosticReason(raw,task?.error_code,diagnostic?'本次媒体任务未完成，详细原因已保留在原始记录中。':'本次媒体任务未完成，可稍后重试或检查媒体配置。');
  return failed?'失败原因尚未记录。':'';
 }
 const fallback='本次任务未完成，原资料和已确认的结果仍保留。请查看执行记录与业务恢复入口。';
 // A legacy assignment-read wrapper can contain a DB/connection failure. Do not
 // let the general message formatter turn it back into an unassigned-model claim.
 if(/provider role [\w.-]+ unavailable:/.test(String(raw||'')))return fallback;
 return safeDiagnosticReason(raw,task?.error_code,fallback);
}
export function taskSourceHref(task){
 if(!task?.fluctlight_id)return '';
 if(['wardrobe.initialize','wardrobe_initialize','wardrobe_preparation'].includes(task.kind||task.type))return '#/c/'+encodeURIComponent(task.fluctlight_id)+'/life/wardrobe';
 return '';
}

export function taskTypeLabel(task){const label=domainName(task?.kind||task?.type,'其他后台任务');return typeof label==='string'?label:'其他后台任务';}
export function taskSubtitle(task){return [taskTypeLabel(task),diagnosticDateLabel(task?.created_at)].join(' · ');}
export function taskEventReason(entry,{diagnostic=false}={}){
 const reason=typeof entry.safe_cause==='string'&&entry.safe_cause?entry.safe_cause:typeof entry.reason==='string'?entry.reason:'';
 const code=typeof entry.reason_code==='string'?entry.reason_code:'';
 if(!reason&&!code)return '';
 // Dispatcher/start codes describe routing, not a failure. Without a recorded
 // cause, only an actual failure state may receive the failure fallback.
 const failed=['failed','dead_letter','error','timeout','timed_out'].includes(entry.status);
 if(!failed)return reason?safeDiagnosticReason(reason,'',''):'';
 const fallback='';
 const message=safeDiagnosticReason(reason,code,fallback);return typeof message==='string'&&message?message:(diagnostic?'本次执行未完成，详细原因已保留在原始记录中。':'本次执行未完成，请核对上方任务结果或稍后重试。');
}
export function taskRecoveryStrategy(snapshot,recovery){
 if(snapshot?.intent?.intent_type==='media.generation')return '按媒体任务的实际状态选择可用操作；恢复会保留已保存结果，受理后仍需核对执行结果。';
 if(recovery?.mode==='domain_recovery')return '通过原业务入口核对准备进度并处理可恢复的环节，保留已确认结果。';
 const labels={pause:'暂停',resume:'继续执行',cancel:'请求取消',restart:'重试原任务',reset:'从已完成检查点重新执行'};
 const actions=(snapshot?.allowed_actions||[]).filter(action=>Object.hasOwn(labels,action)).map(action=>labels[action]);
 return actions.length?'当前支持'+actions.join('、')+'；操作受理后仍需读取实际任务结果。':'当前没有可用的通用恢复操作，可重新读取原任务状态。';
}
export function taskSourceLabel(task){return ['pending','queued'].includes(task?.status)&&(!Number.isInteger(task?.runs)||task.runs===0)?'查看初始衣柜准备':'查看初始衣柜与恢复';}

// Physical model records own rounds. Lifecycle events and dispatcher attempts do
// not carry enough information to reconstruct model calls or their outcomes.
export function taskRoundRecords(records=[]){
 return records.map((record,index)=>({record,call:record.data||{},index})).sort((a,b)=>{
  const start=Date.parse(a.call.started_at||a.record.occurred_at),end=Date.parse(b.call.started_at||b.record.occurred_at);
  return Number.isFinite(start)&&Number.isFinite(end)?start-end||a.index-b.index:a.index-b.index;
 }).map(({record,call},index)=>({record,call,label:Number.isInteger(call.sequence)&&call.sequence>=0?`第 ${call.sequence} 轮`:`调用记录 ${index+1}`,status:['completed','succeeded','success'].includes(call.status)?(callToolProblems(call).length?'tool_failure':'success'):['failed','error','dead_letter','timeout'].includes(call.status)?'failure':'other'}));
}
