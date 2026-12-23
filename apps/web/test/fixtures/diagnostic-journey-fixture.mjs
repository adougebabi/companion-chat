// Fictional diagnostic records with real control identities and snapshot
// membership. No runtime, user backend or external service is contacted.
import {isDeepStrictEqual} from 'node:util';
export function diagnosticJourneyFixture({owner,fid,date,scenario='normal'}){
 const clone=value=>structuredClone(value),workflows=new Map(),tasks=new Map(),receipts=new Map(),snapshots=new Map(),cursors=new Map(),sources=new Map();let serial=0;
 const originalId='platform-task-journey',workflowId='platform-workflow-journey',correlation='journey-correlation';
 function register(id,wf,status){
  const task={task_id:id,workflow_id:wf,fluctlight_id:fid,kind:'platform.control',world_id:'fixture-world',world_name:'温和魔法世界',status,runs:1,correlation_id:correlation,created_at:date,started_at:date,completed_at:status==='failed'?date:null,source:status==='failed'?{last_error:'隔离执行器未完成原任务'}:{},steps:[{id:'control-start',name:'读取原输入',status:'completed',at:date},{id:'control-execute',name:'执行运行检查',status,at:date}],has_more_steps:false};tasks.set(id,task);
  const snapshot={intent:{intent_id:id,workflow_id:wf,intent_type:'platform.control',status:status==='running'?'started':status,revision:3,task_queue:'fixture-control',payload:{fluctlight_id:fid,correlation_id:correlation}},runtime:{workflow_id:wf,run_id:'run-'+id,status,control_state:'running',control_actions:['pause','resume'],history_length:4,start_time:date},runtime_state:'available',recovery:{mode:'generic_control',href:'',label:'',reason:'原输入与失败记录保留'},commands:[],commands_has_more:false,control_semantics:'命令受理与执行结果分别读取'};workflows.set(wf,snapshot);return snapshot;
 }
 register(originalId,workflowId,scenario==='running'?'running':'failed');
 if(scenario==='accept'||scenario==='rich'||scenario==='t194'){
  register('persona-compile-failed','workflow-persona-compile-failed','failed');
  const compileTask=tasks.get('persona-compile-failed');
  compileTask.kind='persona.compile';
  compileTask.source={last_error:'模型返回的人格编译结果缺少有效结构',error_code:'persona_compile_failed'};
  compileTask.steps=[{id:'compile-start',name:'读取人格草稿',status:'completed',at:date},{id:'compile-run',name:'编译运行人格',status:'failed',reason_code:'persona_compile_failed',at:date}];
  register('t194-zero-runs-task','workflow-t194-zero-runs','failed');
  const t194Task=tasks.get('t194-zero-runs-task');
  t194Task.kind='cognition.processing';
  t194Task.runs=0;
  t194Task.correlation_id='t194-zero-runs-correlation';
  t194Task.source={last_error:'生命周期已多次启动但尝试计数未更新',error_code:'adk_run_failed'};
 }
 const wrapper=(kind,id,data)=>({id,ref:id,kind,occurred_at:date,data});
 sources.set('events',Array.from({length:3},(_,index)=>wrapper('events','journey-event-'+index,{id:'journey-event-'+index,event_type:'journey.control.observed',severity:'info',fluctlight_id:fid,correlation_id:correlation,intent_id:originalId,workflow_id:workflowId,run_id:'run-'+originalId,created_at:date,payload:{status:'recorded',safe_cause:'隔离运行记录：已记录步骤'}})));
 sources.set('model-runs',Array.from({length:2},(_,index)=>wrapper('model-runs','journey-model-'+index,{id:'journey-model-'+index,fluctlight_id:fid,correlation_id:correlation,logical_run_id:'journey-logical-run',role:'generic_llm',binding_role:'generic_llm',scenario:'wake_up',sequence:index+1,stage:index?'completed':'failed',model_id:'fixture-model',latency_ms:20,status:index?'completed':'failed',prompt:[{role:'user',content:'隔离保存的请求内容'}],response:index?'隔离保存的第二次返回':null,error_code:index?null:'provider_request_failed',created_at:date})));
 for(const kind of ['agent-runs','turns','links','media-prompts','media-recoveries','system_one','audit','harm','lifecycle'])sources.set(kind,[]);
 if(scenario==='accept'||scenario==='rich'||scenario==='t194'){
  sources.set('lifecycle',[
   wrapper('lifecycle','t194-lifecycle-1',{id:'t194-lifecycle-1',event_type:'execution.started',status:'running',fluctlight_id:fid,correlation_id:'t194-zero-runs-correlation',intent_id:'t194-zero-runs-task',workflow_id:'workflow-t194-zero-runs',created_at:date,payload:{attempt:1,status:'started'}}),
   wrapper('lifecycle','t194-lifecycle-2',{id:'t194-lifecycle-2',event_type:'execution.started',status:'running',fluctlight_id:fid,correlation_id:'t194-zero-runs-correlation',intent_id:'t194-zero-runs-task',workflow_id:'workflow-t194-zero-runs',created_at:date,payload:{attempt:2,status:'started'}}),
   wrapper('lifecycle','t194-lifecycle-3',{id:'t194-lifecycle-3',event_type:'execution.started',status:'running',fluctlight_id:fid,correlation_id:'t194-zero-runs-correlation',intent_id:'t194-zero-runs-task',workflow_id:'workflow-t194-zero-runs',created_at:date,payload:{attempt:3,status:'started'}}),
  ]);
 }
 if(scenario==='accept'||scenario==='rich'){
  sources.get('events').push(
   wrapper('events','accept-event-switch',{id:'accept-event-switch',event_type:'persona.schedule_switch',severity:'info',fluctlight_id:fid,correlation_id:correlation,intent_id:originalId,created_at:date,payload:{status:'completed',from_profile_id:'sunny',to_profile_id:'quiet',reason:'夜间时段自动切换'}}),
   wrapper('events','accept-event-select',{id:'accept-event-select',event_type:'context.select',severity:'info',fluctlight_id:fid,correlation_id:correlation,intent_id:originalId,created_at:date,payload:{status:'completed',selected_count:2,fallback_used:false}}),
   wrapper('events','accept-event-compile',{id:'accept-event-compile',event_type:'persona.compile.failed',severity:'error',fluctlight_id:fid,correlation_id:correlation,intent_id:'persona-compile-failed',created_at:date,payload:{status:'failed',error_code:'persona_compile_failed'}})
  );
  sources.set('model-runs',[
   wrapper('model-runs','accept-model-fallback-0',{id:'accept-model-fallback-0',fluctlight_id:fid,correlation_id:correlation,logical_run_id:'accept-turn-run',role:'conversation_reply',binding_role:'conversation_reply',scenario:'conversation',sequence:1,stage:'failed',model_id:'primary-model',latency_ms:420,status:'failed',prompt:{messages:[{role:'system',content:'第一行规则\n第二行规则'},{role:'user',content:'你好\n能发张照片吗'}],model:'primary-model'},response:null,error_code:'provider_request_failed',error:{message:'主模型超时，准备切换备用模型'},created_at:date,started_at:date,completed_at:date}),
   wrapper('model-runs','accept-model-fallback-1',{id:'accept-model-fallback-1',fluctlight_id:fid,correlation_id:correlation,logical_run_id:'accept-turn-run',role:'conversation_reply',binding_role:'conversation_reply',scenario:'conversation',sequence:2,stage:'completed',model_id:'fallback-model',latency_ms:680,status:'completed',prompt:{messages:[{role:'system',content:'回退规则\n保持自然语气'},{role:'user',content:'你好\n能发张照片吗'}],model:'fallback-model',tools:[{type:'function',function:{name:'capability_catalog'}}]},response:{choices:[{message:{content:'好呀，我刚拍了一张。\n你看这束光怎么样？',tool_calls:[{id:'call_accept_1',type:'function',function:{name:'capability_catalog',arguments:'{"names":[]}'}}]}}]},created_at:date,started_at:date,completed_at:date})
  ]);
  sources.set('media-prompts',[
   wrapper('media-prompts','accept-media-prompt-0',{id:'media-prompt-0',fluctlight_id:fid,correlation_id:correlation,status:'completed',model_id:'flux-fixture',provider_prompt:'柔和晨光，窗边微笑半身照\n自然色调，胶片质感',negative_prompt:'模糊, 畸变',parameters:{steps:20,width:768,height:1024,cfg:6.5},workflow_id:'portrait-workflow',result:{asset_id:'replica-forest'},execution:{intent_id:originalId},created_at:date})
  ]);
  sources.set('agent-runs',[
   wrapper('agent-runs','accept-agent-switch',{id:'accept-agent-switch',fluctlight_id:fid,correlation_id:correlation,agent_id:'persona.schedule_switch',status:'completed',sequence:1,created_at:date,details:{from_profile_id:'sunny',to_profile_id:'quiet'}}),
   wrapper('agent-runs','accept-agent-context',{id:'accept-agent-context',fluctlight_id:fid,correlation_id:correlation,agent_id:'context.select',status:'completed',sequence:2,created_at:date,details:{selected_refs:['memory-1','memory-2']}}),
   wrapper('agent-runs','accept-agent-reply',{id:'accept-agent-reply',fluctlight_id:fid,correlation_id:correlation,agent_id:'conversation_reply',status:'completed',sequence:3,created_at:date,details:{tool_calls:['capability_catalog','media.image.generate'],fallback_model:'fallback-model'}})
  ]);
 }
 function rows(kind){return kind==='workflow-intents'?[...tasks.values()].map(task=>wrapper(kind,task.task_id,{...clone(task),intent_id:task.task_id,intent_type:task.kind,attempt_count:task.runs})):sources.get(kind);}
 function filters(url){return Object.fromEntries([...url.searchParams].filter(([key,value])=>!['cursor','snapshot','limit','dataset'].includes(key)&&value));}
 function matches(row,filter){const d=row.data;return Object.entries(filter).every(([key,value])=>{
  const property={fluctlightId:'fluctlight_id',worldId:'world_id',correlationId:'correlation_id',runId:'run_id',workflowId:'workflow_id',intentId:'intent_id',intentType:'intent_type',eventType:'event_type',role:'binding_role',level:'severity',severity:'severity',status:'status'}[key];
  if(property)return String(d[property]??(key==='status'?d.payload?.status:'')??'')===value;
  if(key==='q')return JSON.stringify(d).includes(value);if(key==='qAny')return value.split(',').some(text=>JSON.stringify(d).includes(text));
  if(key==='from')return Date.parse(row.occurred_at)>=Date.parse(value);if(key==='to')return Date.parse(row.occurred_at)<=Date.parse(value);return true;
 });}
 function page(kind,url){
  const applied=filters(url),cursor=url.searchParams.get('cursor'),continuation=cursor?cursors.get(cursor):null;let token=url.searchParams.get('snapshot')||continuation?.snapshot;
  if(!token){token='diagnostic-snapshot-'+ ++serial;snapshots.set(token,{kind,filters:clone(applied),members:rows(kind).filter(row=>matches(row,applied)).map(row=>row.ref),membersByKind:Object.fromEntries([...sources.keys(),'workflow-intents'].map(source=>[source,rows(source).filter(row=>matches(row,applied)).map(row=>row.ref)])),as_of:date});}
  const snapshot=snapshots.get(token);if(!snapshot||snapshot.kind!==kind||!isDeepStrictEqual(snapshot.filters,applied)||cursor&&!continuation)return {error:{code:'invalid_cursor'},status:409};
  const all=snapshot.members.map(ref=>rows(kind).find(row=>row.ref===ref)).filter(Boolean),start=continuation?.at||0,size=Math.min(Number(url.searchParams.get('limit'))||20,2),items=all.slice(start,start+size);let next='';
  if(start+size<all.length){next='diagnostic-cursor-'+ ++serial;cursors.set(next,{snapshot:token,at:start+size});}
  return {value:{items,next_cursor:next,snapshot:token,as_of:snapshot.as_of,filters:applied,snapshot_semantics:'creation_membership; mutable states reflect each read',coverage:'isolated retained records'}};
 }
 function allowed(snapshot){const status=snapshot.runtime.status;if(['running','paused'].includes(status))return ['cancel',snapshot.runtime.control_state==='paused'?'resume':'pause','reset'];return ['completed','failed','cancelled','canceled'].includes(status)?['restart','reset']:[];}
 return {tasks,workflows,sources,receipts,snapshots,handler({path,method,body={},url,json,res}){
  const send=(value,status=200)=>{json(res,clone(value),status);return true;},error=(code,status=409)=>send({code,message:code},status);
  if(scenario==='debug-disabled'&&(path.startsWith('/api/diagnostic-records/')||path==='/api/diagnostic-export'||path.startsWith('/api/diagnostics/turns/'))){
   return send({code:'diagnostic_debug_read_disabled',message:'Diagnostic debug reading is disabled'},403);
  }
  if(path.startsWith('/api/diagnostics/turns/')&&method==='GET'){
   const turnId=decodeURIComponent(path.split('/').at(-1));
   return send({turnId,modelRuns:sources.get('model-runs')||[],agentRuns:sources.get('agent-runs')||[]});
  }
  if(path==='/fixture/diagnostics/late-event'&&method==='POST'){const id='journey-late-'+ ++serial;const row=wrapper('events',id,{...clone(sources.get('events')[0]?.data||{}),id,event_type:'journey.control.observed',severity:'info',fluctlight_id:fid,correlation_id:correlation,created_at:date,payload:{status:'recorded',safe_cause:'隔离运行记录：快照建立后才写入的旧时间记录'}});sources.get('events').push(row);return send(row);}
  if(path==='/api/pending'&&method==='GET'){
   const failed=[...tasks.values()].filter(row=>row.status==='failed'&&!row.successor_intent_id);const kinds=['capability','persona_proposal','studio_apply','failed_task','owner_request'];return send({groups:kinds.filter(kind=>!url.searchParams.get('kind')||url.searchParams.get('kind')===kind).map(kind=>({kind,status:'ok',count:kind==='failed_task'?failed.length:0,items:kind==='failed_task'?failed.map(task=>({id:task.task_id,title:'运行控制检查',fluctlight_id:fid,status:task.status,href:'/diag/task/'+task.task_id,created_at:date,task_id:task.task_id,intent_type:task.kind})):[],next_cursor:''}))});
  }
  if(path.startsWith('/api/diagnostics/tasks/')&&method==='GET'){
   const id=decodeURIComponent(path.split('/').at(-1)),task=tasks.get(id);if(!task)return error('not_found',404);
   if(id!==originalId&&task.status==='running'&&((task._reads=(task._reads||0)+1)>=3)){task.status='completed';task.completed_at=date;task.steps[1].status='completed';const snapshot=workflows.get(task.workflow_id);snapshot.intent.status='completed';snapshot.runtime.status='completed';}
   return send(task);
  }
  const control=path.match(/^\/api\/workflow-controls\/([^/]+)(?:\/(.*))?$/);
  if(control){
   const wf=decodeURIComponent(control[1]),action=control[2]||'',snapshot=workflows.get(wf);if(!snapshot)return error('workflow_not_found',404);
   if(method==='GET'){
    if(action==='history')return send({workflow_id:wf,run_id:snapshot.runtime.run_id,items:[{id:4,type:'WorkflowTaskCompleted',at:date,resettable:true,details:{result:'已确认原输入'}}],next_cursor:'',complete:true});
    return send({...snapshot,allowed_actions:allowed(snapshot)});
   }
   if(!['restart','reset','pause','resume','cancel'].includes(action))return false;
   if(!body.idempotencyKey||!body.reason?.trim()||!Number.isSafeInteger(body.expectedRevision)||action==='reset'&&(!Number.isSafeInteger(body.historyPoint)||body.historyPoint!==4))return error('invalid_request',400);
   const key=owner+':'+body.idempotencyKey,prior=receipts.get(key),fingerprint={path,body};if(prior)return isDeepStrictEqual(prior.fingerprint,fingerprint)?send(prior.result):error('idempotency_conflict');
   if(body.sourceRunId!==snapshot.runtime.run_id||body.expectedRevision!==snapshot.intent.revision)return error('revision_conflict');if(!allowed(snapshot).includes(action))return error('workflow_domain_recovery_required',422);
   const id='workflow-command-'+ ++serial,result={command_id:id,workflow_id:wf,source_run_id:body.sourceRunId,operation:action,status:'sent',effect:'request_sent; observe runtime and domain outcome independently'};
   if(action==='restart'){
    const successor='owner_restart_intent:'+id,nextWf='owner-restart:'+id,next=register(successor,nextWf,'running');result.execution=clone(next.runtime);result.successor_intent_id=successor;tasks.get(snapshot.intent.intent_id).successor_intent_id=successor;
   }else if(action==='reset'){snapshot.runtime.run_id='reset-run-'+ ++serial;snapshot.runtime.status='running';snapshot.runtime.control_state='running';result.execution=clone(snapshot.runtime);}
   else if(action==='pause')snapshot.runtime.control_state='paused';else if(action==='resume')snapshot.runtime.control_state='running';else{snapshot.runtime.status='cancelled';const task=tasks.get(snapshot.intent.intent_id);task.status='cancelled';task.completed_at=date;}
   // Signals/restarts do not invent an original intent revision change.
   snapshot.commands.push({id,action,status:'sent',reason:body.reason,result:clone(result),created_at:date});receipts.set(key,{fingerprint:clone(fingerprint),result:clone(result)});return send(result);
  }
  if(path==='/api/diagnostic-export'&&method==='GET'){
   const kind=url.searchParams.get('dataset')||'events',applied=filters(url),records=rows(kind);if(!records)return error('invalid_dataset',400);const selected=records.filter(row=>matches(row,applied)),snapshot='export-snapshot-'+ ++serial;
   const lines=[{type:'manifest',format:'fluctlight.diagnostics.jsonl.v2',snapshot,consistency:'repeatable_read',filters:applied,datasets:[kind],exported_at:date},...selected.map(record=>({type:'record',dataset:kind,record})),{type:'end',complete:true,counts:{[kind]:selected.length},snapshot}];res.writeHead(200,{'content-type':'application/x-ndjson','cache-control':'no-store'});res.end(lines.map(row=>JSON.stringify(row)).join('\n')+'\n');return true;
  }
  if(path==='/api/diagnostic-records/clear'&&method==='POST'){
   const key=owner+':'+body.idempotencyKey,prior=receipts.get(key),fingerprint={path,body};if(prior)return isDeepStrictEqual(prior.fingerprint,fingerprint)?send(prior.result):error('idempotency_conflict');
   const snapshot=snapshots.get(body.snapshot);if(!body.idempotencyKey||!body.confirm||!body.reason?.trim()||!snapshot||body.before!==snapshot.as_of||!isDeepStrictEqual(body.filters,snapshot.filters)||!Array.isArray(body.datasets)||body.datasets.some(kind=>!['events','model-runs','turns','links'].includes(kind)))return error('invalid_request',400);
   const counts={};for(const kind of body.datasets){const before=sources.get(kind)||[],after=before.filter(row=>!(snapshot.membersByKind[kind]?.includes(row.ref)&&Date.parse(row.occurred_at)<=Date.parse(body.before)&&matches(row,snapshot.filters)));counts[kind]=before.length-after.length;sources.set(kind,after);}
   const result={id:'diagnostic-clear-'+ ++serial,cleared:Object.values(counts).reduce((a,b)=>a+b,0),counts,before:body.before,snapshot:body.snapshot,domain_history_preserved:true,audit_id:'fixture-clear-audit'};receipts.set(key,{fingerprint:clone(fingerprint),result:clone(result)});return send(result);
  }
  const record=path.match(/^\/api\/diagnostic-records\/([^/]+)(?:\/(.+))?$/);
  if(record&&method==='GET'){
   const kind=decodeURIComponent(record[1]);if(!rows(kind))return false;
   if(record[2]){const row=rows(kind).find(row=>row.ref===decodeURIComponent(record[2]));return row?send(row):error('not_found',404);}
   const result=page(kind,url);return send(result.error||result.value,result.status||200);
  }
  return false;
 }};
}
