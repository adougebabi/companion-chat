import test from 'node:test';
import assert from 'node:assert/strict';
import {fileURLToPath} from 'node:url';
import {createServer} from './support/module-server.mjs';
import {installDOM,mountReact,React,act} from './helpers/react-dom.mjs';
import {proxy,snapshot,subscribe} from 'valtio/vanilla';
import {nativeScheduleWorkspace} from './support/native-schedule-workspace.mjs';
const env=installDOM(),vite=await createServer({root:fileURLToPath(new URL('../',import.meta.url)),appType:'custom',logLevel:'silent',server:{middlewareMode:true}});
test.after(async()=>{await vite.close();env.restore();});
const load=path=>vite.ssrLoadModule('/src/'+path);
const {approvedRoute}=await load('approved-ui/routing.mjs');
const {createPromiseCommand,promiseCommandKey,pendingPromiseOperation}=await load('state/promise-command.mjs');
const {promiseActivity,promisePlace,promiseLabel,intentionText}=await load('approved-ui/promise-presentation.mjs');
const owner='promise-owner',fid='promise-person',time='2030-01-02T09:00:00+08:00';
const row=(id='p-one',revision=1)=>({request_id:id,fluctlight_id:fid,revision,title:'一起分享一本书',lifecycle:'accepted',window_start:time,window_end:'2030-01-02T12:00:00+08:00',intention_id:'i-one',intention:{status:'qualified'},scheduled_items:[]});
function storage(){const data=new Map();return {data,getItem:key=>data.get(key)??null,setItem:(key,value)=>data.set(key,value),removeItem:key=>data.delete(key)};}
function model(options={}){
 const disk=options.disk||storage(),writes=[],reads=[];
 const life={readPromise:async(_fid,id)=>{reads.push(id);return row(id);},...options.life};
 const client={proposePromise:async(_fid,body)=>{writes.push(body);return {request:{id:'p-new',fluctlight_id:fid}};},promiseCommand:async(_fid,id,operation,body)=>{writes.push({operation,...body});return {promise:{request_id:id}};},reschedulePromise:async(_fid,id,body)=>{writes.push(body);return {request:{id:'move-request',fluctlight_id:fid}};},...options.client};
 const command=createPromiseCommand({owner,fid,mode:options.mode||'propose',promise:options.promise,client,life,ownerCurrent:options.current||(()=>true),storage:()=>disk,now:()=>Date.parse('2026-11-16T00:00:00Z'),onSaved:options.onSaved});
 command.start();return {command,disk,client,life,writes,reads};
}

test('old schedule links redirect to native tabs, retain date/source and never revive legacy routes',()=>{
 for(const [path,tab] of [['/planning','promises'],['/planning?section=promises','promises'],['/planning?section=intentions','promises'],['/planning?section=upcoming','promises'],['/planning?section=today','timeline'],['/planning?section=habits','habits'],['?section=promises','promises']]){
  const suffix=path.includes('?')?'&':'?',route=approvedRoute('#/c/A/life/schedule'+path+suffix+'date=2030-01-02&returnTo=%23%2Finbox');
  assert.equal(route.page,'日程');assert.equal(route.feature,undefined);assert.equal(route.path,'/c/A/life/schedule');assert.equal(route.query.get('tab'),tab);assert.equal(route.query.get('date'),'2030-01-02');assert.equal(route.query.get('returnTo'),'#/inbox');assert.equal(route.query.has('section'),false);assert.ok(route.redirectHash);
  assert.equal(approvedRoute(route.redirectHash).redirectHash,undefined);
 }
 assert.equal(approvedRoute('#/c/A/life/schedule/planning?legacy=1').removed,true);
 assert.equal(approvedRoute('#/c/A/life/schedule?tab=promises').redirectHash,undefined);
});

test('promise reading uses actual activity/place and intention action without inventing fulfillment',()=>{
 const p={...row(),request:{activity:'分享读书摘记',place:{id:'private-place',name:'河岸书店',text:'靠窗阅读角'},payload:{activity:'不可冒用的另一层'}}};
 assert.equal(promiseActivity(p),'分享读书摘记');assert.equal(promisePlace(p),'河岸书店 · 靠窗阅读角');assert.equal(intentionText({action:'保留真实意向',action_intent:'旧别名'}),'保留真实意向');assert.match(promiseLabel({...p,intention:{status:'completed'}}.lifecycle),/已接受.*待证据/);assert.equal(promiseActivity({request:{payload:{activity:'不能猜测'}}}),'');
});

