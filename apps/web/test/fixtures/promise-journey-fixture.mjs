// Owner requests, promise projections and accepted schedule items share one
// isolated in-memory calendar. Acceptance never fabricates fulfillment.
import {isDeepStrictEqual} from 'node:util';
export function promiseJourneyFixture({owner,fid='fluctlight-fixture-one',date,schedule,onGoal=()=>{},scenario='normal'}){
 const clone=value=>structuredClone(value),promises=new Map(),requests=new Map(),plans=new Map(),histories=new Map(),receipts=new Map(),cursors=new Map();let serial=0;
 const instant=()=>new Date().toISOString(),civil=value=>new Date(Date.parse(value)+8*3600000).toISOString().slice(0,10);
 const future=(hours)=>new Date(Date.now()+hours*3600000).toISOString();
 if(scenario==='accept'||scenario==='rich'||scenario==='conflict'){
  const seedPromise=(idx,title,lifecycle,withHistory=false)=>{
   const id='promise-accept-'+idx,reqId='promise-req-accept-'+idx,start=future(24+idx*2),end=future(26+idx*2);
   requests.set(reqId,{id:reqId,kind:'promise',fluctlight_id:fid,status:lifecycle==='rejected'?'rejected':'accepted',revision:withHistory?2:1,payload:{title,starts_at:start,due_at:end,reason:'验收约定样本 '+idx},created_at:date,updated_at:date,decided_by:'core_persona_assessment',decision_reason:lifecycle==='rejected'?'这次时间冲突，暂不安排。':'已记录约定。',result:lifecycle==='accepted'?{promise_request_id:reqId}:{},result_refs:[],tasks_state:'available',tasks:[]});
   const p={request_id:reqId,fluctlight_id:fid,title,revision:withHistory?2:1,timezone:'Asia/Shanghai',window_start:start,window_end:end,lifecycle,fulfillment_authority:'goal_commitment_evaluation',scheduled_items:[],evaluations:[],planning:[],...(lifecycle==='accepted'?{goal_id:'promise-goal-'+idx,commitment_id:'promise-commit-'+idx,intention_id:'promise-intent-'+idx}:{})};
   promises.set(reqId,p);
   if(withHistory){
    histories.set(reqId,[
     {id:'promise-hist-'+idx+'-2',request_id:reqId,fluctlight_id:fid,revision:2,operation:'rescheduled',reason:'调整到傍晚散步',occurred_at:date,source_ref:reqId,before_value:{window_start:start,window_end:end},after_value:{window_start:start,window_end:end}},
     {id:'promise-hist-'+idx+'-1',request_id:reqId,fluctlight_id:fid,revision:1,operation:'accepted',reason:'初次约定',occurred_at:date,source_ref:reqId,before_value:{},after_value:{title}}
    ]);
   }
  };
  seedPromise(1,'傍晚一起去河边散步','accepted',true);
  seedPromise(2,'周末整理旧书架','accepted',true);
  seedPromise(3,'周三晚上一起看老电影','pending',false);
  seedPromise(4,'周四午后去花店挑新花束','rejected',false);
  seedPromise(5,'周五早上分享读书笔记','fulfilled',true);
  seedPromise(6,'下周一核对旅行清单','accepted',false);
 }
 const intention=p=>({id:p.intention_id,goal_id:p.goal_id,profile_id:'sunny',action_intent:p.title,status:p.lifecycle==='cancelled'?'cancelled':'qualified',confidence:.8,starts_at:p.window_start,due_at:p.window_end});
 function projection(p){const result=clone(p);result.request=clone(requests.get(p.request_id));if(p.intention_id){result.intention=intention(p);result.commitment={id:p.commitment_id,goal_id:p.goal_id,description:p.title,status:p.lifecycle==='cancelled'?'cancelled':'active',starts_at:p.window_start,due_at:p.window_end};}result.scheduled_items=(p.scheduled_items||[]).map(row=>({...row,valid:p.lifecycle!=='cancelled'&&Date.parse(row.start_at)>=Date.parse(p.window_start)&&Date.parse(row.end_at)<=Date.parse(p.window_end)}));return result;}
 function refreshScheduleProjection(p){
  for(const link of p.scheduled_items){const calendar=schedule.schedule(p.fluctlight_id,link.local_date),item=calendar?.items.find(row=>row.id===link.schedule_item_id);if(!item)continue;const within=Date.parse(item.start_at)>=Date.parse(p.window_start)&&Date.parse(item.end_at)<=Date.parse(p.window_end);item.promise_schedule_valid=p.lifecycle!=='cancelled'&&within;item.promise_state=p.lifecycle==='cancelled'?'cancelled':within?'active':'window_changed';item.action_status=intention(p).status;schedule.replace(p.fluctlight_id,link.local_date,calendar);}
 }
 function history(p,operation,reason,before){const rows=histories.get(p.request_id)||[];rows.unshift({id:'promise-history-'+ ++serial,request_id:p.request_id,fluctlight_id:p.fluctlight_id,revision:p.revision,operation,reason,occurred_at:instant(),source_ref:p.request_id,before_value:clone(before),after_value:clone(p)});histories.set(p.request_id,rows);}
 function page(items,scope,cursor){const continuation=cursor?cursors.get(cursor):null;if(cursor&&(!continuation||continuation.scope!==scope))return null;const at=continuation?.at||0,result={items:items.slice(at,at+2),next_cursor:''};if(at+2<items.length){result.next_cursor='promise-cursor-'+ ++serial;cursors.set(result.next_cursor,{scope,at:at+2});}return result;}
 function ownerRequest(fid,kind,payload){const id='promise-owner-'+ ++serial,row={id,kind,fluctlight_id:fid,status:'pending',revision:1,payload:clone(payload),created_at:instant(),updated_at:instant(),decided_by:null,decision_reason:null,result:{},result_refs:[],tasks_state:'available',tasks:[]};requests.set(id,row);return row;}
 function advance(row){
  if(row.status==='pending'){row.status='processing';row.revision++;return;}
  if(row.status!=='processing')return;row.revision++;row.updated_at=instant();row.decided_by='core_persona_assessment';
  if(scenario==='rejected'){row.status='rejected';row.decision_reason='这次先保留当前安排，之后再商量。';if(row.kind==='promise')promises.get(row.id).lifecycle='rejected';return;}
  if(row.kind==='schedule_item_suggestion'){
   const p=row.payload,calendar=schedule.schedule(row.fluctlight_id,p.local_date);calendar.items.push({id:p.item_id,activity:p.activity,start_at:p.start_at,end_at:p.end_at,scene:p.scene,location:p.location,status:'scheduled',action_status:null,evidence_refs:p.evidence_refs});calendar.revision++;schedule.replace(row.fluctlight_id,p.local_date,calendar);schedule.touch(row.fluctlight_id);row.status='completed';row.decision_reason='已根据建议加入实际安排。';row.result={mutation_committed:true};row.result_refs=['schedule:'+calendar.id];return;
  }
  const p=promises.get(row.kind==='promise'?row.id:row.payload.promise_id),before=clone(p);
  if(row.kind==='promise'){
   p.goal_id='promise-goal-'+row.id;p.commitment_id='promise-commitment-'+row.id;p.intention_id='promise-intention-'+row.id;
   onGoal({id:p.goal_id,fluctlight_id:p.fluctlight_id,desired_outcome:p.title,description:p.title,motivation:'根据已接受的约定安排，履行仍需真实证据。',status:'active',criteria_version:1,revision:1,scope:'promise',success_criteria:['在约定窗口内完成并由评估确认'],criterion_ids:['promise-criterion-'+row.id],deadline_policy:'soft',execution:{next_step:p.title},stages:[],commitments:[{id:p.commitment_id,description:p.title,status:'active'}],evaluations:[],evidence:[],reviews:[],resolutions:[]});
  }else{p.window_start=row.payload.starts_at||p.window_start;p.window_end=row.payload.due_at;}
  p.lifecycle='accepted';p.revision++;refreshScheduleProjection(p);row.status='accepted';row.decision_reason='已记录行动意向；是否履行仍需后续实际证据。';row.result={promise_request_id:p.request_id,goal_id:p.goal_id,intention_id:p.intention_id};history(p,row.kind==='promise'?'accepted':'rescheduled',row.payload.reason,before);
 }
 function completePlan(plan){const p=promises.get(plan.promise_request_id),before=clone(p),original=schedule.schedule(plan.fluctlight_id,plan.local_date),calendar=original||{id:'promise-schedule-'+plan.request_id,revision:0,status:'accepted',local_date:plan.local_date,timezone:'Asia/Shanghai',items:[]};
  const request=requests.get(p.request_id),item={id:'promise-item-'+plan.request_id,activity:request?.activity||p.title,start_at:plan.start_at,end_at:plan.end_at,status:'scheduled',action_status:null,scene:'约定安排',location:request?.place?.name||'',...(request?.place?.id?{place_id:request.place.id}:{}),promise_request_id:p.request_id,intention_id:p.intention_id,promise_schedule_valid:true};calendar.items.push(item);calendar.revision++;schedule.replace(plan.fluctlight_id,plan.local_date,calendar);schedule.touch(plan.fluctlight_id);
  p.scheduled_items.push({schedule_id:calendar.id,schedule_item_id:item.id,local_date:calendar.local_date,start_at:item.start_at,end_at:item.end_at,valid:true});p.revision++;refreshScheduleProjection(p);plan.status='completed';plan.result={disposition:'scheduled',local_date:calendar.local_date,schedule_id:calendar.id,schedule_item_id:item.id,promise_request_id:p.request_id};history(p,'scheduled',plan.reason,before);
 }
 return {promises,requests,plans,histories,receipts,intentions:fid=>[...promises.values()].filter(p=>p.fluctlight_id===fid&&p.intention_id).map(p=>{const row=intention(p);return {id:row.id,goal_id:row.goal_id,profile_id:row.profile_id,action:row.action_intent,status:row.status,confidence:row.confidence};}),handler({path,method,body={},url,json,res}){
  const match=path.match(/^\/api\/fluctlights\/([^/]+)\/(promises(?:\/([^/]+)(?:\/(history|reschedule|cancel|retry))?)?|schedules\/([^/]+)\/items|schedules\/requests(?:\/([^/]+))?|owner-requests)$/),readOwner=path.match(/^\/api\/owner-requests\/([^/]+)$/);
  if(!match&&!readOwner)return false;if(readOwner&&!requests.has(readOwner[1]))return false;
  const send=(value,status=200)=>{json(res,clone(value),status);return true;},error=(code,message,status=409)=>send({code,message},status);
  if(readOwner){const row=requests.get(readOwner[1]);if(method==='GET'){advance(row);return send(row);}return false;}
  const fid=decodeURIComponent(match[1]),part=match[2],id=match[3]&&decodeURIComponent(match[3]),operation=match[4],scheduleId=match[5],planId=match[6]&&decodeURIComponent(match[6]);
  if(method==='GET'){
   if(part==='owner-requests')return send({items:[...requests.values()].filter(row=>row.fluctlight_id===fid),next_cursor:''});
   if(part==='promises'){const result=page([...promises.values()].filter(p=>p.fluctlight_id===fid).reverse().map(projection),JSON.stringify([owner,fid,'promises']),url.searchParams.get('cursor'));return result?send(result):error('invalid_cursor','目录游标不属于当前范围',400);}
   if(id){const p=promises.get(id);if(!p||p.fluctlight_id!==fid)return error('not_found','原约定不存在',404);if(operation==='history'){const result=page(histories.get(id)||[],JSON.stringify([owner,fid,id,'history']),url.searchParams.get('cursor'));return result?send(result):error('invalid_cursor','历史游标不属于当前约定',400);}return send(projection(p));}
   if(planId){const plan=plans.get(planId);if(!plan)return false;if(plan.fluctlight_id!==fid)return error('not_found','原安排请求不存在',404);if(plan.status==='queued')plan.status='running';else if(plan.status==='running')completePlan(plan);return send(plan);}
   return false;
  }
  if(method!=='POST')return false;if(part==='schedules/requests'&&!body.promiseId)return false;
  const key=owner+':'+body.idempotencyKey,prior=receipts.get(key),fingerprint={method,path,body};if(prior)return isDeepStrictEqual(prior.fingerprint,fingerprint)?send(prior.value,prior.status):error('idempotency_key_reused','原请求输入与身份必须保持',422);
  if(!body.idempotencyKey||!body.reason?.trim())return error('invalid_request','请保留原请求身份并填写理由',422);
  const accepted=(value,status=202)=>{receipts.set(key,{fingerprint:clone(fingerprint),value:clone(value),status});return send(value,status);};
  const rejected=(code,message,status=409)=>accepted({code,message},status);
  const validInstant=value=>typeof value==='string'&&/(?:Z|[+-]\d{2}:\d{2})$/.test(value)&&Number.isFinite(Date.parse(value));
  const validWindow=(start,end)=>validInstant(end)&&Date.parse(end)>Date.now()&&(!start||validInstant(start)&&Date.parse(start)<Date.parse(end));
  if(part==='promises'){
   if(Object.keys(body).some(key=>!['title','dueAt','startsAt','reason','idempotencyKey'].includes(key)))return error('invalid_request','普通约定提议不接收额外字段',400);
   if(!body.title?.trim()||!validWindow(body.startsAt,body.dueAt))return error('invalid_request','约定内容和未来窗口需要核对',422);const row=ownerRequest(fid,'promise',{title:body.title,starts_at:body.startsAt||instant(),due_at:body.dueAt,reason:body.reason});
   promises.set(row.id,{request_id:row.id,fluctlight_id:fid,title:body.title,revision:1,timezone:'Asia/Shanghai',window_start:row.payload.starts_at,window_end:body.dueAt,lifecycle:'pending',fulfillment_authority:'goal_commitment_evaluation',scheduled_items:[],evaluations:[],planning:[]});return accepted({request:row,audit_id:'promise-audit-'+serial});
  }
  if(scheduleId){const calendar=schedule.schedule(fid);if(!calendar||calendar.id!==scheduleId||calendar.revision!==body.expectedRevision||schedule.context(fid)!==body.expectedLifeContextRevision)return error('revision_conflict','日程或生活版本已变化');if(!body.activity?.trim()||!validWindow(body.startAt,body.endAt)||civil(body.startAt)!==calendar.local_date)return error('invalid_request','请核对当天日程的未来时间',422);
   const row=ownerRequest(fid,'schedule_item_suggestion',{operation:'create',schedule_id:calendar.id,item_id:'suggested-item-'+ ++serial,local_date:calendar.local_date,activity:body.activity,start_at:body.startAt,end_at:body.endAt,scene:body.scene,location:body.location,evidence_refs:body.evidenceRefs,reason:body.reason});return accepted({request:row,audit_id:'schedule-audit-'+serial});
  }
  const p=promises.get(id||body.promiseId);if(!p||p.fluctlight_id!==fid)return error('not_found','原约定不存在',404);
  if(operation){if(scenario==='conflict'||body.expectedRevision!==p.revision)return rejected('revision_conflict','约定版本已变化');
   if(operation==='reschedule'){if(!p.intention_id||['fulfilled','cancelled'].includes(p.lifecycle))return rejected('invalid_request','原约定当前不能改期',422);if(Object.keys(body).some(key=>!['expectedRevision','dueAt','startsAt','reason','idempotencyKey'].includes(key))||!validWindow(body.startsAt||p.window_start,body.dueAt))return rejected('invalid_request','请核对新的未来期限',422);const row=ownerRequest(fid,'promise_reschedule',{promise_id:p.request_id,starts_at:body.startsAt,due_at:body.dueAt,reason:body.reason});return accepted({request:row,audit_id:'promise-audit-'+serial});}
   if(operation==='cancel'){if(p.lifecycle==='fulfilled')return rejected('invalid_request','已履行约定保留原事实',422);const before=clone(p);p.lifecycle='cancelled';p.revision++;const original=requests.get(p.request_id);if(original){original.status='cancelled';original.revision++;}refreshScheduleProjection(p);history(p,'cancelled',body.reason,before);return accepted({promise:clone(p),audit_id:'promise-audit-'+serial,operation:'cancel'},200);}
   if(operation==='retry'){if(p.intention_id||!['failed','deferred','awaiting_goal'].includes(p.lifecycle)||Date.parse(p.window_end)<=Date.now())return rejected('invalid_request','原约定当前不能重试',422);const before=clone(p),original=requests.get(p.request_id);original.status='pending';original.revision++;p.lifecycle='pending';p.revision++;history(p,'retry_requested',body.reason,before);return accepted({promise:clone(p),audit_id:'promise-audit-'+serial,operation:'retry'},200);}
  }
  if(part==='schedules/requests'){
   const calendar=schedule.schedule(fid,body.localDate);if(p.revision!==body.expectedPromiseRevision||(calendar?.revision||0)!==body.expectedRevision||schedule.context(fid)!==body.expectedLifeContextRevision)return error('revision_conflict','约定或日程版本已变化');
   if(p.lifecycle!=='accepted'||!validWindow(body.startAt,body.endAt)||Date.parse(body.startAt)<Date.parse(p.window_start)||Date.parse(body.endAt)>Date.parse(p.window_end)||civil(body.startAt)!==body.localDate||civil(body.endAt)!==body.localDate)return error('invalid_request','安排须在约定的未来窗口内',422);
   const request_id='promise-plan-'+ ++serial,plan={request_id,fluctlight_id:fid,kind:'promise',promise_request_id:p.request_id,local_date:body.localDate,timezone:'Asia/Shanghai',status:'queued',result:{},error_code:null,task_id:'promise-plan-task-'+serial,created_at:instant(),updated_at:instant(),start_at:body.startAt,end_at:body.endAt,reason:body.reason};plans.set(request_id,plan);return accepted(plan);
  }
  return false;
 }};
}
