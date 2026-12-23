// Scenario preview mode: answers the business API at the fetch boundary so the
// real routes, pages and components render a chosen state. Opt-in only
// (VITE_API_SCENARIOS=1); see boot.ts. Unmatched business requests fail loudly
// with 501 instead of reaching a real service.
import {SCENARIO_MARKER,callRecord,chatConversation,createDataset,scenarioCharacter,scenarioOwner,scenarios,type Scenario} from './data';

const json=(status:number,body:unknown)=>new Response(JSON.stringify(body),{status,headers:{'content-type':'application/json'}});
const businessPath=/^\/(api|auth|health)(\/|$)/;

export function installApiScenarios(){
 const modalStyle=document.createElement('style');
 // Radix marks background surfaces aria-hidden while a modal is open. The
 // preview switcher must yield its hit plane too, rather than cover actions.
 modalStyle.textContent='[data-api-scenarios][aria-hidden="true"]{visibility:hidden;pointer-events:none}';
 document.head.appendChild(modalStyle);
 const params=new URLSearchParams(location.search);
 const scenario:Scenario=scenarios.find(entry=>entry.id===params.get('scenario'))||scenarios[0];
 if(!location.hash||location.hash==='#'||location.hash==='#/')history.replaceState(null,'',location.pathname+location.search+scenario.hash);
 const data=createDataset();
 const eventRecords=Object.values(data.tasks).flatMap(task=>task.steps.map((step:any)=>({id:task.task_id+'-'+step.id,ref:task.task_id+'-'+step.id,kind:'events',occurred_at:step.at,data:{event_type:step.event_type,correlation_id:task.correlation_id,intent_id:task.task_id,fluctlight_id:task.fluctlight_id,payload:{status:step.status,reason_code:step.reason_code||'dispatch_accepted'}}})));
 const failures=new Map<RegExp,number>(),unmatched:string[]=[];
 // Only the inbox scenario carries notifications and pending items, so the
 // unread badge of every other scenario stays as it was.
 if(scenario.id!=='inbox'){data.notifications=[];data.pending=data.pending.map(group=>({...group,count:0,items:[]}));}
 let runningReads=0;
 const original=globalThis.fetch.bind(globalThis);

 function advanceRunning(){
  const running=data.tasks.running;
  if(!scenario.runningCompletesAfter||running.status!=='running')return;
  runningReads++;
  if(runningReads<scenario.runningCompletesAfter)return;
  Object.assign(running,{status:'completed',state:'completed',completed_at:new Date().toISOString(),steps:[...running.steps,{id:'s3',event_type:'workflow.completed',name:'workflow.completed',status:'completed',reason_code:'',at:new Date().toISOString()}]});
  data.calls['corr-running']=[...(data.calls['corr-running']||[]),{sequence:2,status:'completed',minute:6,seconds:2.6,prompt:'请确认计划已写入。',response:'计划已写入。',stage:'final_response'}];
  const inspection=data.workflows[running.workflow_id];inspection.intent.status='completed';inspection.allowed_actions=[];inspection.runtime={...inspection.runtime,status:'completed',close_time:new Date().toISOString()};
 }
 // Mirrors workflow_controls.go: the body must name the current run and revision;
 // the receipt is a command receipt, never the task outcome. Restart starts a
 // successor workflow and leaves the original task as recorded; cancel moves the
 // task to cancel_requested until the runtime confirms.
 function control(workflowId:string,action:string,body:any){
  const inspection=data.workflows[workflowId],target=Object.values(data.tasks).find(entry=>entry.workflow_id===workflowId);
  if(!inspection||!target)return json(404,{code:'not_found',message:'没有找到原任务。'});
  if(typeof body?.reason!=='string'||!body.reason.trim()||typeof body?.idempotencyKey!=='string'||!body.idempotencyKey)return json(400,{code:'invalid_request',message:'缺少操作原因或幂等键。'});
  if(!inspection.allowed_actions.includes(action))return json(422,{code:'workflow_action_not_allowed',message:'当前状态不允许此操作。'});
  if(body.expectedRevision!==inspection.intent.revision||body.sourceRunId!==inspection.runtime?.run_id)return json(409,{code:'workflow_revision_conflict',message:'原任务已变化，请重新读取。'});
  const now=new Date().toISOString(),commandId='cmd-'+workflowId+'-'+(inspection.commands.length+1);
  const receipt:Record<string,unknown>={command_id:commandId,workflow_id:workflowId,source_run_id:body.sourceRunId,operation:action,status:'sent',effect:action==='restart'?'successor_started':'cancel_requested'};
  if(action==='restart')receipt.successor_intent_id='owner-restart:'+target.task_id;
  if(action==='cancel'){
   Object.assign(target,{status:'cancel_requested',state:'cancel_requested',steps:[...target.steps,{id:'cmd-'+target.steps.length,event_type:'workflow.cancel_requested',name:'cancel',status:'cancel_requested',reason_code:'',at:now}]});
   inspection.intent.status='cancel_requested';inspection.intent.revision++;inspection.allowed_actions=[];
  }
  inspection.commands=[{id:commandId,action,status:'sent',created_at:now,...receipt},...inspection.commands];
  return json(202,receipt);
 }
 function resumeVisual(sessionId:string,body:any){
  const session=data.visual.session,stage=session?.submission_recovery?.stages.find(entry=>entry.stage===body?.stage);
  if(typeof body?.reason!=='string'||!body.reason.trim()||typeof body?.idempotencyKey!=='string'||!body.idempotencyKey)return json(400,{code:'invalid_request',message:'缺少核对说明或幂等键。'});
  if(!session||session.id!==sessionId||!stage||body.submissionReviewed!==true||body.expectedAttempt!==session.current_attempt||body.expectedVisualRevision!==data.visual.current_revision||body.expectedMediaRevision!==stage.revision)return json(409,{code:'visual_submission_recovery_stale',message:'原图片恢复条件已变化，请重新读取。'});
  data.visualResumes.push(body);
  session.candidate_submission_uncertain=false;session.submission_recovery={status:'unavailable',stages:[]};data.visual.current_revision++;
  return json(200,{id:'vsr-'+data.visualResumes.length,fluctlight_id:scenarioCharacter.id,session_id:sessionId,stage:body.stage,media_intent_id:stage.media_intent_id,asset_id:'asset_'+stage.media_intent_id,workflow_id:body.workflowId,source_run_id:body.sourceRunId,media_status:'completed',status:'resume_requested',command_id:'cmd-visual-'+data.visualResumes.length});
 }
 function route(method:string,url:URL,body?:any):Response|null{
  const path=url.pathname,q=url.searchParams;let match:RegExpMatchArray|null;
  if(method==='GET'&&path==='/auth/session')return json(200,{authenticated:true,actorId:scenarioOwner});
  if(method==='GET'&&path==='/api/configuration-catalog')return json(200,{endpoints:[],bindings:[],agent_model_routes:[],domain_plugins:[],values:{},effective_values:{},value_sources:{},versions:{},configured_secrets:[]});
  if(method==='GET'&&path==='/api/settings/agents')return json(200,{agents:[],capabilities:[]});
  if(method==='GET'&&path==='/api/fluctlights')return json(200,[scenarioCharacter]);
  if(method==='GET'&&path==='/api/notifications/unread-count'){const unread=data.notifications.filter(entry=>!entry.read_at);return json(200,{count:unread.length,alert_count:unread.filter(entry=>!entry.quiet).length});}
  if(method==='GET'&&path==='/api/notifications'){
   const fid=q.get('fluctlightId')||'',unread=q.get('unread')==='true';
   return json(200,{items:data.notifications.filter(entry=>(!fid||entry.fluctlight_id===fid)&&(!unread||!entry.read_at)),next_cursor:'',as_of:new Date().toISOString()});
  }
  if(method==='POST'&&path==='/api/notifications/read-all'){
   if(typeof body?.before!=='string'||!body.before||typeof body?.idempotencyKey!=='string'||!body.idempotencyKey)return json(400,{code:'invalid_request',message:'缺少读取时点或幂等键。'});
   data.readAll.push(body);const now=new Date().toISOString();let updated=0;
   for(const entry of data.notifications)if(!entry.read_at&&entry.created_at<=body.before){entry.read_at=now;updated++;}
   return json(200,{updated,before:body.before});
  }
  if(method==='GET'&&path==='/api/conversations/conv-1/messages'&&scenario.id==='inbox'){
   const created=data.notifications[0]?.created_at||new Date().toISOString();
   return json(200,{conversation:{id:'conv-1',createdByActorId:scenarioOwner,title:null,revision:3,createdAt:created,updatedAt:created},participants:[{conversationId:'conv-1',actorId:scenarioOwner,role:'owner',status:'active',joinedAt:created},{conversationId:'conv-1',actorId:scenarioCharacter.id,role:'fluctlight',status:'active',joinedAt:created}],messages:[{id:'msg-9',conversationId:'conv-1',sequence:9,authorActorId:scenarioCharacter.id,kind:'assistant',text:'今天的画画完了，傍晚的海很好看，回头给你看。',attachmentRefs:[],createdAt:created}],nextBeforeSequence:null});
  }
  if(method==='GET'&&path==='/api/fluctlights/'+encodeURIComponent(scenarioCharacter.id)+'/conversation'&&scenario.id==='chat-turn-details')return json(200,chatConversation());
  if(method==='GET'&&path==='/api/conversations/conv-chat/messages'&&scenario.id==='chat-turn-details')return json(200,chatConversation());
  if(method==='GET'&&path==='/api/pending'){
   const fid=q.get('fluctlightId')||'',kind=q.get('kind')||'';
   const groups=data.pending.filter(group=>!kind||group.kind===kind).map(group=>{const items=(group.items||[]).filter(item=>!fid||item.fluctlight_id===fid);return {...group,items,count:items.length};});
   return json(200,{groups,count:groups.reduce((sum,group)=>sum+(group.count||0),0),partial:false});
  }
  if(method==='GET'&&path==='/api/media-library')return json(200,{items:[],next_cursor:''});
  if(method==='GET'&&(match=path.match(/^\/api\/diagnostics\/tasks\/([^/]+)$/))){
   const id=decodeURIComponent(match[1]);if(id==='running')advanceRunning();
   const value=data.tasks[id];return value?json(200,value):json(404,{code:'task_not_found',message:'没有找到这个任务。'});
  }
  if(method==='GET'&&(match=path.match(/^\/api\/workflow-controls\/([^/]+)$/))){const value=data.workflows[decodeURIComponent(match[1])];return value?json(200,value):json(404,{code:'not_found',message:'没有找到原任务。'});}
  if(method==='POST'&&(match=path.match(/^\/api\/workflow-controls\/([^/]+)\/(pause|resume|cancel|restart|reset)$/)))return control(decodeURIComponent(match[1]),match[2],body);
  if(method==='GET'&&(match=path.match(/^\/api\/diagnostic-records\/([^/]+)$/))){
   const kind=decodeURIComponent(match[1]),page=(items:unknown[],cursor='')=>json(200,{items,next_cursor:cursor,snapshot:'scenario-snapshot-1',as_of:new Date().toISOString(),filters:Object.fromEntries(q),snapshot_semantics:'creation_membership; mutable states reflect each read',coverage:'actual owning records'});
   if(kind==='model-runs'){const id=q.get('correlationId')||'',rows=(data.calls[id]||[]).map((seed,index)=>callRecord(id,seed,index));if(scenario.id==='calls-loop-paged'&&id==='corr-loop')return q.get('cursor')?page(rows.slice(1)):page(rows.slice(0,1),'opaque-loop-page-2');return page(rows);}
   if(kind==='agent-runs')return page(data.agentRuns[q.get('correlationId')||'']||[]);
   if(kind==='workflow-intents'){const type=q.get('intentType'),correlation=q.get('correlationId');return page(Object.values(data.tasks).filter(entry=>(!type||entry.kind===type)&&(!correlation||entry.correlation_id===correlation)).map(entry=>({id:entry.task_id,ref:'intent:'+entry.task_id,kind:'workflow-intents',occurred_at:entry.created_at,data:{...entry,intent_id:entry.task_id,intent_type:entry.kind}})));}
   if(kind==='media-prompts')return page(data.media[q.get('correlationId')||'']||[]);
   if(kind==='events'){
    const rows=eventRecords.filter(row=>(!q.get('correlationId')||row.data.correlation_id===q.get('correlationId'))&&(!q.get('status')||row.data.payload.status===q.get('status'))&&(!q.get('q')||JSON.stringify(row).includes(q.get('q')!)));
    const offset=Number(q.get('cursor')?.match(/^events:(\d+)$/)?.[1]||0);
    return json(200,{items:rows.slice(offset,offset+3),next_cursor:rows.length>offset+3?'events:'+String(offset+3):'',snapshot:'scenario-events',as_of:'2026-11-24T08:30:00Z',filters:Object.fromEntries(q)});
   }
   if(['turns','links','media-recoveries','system_one','lifecycle'].includes(kind))return page([]);
  }
  if(method==='GET'&&(match=path.match(/^\/api\/diagnostic-records\/([^/]+)\/(.+)$/))){
   const kind=decodeURIComponent(match[1]),ref=decodeURIComponent(match[2]);
   const records=kind==='events'?eventRecords:kind==='model-runs'?Object.entries(data.calls).flatMap(([id,seeds])=>seeds.map((seed,index)=>callRecord(id,seed,index))):kind==='workflow-intents'?Object.values(data.tasks).map(task=>({kind,ref:'intent:'+task.task_id,data:{...task,intent_id:task.task_id,intent_type:task.kind},occurred_at:task.created_at})):kind==='media-prompts'?Object.values(data.media).flat():[];
   const row=records.find(row=>row.ref===ref);
   return row?json(200,row):json(404,{code:'not_found',message:'记录未读到'});
  }
  if((match=path.match(/^\/api\/fluctlights\/([^/]+)\/(visual-identity|visual-identity\/timeline|visual-brief|visual-brief\/history|visual-sessions\/([^/]+)\/resume-reviewed)$/))&&decodeURIComponent(match[1])===scenarioCharacter.id){
   const empty={items:[],next_cursor:''};
   if(method==='GET'&&match[2]==='visual-identity')return json(200,data.visual);
   if(method==='GET'&&match[2]==='visual-brief')return json(200,{fluctlight_id:scenarioCharacter.id,revision:3,brief:null});
   if(method==='GET'&&/\/(timeline|history)$/.test(match[2]))return json(200,empty);
   if(method==='POST'&&match[3])return resumeVisual(decodeURIComponent(match[3]),body);
  }
  if(method==='GET'&&path==='/api/pending'&&q.get('kind')==='failed_task'){
   const items=Object.values(data.tasks).filter(entry=>entry.status==='failed').map(entry=>({id:'workflow:'+entry.task_id,source_id:entry.task_id,fluctlight_id:entry.fluctlight_id||'',title:entry.kind,status:entry.status,href:'#/diag/task/'+entry.task_id,created_at:entry.created_at}));
   return json(200,{groups:[{kind:'failed_task',status:'ok',items,count:items.length,next_cursor:''}],count:items.length,partial:false});
  }
  return null;
 }
 globalThis.fetch=async(input:RequestInfo|URL,init?:RequestInit)=>{
  const url=new URL(input instanceof Request?input.url:String(input),location.origin);
  if(url.origin!==location.origin||!businessPath.test(url.pathname))return original(input,init);
  const method=(init?.method||(input instanceof Request?input.method:'GET')).toUpperCase();
  if(scenario.delayMs)await new Promise(resolve=>setTimeout(resolve,scenario.delayMs));
  if(scenario.failFirst?.pattern.test(url.pathname+url.search)){const count=failures.get(scenario.failFirst.pattern)||0;if(count<scenario.failFirst.times){failures.set(scenario.failFirst.pattern,count+1);return json(503,{code:'service_unavailable',message:'预览模式模拟的读取失败，请重试。'});}}
  let body:unknown;
  if(method!=='GET'){try{body=JSON.parse(String(init?.body??(input instanceof Request?await input.clone().text():''))||'null');}catch{body=null;}}
  const response=route(method,url,body);
  if(response)return response;
  const label=`${method} ${url.pathname}`;
  if(!unmatched.includes(label)){unmatched.push(label);console.warn(`[预览模式] 未模拟的业务接口：${label}`);renderBadge();}
  return json(501,{code:'mock_unmatched',message:`预览模式未模拟此接口：${label}`});
 };

 function select(next:string){
  // Drop per-owner persisted state so a new scenario never inherits drafts,
  // pending commands or view preferences from the previous one.
  for(const store of [localStorage,sessionStorage])try{for(const key of Object.keys(store))if(key.includes(scenarioOwner))store.removeItem(key);}catch{/* storage unavailable */}
  const target=scenarios.find(entry=>entry.id===next)||scenarios[0];
  history.replaceState(null,'',location.pathname+'?scenario='+encodeURIComponent(target.id)+target.hash);
  location.reload();
 }
 let badge:HTMLDetailsElement|null=null;
 function renderBadge(){
  if(!document.body){document.addEventListener('DOMContentLoaded',renderBadge,{once:true});return;}
  badge??=document.body.appendChild(document.createElement('details'));
  badge.dataset.apiScenarios=SCENARIO_MARKER;badge.setAttribute('aria-label','预览模式');
  badge.style.cssText='pointer-events:auto;position:fixed;left:8px;bottom:8px;z-index:2147483000;max-width:min(360px,calc(100vw - 16px));font:12px/1.5 Inter,"PingFang SC",sans-serif;color:var(--foreground,#2e3931);background:var(--popover,#fff);border:1px solid var(--destructive,#b94d48);border-radius:var(--radius,0.6rem);padding:4px 10px;opacity:.95';
  badge.innerHTML='';
  const summary=badge.appendChild(document.createElement('summary'));summary.style.cursor='pointer';
  summary.textContent=`预览模式 · ${scenario.label}${unmatched.length?` · 未模拟接口 ${unmatched.length}`:''}`;
  const panel=badge.appendChild(document.createElement('div'));panel.style.cssText='display:grid;gap:6px;padding:6px 0';
  const picker=panel.appendChild(document.createElement('select'));picker.setAttribute('aria-label','选择预览场景');picker.style.minHeight='32px';
  for(const entry of scenarios){const option=picker.appendChild(document.createElement('option'));option.value=entry.id;option.textContent=entry.label;option.selected=entry.id===scenario.id;}
  picker.onchange=()=>select(picker.value);
  const reset=panel.appendChild(document.createElement('button'));reset.type='button';reset.textContent='恢复本场景初始状态';reset.style.minHeight='32px';reset.onclick=()=>select(scenario.id);
  const note=panel.appendChild(document.createElement('p'));note.textContent='数据来自本地模拟，不会访问真实服务。'+(unmatched.length?'未模拟：'+unmatched.join('、'):'');
 }
 renderBadge();
}
