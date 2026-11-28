// Notifications and pending projections share the same fictional domain
// records as their source pages. Reading a notice never settles its source.
import {isDeepStrictEqual} from 'node:util';
export function operationsJourneyFixture({owner,fid,date,characters,profile,tasks,scenario='normal'}){
 const clone=value=>structuredClone(value),notices=new Map(),receipts=new Map(),cursors=new Map();let serial=0,seeded=false,pendingReads=0;
 const kinds=['capability','persona_proposal','studio_apply','failed_task','owner_request'];
 const capHref=(actor,id)=>`#/c/${actor}/governance/capability/${id}`;
 function seed(){if(seeded)return;seeded=true;const state=profile(fid),original=state.capabilities[0];
  for(let n=2;n<=3;n++)state.capabilities.push({...clone(original),id:fid+'-capability-'+n,title:n===2?'整理阅读摘记的能力需求':'查阅已保存的画作来源',capability_key:'fixture.read.'+n});
  const task=[...tasks.values()][0];
  const rows=[['notice-capability',fid,'阅读记录需要你核对','capability.requested',capHref(fid,original.id),false],['notice-quiet',fid,'阅读偏好形成了一条提议','persona.proposed',`#/c/${fid}/governance/foundation/${fid}-foundation-proposed`,true],['notice-task',fid,'一项运行准备需要继续','task.failed',`#/diag/task/${task.task_id}`,false],['notice-second',characters[1].id,'另一位角色的能力需求','capability.requested',capHref(characters[1].id,characters[1].id+'-capability-one'),false],['notice-read',fid,'已经看过的阅读提醒','capability.requested',capHref(fid,original.id),false]];
  for(const [id,actor,title,kind,link,quiet]of rows)notices.set(id,{id,owner_actor_id:owner,fluctlight_id:actor,title,body:'这是一条隔离通知，打开原来源后再决定如何处理。',source_kind:kind,source_id:id,link,quiet,read_at:id==='notice-read'?date:null,source_occurred_at:date,created_at:date});
 }
 const counts=()=>{const unread=[...notices.values()].filter(row=>!row.read_at);return {count:unread.length,alert_count:unread.filter(row=>!row.quiet).length};};
 function allPending(){
  const rows=Object.fromEntries(kinds.map(kind=>[kind,[]]));
  for(const character of characters){const actor=character.id,state=profile(actor);
   for(const row of state.capabilities.filter(row=>['proposed','reviewing'].includes(row.status)))rows.capability.push({id:row.id,fluctlight_id:actor,title:row.title,status:row.status,href:capHref(actor,row.id),created_at:row.created_at});
   for(const row of state.foundations.filter(row=>row.status==='proposed'))rows.persona_proposal.push({id:row.id,fluctlight_id:actor,title:'核对阅读习惯的身份提议',status:row.status,href:`#/c/${actor}/governance/foundation/${row.id}`,created_at:row.created_at});
  }
  for(const task of tasks.values())if(task.status==='failed'&&!task.successor_intent_id)rows.failed_task.push({id:task.task_id,fluctlight_id:task.fluctlight_id,title:'运行准备检查',status:'failed',href:'#/diag/task/'+task.task_id,created_at:task.created_at});
  return rows;
 }
 function paginate(items,scope,cursor){const continuation=cursor?cursors.get(cursor):null;if(cursor&&(!continuation||!isDeepStrictEqual(continuation.scope,scope)))return null;const at=continuation?.at||0,result={items:items.slice(at,at+2),next_cursor:''};if(at+2<items.length){result.next_cursor='operations-cursor-'+ ++serial;cursors.set(result.next_cursor,{scope:clone(scope),at:at+2});}return result;}
 return {notices,receipts,handler({path,method,body={},url,json,res}){
  if(!path.startsWith('/api/notifications')&&!['/api/pending','/api/pending/count','/fixture/operations/status'].includes(path))return false;seed();
  const send=(value,status=200)=>{json(res,clone(value),status);return true;},error=(code,status=409)=>send({code,message:code},status),actor=url.searchParams.get('fluctlightId')||'';
  if(path==='/fixture/operations/status')return send({notices:[...notices.values()],pending:allPending(),counts:counts()});
  if(path==='/api/notifications/unread-count'&&method==='GET')return send(counts());
  if(path==='/api/notifications'&&method==='GET'){
   const unread=url.searchParams.get('unread')==='true',rows=[...notices.values()].filter(row=>(!actor||row.fluctlight_id===actor)&&(!unread||!row.read_at)),page=paginate(rows,{owner,actor,unread,kind:'notification'},url.searchParams.get('cursor'));return page?send({...page,as_of:date}):error('invalid_cursor');
  }
  if(path.startsWith('/api/pending')&&method==='GET'){
   const rows=allPending(),kind=url.searchParams.get('kind')||'';for(const key of kinds)rows[key]=rows[key].filter(row=>!actor||row.fluctlight_id===actor);
   if(path.endsWith('/count'))return send({count:Object.values(rows).reduce((sum,items)=>sum+items.length,0),partial:false});
   if(!kind)pendingReads++;const partial=scenario==='partial-once'&&pendingReads===1;
   const groups=[];for(const key of kinds.filter(key=>!kind||key===kind)){const page=paginate(rows[key],{owner,actor,kind:key},url.searchParams.get('cursor'));if(!page)return error('invalid_cursor');groups.push(partial&&key==='persona_proposal'?{kind:key,status:'error',count:null,items:[],next_cursor:'',message:'身份提议来源暂未完整读到'}:{kind:key,status:'ok',count:rows[key].length,...page});}
   return send({groups,count:groups.reduce((sum,row)=>sum+(row.count||0),0),partial});
  }
  const read=path.match(/^\/api\/notifications\/([^/]+)\/read$/);if(method==='POST'&&(read||path==='/api/notifications/read-all')){
   if(!body.idempotencyKey)return error('invalid_request',422);const key=owner+':'+body.idempotencyKey,prior=receipts.get(key),fingerprint={path,body};if(prior)return isDeepStrictEqual(prior.fingerprint,fingerprint)?send(prior.result):error('idempotency_conflict');let result;
   if(read){const row=notices.get(decodeURIComponent(read[1]));if(!row)return error('not_found',404);row.read_at ||= date;result={id:row.id,read_at:row.read_at};}
   else{if(!Number.isFinite(Date.parse(body.before)))return error('invalid_request',422);if(!notices.has('notice-late')){const later=new Date(Date.parse(date)+600000).toISOString();notices.set('notice-late',{...clone(notices.get('notice-capability')),id:'notice-late',title:'本次读取后才到达的新通知',created_at:later,source_occurred_at:later,read_at:null});}let updated=0;for(const row of notices.values())if(!row.read_at&&Date.parse(row.created_at)<=Date.parse(body.before)){row.read_at=date;updated++;}result={updated,before:body.before};}
   receipts.set(key,{fingerprint:clone(fingerprint),result:clone(result)});return send(result);
  }
  return false;
 }};
}