test('native proposal restores the legacy pending key, retries exact input and preserves a newer draft',async()=>{
 const disk=storage(),original={title:'原来的邀请',dueAt:'2030-01-02T12:00:00+08:00',reason:'原来的原因',startsAt:time},key=promiseCommandKey(owner,fid,'');
 disk.setItem(key,JSON.stringify({version:1,idempotencyKey:'original-proposal-key',attempts:1,value:original}));
 const m=model({disk});try{
  assert.ok(m.command.state.pending);m.command.edit({title:'尚未提交的新邀请'});await m.command.submit(true);
  assert.deepEqual(m.writes[0],{...original,idempotencyKey:'original-proposal-key'});assert.equal(m.command.state.draft.title,'尚未提交的新邀请');assert.equal(m.command.state.needsRebase,true);assert.equal(disk.getItem(key),null);
  await m.command.reviewLatest();assert.equal(m.reads.at(-1),'p-new');m.command.confirmLatest();assert.equal(m.command.state.needsRebase,false);assert.equal(m.command.state.draft.title,'尚未提交的新邀请');
  await m.command.submit();assert.equal(m.writes[1].title,'尚未提交的新邀请');assert.notEqual(m.writes[1].idempotencyKey,'original-proposal-key');assert.equal(m.command.state.finished,true);
 }finally{m.command.dispose();}
});

test('unknown reschedule survives remount and another action cannot replace its frozen command',async()=>{
 const disk=storage(),calls=[];let failing=true;
 const client={reschedulePromise:async(_fid,_id,body)=>{calls.push(body);if(failing)throw Object.assign(Error('lost reply'),{status:503});return {request:{id:'move-request',fluctlight_id:fid}};}};
 let m=model({disk,mode:'reschedule',promise:row(),client});m.command.edit({reason:'原改期原因',dueLocal:'2030-01-03T12:00'});await m.command.submit();assert.ok(m.command.state.pending);m.command.edit({reason:'尚未提交的新理由'});m.command.dispose();
 assert.equal(pendingPromiseOperation({owner,fid,id:'p-one',requested:'cancel',storage:()=>disk}),'reschedule');failing=false;
 m=model({disk,mode:'reschedule',promise:row('p-one',2),client,life:{readPromise:async()=>row('p-one',2)}});
 try{await m.command.submit(true);assert.deepEqual(calls[1],calls[0]);assert.equal(m.command.state.draft.reason,'尚未提交的新理由');await m.command.reviewLatest();m.command.confirmLatest();assert.equal(m.command.state.draft.revision,2);assert.equal(m.command.state.draft.reason,'尚未提交的新理由');}finally{m.command.dispose();}
});

test('a definite CAS rejection requires an explicit latest-record review while keeping the reason',async()=>{
 const calls=[];let conflict=true;
 const m=model({mode:'cancel',promise:row(),client:{promiseCommand:async(_fid,id,operation,body)=>{calls.push({operation,...body});if(conflict)throw Object.assign(Error('stale'),{status:409,code:'revision_conflict'});return {promise:{request_id:id}};}},life:{readPromise:async()=>row('p-one',2)}});
 try{m.command.edit({reason:'取消我的参与，保留事实'});await m.command.submit();assert.ok(m.command.state.pending.rejection);await m.command.submit();assert.equal(calls.length,1);await m.command.reviewLatest();assert.equal(m.command.state.draft.revision,1);m.command.confirmLatest();assert.equal(m.command.state.draft.revision,2);assert.equal(m.command.state.draft.reason,'取消我的参与，保留事实');conflict=false;await m.command.submit();assert.equal(calls[1].expectedRevision,2);assert.notEqual(calls[1].idempotencyKey,calls[0].idempotencyKey);}finally{m.command.dispose();}
});

test('acknowledged cancellation restores only its GET readback after refresh',async()=>{
 const disk=storage(),posts=[];let fail=true,reads=0;
 const client={promiseCommand:async(_fid,id,operation,body)=>{posts.push({operation,...body});return {promise:{request_id:id}};}},life={readPromise:async()=>{reads++;if(fail)throw Error('read failed');return {...row(),lifecycle:'cancelled'};}};
 let m=model({disk,mode:'cancel',promise:row(),client,life});m.command.edit({reason:'取消参与'});await m.command.submit();assert.equal(m.command.state.readbackPending,true);m.command.dispose();fail=false;
 m=model({disk,mode:'cancel',promise:row(),client,life});try{assert.equal(m.command.state.readbackPending,true);await m.command.finishReadback();assert.equal(posts.length,1);assert.equal(reads,2);assert.equal(m.command.state.finished,true);}finally{m.command.dispose();}
});

test('an old response cannot start readback after its Owner scope is lost',async()=>{
 let current=true,finish,reads=0,saved=0;
 const m=model({mode:'cancel',promise:row(),current:()=>current,client:{promiseCommand:()=>new Promise(resolve=>finish=resolve)},life:{readPromise:async()=>{reads++;return row();}},onSaved:()=>saved++});
 m.command.edit({reason:'取消参与'});const pending=m.command.submit();m.command.dispose();current=false;finish({promise:{request_id:'p-one'}});await pending;assert.equal(reads,0);assert.equal(saved,0);
});

test('native promises show real metadata and open the exact record',async()=>{
 const {default:Page}=await load('react-app/pages/SchedulePage.jsx');
 const state=proxy({session:{actorId:owner},selectedId:fid,characters:[{id:fid,name:'林岚',status:'active',timezone:'Asia/Shanghai'}],errors:{},loading:{}}),moves=[];
 const p={...row(),request:{activity:'交换读书摘记',place:{name:'河岸书店',text:'靠窗的位置'}}};
 const life={detail:async()=>({id:fid,status:'active',intentions:[{id:'i-one',action:'真实意向内容',status:'qualified',confidence:0}],core_persona:{}}),schedules:async()=>({timezone:'Asia/Shanghai',today:'2030-01-02',from:'2030-01-02',days:[{local_date:'2030-01-02',schedule:null}]}),requests:async()=>({items:[],next_cursor:''}),scheduleItemPending:()=>null,schedulePending:()=>null,promises:async()=>({items:[p],next_cursor:''}),readPromise:async()=>p,promiseHistory:async()=>({items:[{id:'h',request_id:'p-one',operation:'accepted',reason:'真实修订理由'}],next_cursor:''})};
 const w={state,current:{get value(){return state.characters[0];}},services:{lifeClient:life},client:{},subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state),isCurrent:(actor,id)=>actor===state.session.actorId&&id===state.selectedId,detail:life.detail,clock:()=>'',navigatePath:path=>moves.push(path)};
 const v=await mountReact(vite,Page,{workspace:w,props:{route:{query:new URLSearchParams('tab=promises&date=2030-01-02')}}});
 try{assert.match(v.host.textContent,/河岸书店.*靠窗的位置/s);assert.match(v.host.textContent,/交换读书摘记/);assert.match(v.host.textContent,/真实意向内容/);assert.match(v.host.textContent,/把握 0%/);assert.equal(v.host.querySelector('[aria-label="查看日程日期"]'),null);await v.click([...v.host.querySelectorAll('button')].find(b=>b.textContent==='查看约定'));const d=document.querySelector('[role=dialog]');assert.match(d.textContent,/真实修订理由/);assert.match(d.textContent,/交换读书摘记/);assert.match(moves.at(-1),/promiseId=p-one/);assert.equal(d.querySelector('a[href*="/life/goal/"]'),null);}finally{await v.dispose();}
});

test('late promise pages cannot enter another role or overwrite a reopened original role',async()=>{
 const {default:Panel}=await load('react-app/shared/SchedulePromises.jsx');
 const state=proxy({session:{actorId:owner},selectedId:'A'}),queries=[];let finish,readsA=0;
 const life={detail:async id=>({id,status:'active',intentions:[]}),promises:async id=>{queries.push(id);if(id==='A'&&++readsA===1)return new Promise(resolve=>finish=resolve);return {items:[{...row(id),fluctlight_id:id,title:id==='A'?'重新打开的原角色约定':'另一角色的约定'}],next_cursor:''};}};
 const w={state,current:{get value(){return {id:state.selectedId,name:state.selectedId};}},services:{lifeClient:life},client:{},subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state),isCurrent:(actor,id)=>actor===state.session.actorId&&id===state.selectedId};
 function Scope(){React.useSyncExternalStore(w.subscribe,w.getSnapshot,w.getSnapshot);return React.createElement(Panel,{key:JSON.stringify([state.session.actorId,state.selectedId]),query:new URLSearchParams('tab=promises'),onNavigate(){}});}
 const v=await mountReact(vite,Scope,{workspace:w});
 try{await act(async()=>{state.selectedId='B';});await v.flush();assert.match(v.host.textContent,/另一角色的约定/);await act(async()=>{state.selectedId='A';});await v.flush();assert.match(v.host.textContent,/重新打开的原角色约定/);await act(async()=>finish({items:[{...row('old'),fluctlight_id:'A',title:'不应出现的迟到约定'}],next_cursor:''}));await v.flush();assert.doesNotMatch(v.host.textContent,/不应出现|另一角色的约定/);assert.deepEqual(queries,['A','B','A']);}finally{await v.dispose();}
});

test('a proposal storage failure has a real local reread without admitting a replacement request',async()=>{
 const {default:Panel}=await load('react-app/shared/SchedulePromises.jsx'),f=nativeScheduleWorkspace({owner,fid}),proto=Object.getPrototypeOf(sessionStorage),getItem=proto.getItem;let writes=0;
 f.workspace.client.proposePromise=async()=>{writes++;assert.fail('No proposal was submitted');};
 const v=await mountReact(vite,Panel,{workspace:f.workspace,props:{query:new URLSearchParams('tab=promises'),onNavigate(){}}});
 try{proto.getItem=function(key){if(key.startsWith('fluctlight-studio:'+owner+':promise:'))throw new DOMException('Controlled denial','SecurityError');return getItem.call(this,key);};await v.click([...v.host.querySelectorAll('button')].find(node=>node.textContent==='和她约定'));let dialog=document.querySelector('[role=dialog]');assert.ok(dialog.querySelector('[role=alert]'));assert.equal(dialog.querySelector('textarea[name=title]'),null);proto.getItem=getItem;await v.click([...dialog.querySelectorAll('button')].find(node=>node.textContent==='重新读取本机记录'));await v.flush();dialog=document.querySelector('[role=dialog]');assert.ok(dialog.querySelector('textarea[name=title]'));assert.equal(writes,0);}finally{proto.getItem=getItem;await v.dispose();}
});

test('mutation preparation failures remain inside the owning detail and closing restores its original trigger',async()=>{
 const {default:Panel}=await load('react-app/shared/SchedulePromises.jsx'),p=row(),f=nativeScheduleWorkspace({owner,fid,life:{promises:async()=>({items:[p],next_cursor:''}),readPromise:async()=>p}}),proto=Object.getPrototypeOf(sessionStorage),getItem=proto.getItem;
 const v=await mountReact(vite,Panel,{workspace:f.workspace,props:{query:new URLSearchParams('tab=promises'),onNavigate(){}}});
 try{const trigger=[...v.host.querySelectorAll('button')].find(node=>node.textContent==='查看约定');trigger.focus();await v.click(trigger);const dialog=document.querySelector('[role=dialog]');proto.getItem=function(key){if(key.startsWith('fluctlight-studio:'+owner+':promise:'))throw new DOMException('Controlled denial','SecurityError');return getItem.call(this,key);};await v.click([...dialog.querySelectorAll('button')].find(node=>node.textContent==='请求改期'));assert.ok(dialog.querySelector('[role=alert]'),'Failure is visible in the open detail, not behind it');proto.getItem=getItem;await v.click([...dialog.querySelectorAll('button')].find(node=>node.textContent==='关闭'));await v.flush();assert.equal(document.activeElement,trigger);}finally{proto.getItem=getItem;await v.dispose();}
});

test('promise pagination keeps its rows and retries the failed original cursor',async()=>{
 const {default:Panel}=await load('react-app/shared/SchedulePromises.jsx'),calls=[];let failed=false;
 const f=nativeScheduleWorkspace({owner,fid,life:{promises:async(_fid,cursor)=>{calls.push(cursor);if(cursor&&!failed){failed=true;throw Error('read failed');}return {items:[{...row(cursor?'p-old':'p-new'),title:cursor?'更早的约定':'最近的约定'}],next_cursor:cursor?'':'next-promise-cursor'};}}});
 const v=await mountReact(vite,Panel,{workspace:f.workspace,props:{query:new URLSearchParams('tab=promises'),onNavigate(){}}});
 try{const button=text=>[...v.host.querySelectorAll('button')].find(node=>node.textContent===text);await v.click(button('加载更多约定'));assert.match(v.host.textContent,/最近的约定/);await v.click(button('重新读取约定'));assert.deepEqual(calls,['','next-promise-cursor','next-promise-cursor']);assert.match(v.host.textContent,/最近的约定/);assert.match(v.host.textContent,/更早的约定/);assert.equal(button('加载更多约定'),undefined);}finally{await v.dispose();}
});

test('retiring the old page retains new schedule suggestions in the native timeline with no synthetic item',async()=>{
 const {default:Page}=await load('react-app/pages/SchedulePage.jsx'),calls=[],date='2030-01-02',schedule={id:'real-day',revision:7,local_date:date,timezone:'Asia/Shanghai',items:[]};
 const f=nativeScheduleWorkspace({owner,fid,date,life:{schedules:async(_id,query)=>({today:date,from:query.from,timezone:'Asia/Shanghai',days:[{local_date:date,schedule}]}),scheduleItem:async(...args)=>{calls.push(args);return {request:{id:'new-suggestion',fluctlight_id:fid}};},request:async()=>({id:'new-suggestion',fluctlight_id:fid,revision:1,status:'processing'})}});
 const v=await mountReact(vite,Page,{workspace:f.workspace,props:{route:{query:new URLSearchParams({date,tab:'timeline'})}}});
 const button=(root,text)=>[...root.querySelectorAll('button')].find(node=>node.textContent===text);
 try{await v.click(button(v.host,'建议一项日程'));let d=document.querySelector('[role=dialog]');assert.match(d.textContent,/建议一项日程/);await v.input(d.querySelector('[aria-label="建议活动内容"]'),'还没有提交的草稿');await v.click(button(d,'取消'));assert.equal(calls.length,0);await v.click(button(v.host,'建议一项日程'));d=document.querySelector('[role=dialog]');await v.input(d.querySelector('[aria-label="建议活动内容"]'),'整理阅读摘记');await v.input(d.querySelector('[aria-label="建议开始时间时间"]'),'23:45');await v.input(d.querySelector('[aria-label="建议结束时间时间"]'),'23:55');await v.input(d.querySelector('[aria-label="建议地点"]'),'家里的书桌');await v.input(d.querySelector('[aria-label="日程建议原因"]'),'先提议，由她决定');await v.click(button(d,'发出建议'));assert.equal(calls.length,1);assert.equal(calls[0][0],fid);assert.equal(calls[0][1].schedule.id,'real-day');assert.equal(calls[0][1].schedule.revision,7);assert.equal(calls[0][2],null);assert.equal(calls[0][4],'create');assert.deepEqual(calls[0][3],{activity:'整理阅读摘记',location:'家里的书桌',scene:'',placeId:'',reason:'先提议，由她决定',startAt:date+'T23:45:00+08:00',endAt:date+'T23:55:00+08:00'});}finally{await v.dispose();}
});

test('logout clears proposal identities, receipts and drafts for exactly their Owner',async()=>{
 const store=await load('v3/proto/store.js');await load('v3/proto/components/studio-draft-storage.js');const previous=store.get();
 const key=promiseCommandKey(owner,fid,''),draft='fluctlight-studio:'+owner+':promise:draft',foreign=promiseCommandKey('another-owner',fid,'');
 try{store.replaceSnapshot({...previous,session:{actorId:owner}});for(const name of [key,key+':outcome',draft,foreign])sessionStorage.setItem(name,'original');store.replaceSnapshot({...store.get(),session:null});for(const name of [key,key+':outcome',draft])assert.equal(sessionStorage.getItem(name),null);assert.equal(sessionStorage.getItem(foreign),'original');}finally{for(const name of [key,key+':outcome',draft,foreign])sessionStorage.removeItem(name);store.replaceSnapshot(previous);}
});

test('promise windows read as Beijing days and only Chinese history reasons are shown',async()=>{
 const {promiseWindow,promiseWindowLabel,promisePlaceMatched,readableReason}=await load('approved-ui/promise-presentation.mjs');
 assert.equal(promiseWindowLabel('2026-11-22T14:00:00+08:00','2026-11-22T15:30:00+08:00'),'2026年11月22日 周日 14:00–15:30');
 assert.equal(promiseWindowLabel('','2026-11-30T23:00:00+08:00'),'最迟 2026年11月30日 周一 23:00');
 assert.equal(promiseWindowLabel('2026-11-22T23:00:00+08:00','2026-11-23T01:00:00+08:00'),'2026年11月22日 周日 23:00 — 2026年11月23日 周一 01:00');
 assert.equal(promiseWindowLabel('nope','also-nope'),'');
 assert.equal(promiseWindow({request:{payload:{due_at:'2026-11-30T15:00:00Z'}}}),'最迟 2026年11月30日 周一 23:00');
 assert.equal(promisePlaceMatched({request:{place:{id:'square',name:'中央广场'}}}),true);
 assert.equal(promisePlaceMatched({request:{place:{text:'城东的美术馆'}}}),false);
 assert.equal(readableReason('owner_requested_cancel'),'');
 assert.equal(readableReason(' 那天临时有事 '),'那天临时有事');
});

test('a promise agreed without a time reads as 未定时间 (T-385)',async()=>{
 const {promiseWindowLabel,promiseWindow}=await import('../src/approved-ui/promise-presentation.mjs');
 assert.equal(promiseWindowLabel(null,null),'未定时间');
 assert.equal(promiseWindow({window_start:null,window_end:null,request:{payload:{}}}),'未定时间');
});
