import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from './support/module-server.mjs';
import {fileURLToPath} from 'node:url';
import {proxy,snapshot,subscribe} from 'valtio/vanilla';
import {installDOM,mountReact} from './helpers/react-dom.mjs';
const env=installDOM(),vite=await createServer({root:fileURLToPath(new URL('../',import.meta.url)),appType:'custom',logLevel:'silent',server:{middlewareMode:true}});
const {default:Inbox}=await vite.ssrLoadModule('/src/react-app/pages/InboxPage.jsx');
test('pending tab promotes one source panel and counts human decisions independently from service failures',async()=>{
 sessionStorage.clear();const {w,calls,api}=fixture();
 const counts={capability:1,persona_proposal:1,studio_apply:0,owner_request:1,failed_task:17};
 api.pending=async(fid,kind,cursor)=>{calls.push(['pending',fid,kind,cursor]);return {groups:Object.entries(counts).filter(([key])=>!kind||key===kind).map(([key,count])=>({kind:key,status:'ok',count,items:count?[{id:key,title:'实际来源事项',href:'/diag/request/'+key,status:'pending',fluctlight_id:'A'}]:[],next_cursor:key==='failed_task'?'service-next':''}))};};
 const ui=await mountReact(vite,Inbox,{workspace:w});
 const selectMode=async label=>{const tab=[...ui.host.querySelectorAll('[role=tab]')].find(node=>node.textContent.startsWith(label));await (await import('react')).act(async()=>tab.dispatchEvent(new window.MouseEvent('mousedown',{bubbles:true,button:0})));await ui.flush();return tab;};
 try{
  const pendingTab=[...ui.host.querySelectorAll('[role=tab]')].find(node=>node.textContent.startsWith('待处理'));
  assert.equal(pendingTab.querySelector('[data-slot=badge]').textContent,'2');
  const reads=calls.filter(row=>row[0]==='pending').length;
  await selectMode('待处理');assert.equal(pendingTab.getAttribute('aria-selected'),'true');
  const proposal=ui.host.querySelector('[data-pending-kind="persona_proposal"]');
  assert.match(proposal.querySelector('h3').textContent,/^人格与身份提议/);
  assert.match(proposal.querySelector('.ui-record-item__meta').textContent,/来源：人格与身份提议/);
  assert.doesNotMatch(proposal.textContent,/提案/);
  assert.equal(ui.host.querySelector('.replica-notice-panel'),null);
  assert.equal(ui.host.querySelectorAll('.replica-inbox-aside').length,1);
  assert.equal(calls.filter(row=>row[0]==='pending').length,reads,'切换标签不重建来源 reader');
  await ui.click(button(ui.host,'全部标为已读'));
  assert.equal(pendingTab.querySelector('[data-slot=badge]').textContent,'2');
  assert.deepEqual(calls.find(row=>row[0]==='all'),['all','server-as-of']);
  await selectMode('全部通知');assert.ok(ui.host.querySelector('.replica-notice-panel'));
  assert.equal(calls.filter(row=>row[0]==='pending').length,reads);
 }finally{await ui.dispose();sessionStorage.clear();}
});
test('r34c reply titles name the exact source character in list and detail, including old generic notices',async()=>{
 const {w,api}=fixture();w.state.characters.push({id:'B',name:'小桂'});
 api.notifications=async()=>({items:[{id:'named',title:'新回复',body:'今天晴朗。',source_kind:'conversation.reply.published',fluctlight_id:'B',created_at:'2026-11-02T12:00:00Z'},{id:'business',title:'schedule.current_day',body:'原业务通知',source_kind:'owner.request.settled',fluctlight_id:'A',created_at:'2026-11-02T12:00:00Z'}],as_of:'now',next_cursor:''});
 const ui=await mountReact(vite,Inbox,{workspace:w});
 try{assert.equal(ui.host.querySelector('.replica-notice-title h3').textContent,'小桂 · 新回复');assert.equal(ui.host.querySelectorAll('.replica-notice-title h3')[1].textContent,'今日日程准备');await ui.click(ui.host.querySelector('.replica-notice-main'));assert.equal(document.querySelector('[data-slot=dialog-title]').textContent,'小桂 · 新回复');}finally{await ui.dispose();}
});
test.after(async()=>{await vite.close();env.restore();});
const button=(root,text)=>[...root.querySelectorAll('button')].find(b=>b.textContent.trim()===text);
function fixture(){
 const state=proxy({session:{actorId:'owner'},characters:[{id:'A',name:'林岚'}],selectedId:'A',notifications:[]}),calls=[];
 let failMore=true,failGroup=true;
 const item=id=>({id,title:'通知'+id,body:'实际正文'+id,fluctlight_id:'A',link:'/diag/task/task-'+id,created_at:'2026-10-27T00:00:00Z'});
 const groups=['capability','persona_proposal','studio_apply','failed_task','owner_request'];
 const api={notifications:async(cursor,unread,fid)=>{calls.push(['notices',cursor,fid]);if(cursor&&failMore){failMore=false;throw Error('分页暂不可读');}return {items:[fid?{...item('scoped-'+fid),fluctlight_id:fid}:item(cursor?'two':'one')],as_of:'server-as-of',next_cursor:cursor?'':'notice-cursor'};},pending:async(fid,kind,cursor)=>{calls.push(['pending',fid,kind,cursor]);if(kind==='capability'&&!cursor&&failGroup){failGroup=false;return {groups:[{kind,status:'ok',count:1,items:[{id:'p',title:'实际提议',href:'/diag/request/p',status:'pending'}],next_cursor:'pending-cursor'}]};}return {groups:(kind?[kind]:groups).map(kind=>({kind,status:kind==='capability'&&!cursor?'failed':'ok',message:'来源读取失败',count:kind==='capability'?1:0,items:[],next_cursor:''}))};},readNotification:async id=>{calls.push(['read',id]);},readAllNotifications:async before=>calls.push(['all',before])};
 api.task=async id=>{calls.push(['task',id]);return {task_id:id,fluctlight_id:'A',kind:'goal.plan',status:'completed',steps:[]};};
 const w={state,markNotificationRead:api.readNotification,markAllNotificationsRead:api.readAllNotifications,refreshNotificationCount:async()=>{},current:{value:{id:'A',name:'林岚'}},client:{},services:{operationsClient:api},subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state),navigatePath:path=>calls.push(['go',path]),navigate:page=>calls.push(['page',page])};return {w,calls,api};
}
test('notification task opens in the same dialog and returns without another acknowledgement or navigation',async()=>{
 const {w,calls}=fixture(),ui=await mountReact(vite,Inbox,{workspace:w});
 try{
  const trigger=ui.host.querySelector('.replica-notice-main');
  await ui.click(trigger);assert.equal(document.querySelectorAll('[role=dialog]').length,1);
  await ui.click(button(document,'返回通知'));
  assert.ok(!document.querySelector('[role=dialog]'));assert.equal(document.activeElement,trigger);
  await ui.click(trigger);await ui.click(button(document,'查看原始来源'));
  assert.equal(document.querySelectorAll('[role=dialog]').length,1);
  assert.ok(document.querySelector('[role=dialog] [data-testid=task-detail]'));
  assert.deepEqual(calls.filter(c=>c[0]==='task'),[['task','task-one']]);
  assert.equal(calls.filter(c=>c[0]==='read').length,1);
  assert.deepEqual(calls.filter(c=>c[0]==='go'||c[0]==='page'),[]);
  assert.equal(ui.host.querySelectorAll('.replica-notice').length,1);
  await ui.click(button(document,'返回通知详情'));
  assert.match(document.querySelector('[role=dialog]').textContent,/实际正文one/);
  assert.ok(!document.querySelector('[role=dialog] [data-testid=task-detail]'));
  await ui.click(button(document,'返回通知'));
  assert.equal(document.activeElement,trigger);assert.equal(calls.filter(c=>c[0]==='read').length,1);
 }finally{await ui.dispose();}
});
test('each inbox reader retries its own failed source while preserving notification cursor and server read time',async()=>{
 const {w,calls}=fixture(),ui=await mountReact(vite,Inbox,{workspace:w});
 try{
  const group=ui.host.querySelector('.replica-pending-group');
  assert.match(group.textContent,/来源读取失败/);
  await ui.click(button(group,'重新读取通知来源'));assert.match(group.textContent,/实际提议/);
  assert.equal([...ui.host.querySelectorAll('[role=tab]')].find(node=>node.textContent.startsWith('待处理')).querySelector('[data-slot=badge]').textContent,'1','a recovered source updates its known decision count');
  assert.equal([...ui.host.querySelectorAll('p')].some(node=>node.textContent==='需要你决定的事项暂未完整读到'),false);
  assert.deepEqual(calls.filter(c=>c[0]==='notices').map(c=>c[1]),['']);
  await ui.click(button(ui.host,'读取更多通知'));
  const panel=ui.host.querySelector('.replica-notice-panel');
  assert.match(panel.textContent,/分页暂不可读/);assert.match(panel.textContent,/通知one/);
  const pendingReads=calls.filter(c=>c[0]==='pending').length;
  await ui.click(button(panel,'重新读取通知来源'));assert.match(panel.textContent,/通知two/);
  assert.equal(calls.filter(c=>c[0]==='pending').length,pendingReads);
  assert.deepEqual(calls.filter(c=>c[0]==='notices').map(c=>c[1]),['','notice-cursor','notice-cursor']);
  assert.ok(calls.some(c=>c[0]==='pending'&&c[2]==='capability'));
  await ui.click(button(ui.host,'全部标为已读'));assert.deepEqual(calls.find(c=>c[0]==='all'),['all','server-as-of']);
 }finally{await ui.dispose();}
});
test('inbox display filter survives returning from a source and clears with its Owner session',async()=>{const {w}=fixture();let ui=await mountReact(vite,Inbox,{workspace:w});try{const tab=[...ui.host.querySelectorAll('[role=tab]')].find(n=>n.textContent.includes('未读'));await (await import('react')).act(async()=>tab.dispatchEvent(new window.MouseEvent('mousedown',{bubbles:true,button:0})));await ui.flush();assert.equal(tab.getAttribute('aria-selected'),'true');}finally{await ui.dispose();}ui=await mountReact(vite,Inbox,{workspace:w});try{assert.equal([...ui.host.querySelectorAll('[role=tab]')].find(n=>n.textContent.includes('未读')).getAttribute('aria-selected'),'true');await (await import('react')).act(async()=>{w.state.session=null;});await ui.flush();}finally{await ui.dispose();}assert.equal(sessionStorage.getItem('fluctlight:management-view:owner:inbox'),null);});

test('role filtering starts its own server read and the global unread count is not the page length',async()=>{
 const {w,calls}=fixture();w.state.characters.push({id:'B',name:'季川'});w.state.notificationCount={count:61,alert_count:4};
 const ui=await mountReact(vite,Inbox,{workspace:w});
 try{
  assert.match([...ui.host.querySelectorAll('[role=tab]')].find(n=>n.textContent.includes('未读')).textContent,/61/);
  await ui.click(ui.host.querySelector('[aria-label="通知角色范围"]'));
  await ui.click([...document.querySelectorAll('[role=option]')].find(n=>n.textContent.trim()==='季川'));
  assert.ok(calls.some(c=>c[0]==='notices'&&c[2]==='B'));
  assert.match(ui.host.textContent,/通知scoped-B/);assert.doesNotMatch(ui.host.textContent,/实际正文one/);
  assert.match(ui.host.textContent,/包含其他角色/);
 }finally{await ui.dispose();}
});
test('unrecognized notification source names retain their content and a usable detail',async()=>{
 sessionStorage.clear();const {w,api}=fixture();api.notifications=async()=>({items:['constructor','__proto__'].map((source_kind,index)=>({id:'unknown-'+index,title:'原来源 '+source_kind,body:'保留这条实际通知正文',source_kind,fluctlight_id:'A',link:'/diag/task/task-one',created_at:'2026-10-27T00:00:00Z'})),as_of:'server-as-of',next_cursor:''});
 const ui=await mountReact(vite,Inbox,{workspace:w});try{assert.equal(ui.host.querySelectorAll('.replica-notice').length,2);await ui.click(ui.host.querySelectorAll('.replica-notice-main')[1]);assert.match(document.querySelector('[role=dialog]').textContent,/原来源 __proto__/);assert.match(document.querySelector('[role=dialog]').textContent,/保留这条实际通知正文/);await ui.click(button(document,'返回通知'));assert.equal(ui.host.querySelectorAll('.replica-notice').length,2);}finally{await ui.dispose();}
});

test('inbox previews and detail filter raw model sections without restoring an empty private-only reply',async()=>{
 sessionStorage.clear();const {w,api}=fixture();
 const raw='# 回复\n我在这里陪着你。\n# 认知\n内部认知不得展示\n# 回复\n我在这里陪着你。\n# 事务记录\n- 使用工具：无';
 api.notifications=async()=>({items:[{id:'raw',title:'新回复',body:raw,source_kind:'conversation.reply.published',fluctlight_id:'A',link:'/c/A/chat?conversation=conversation&message=reply',created_at:'2026-11-02T12:57:47Z'},{id:'private',title:'另一条回复',body:'# 认知\n内部认知不得展示\n# 事务记录\n- 使用工具：无',source_kind:'conversation.reply.published',fluctlight_id:'A',created_at:'2026-11-02T12:57:47Z'}],as_of:'server-as-of',next_cursor:''});
 w.client.messages=async()=>({conversation:{id:'conversation'},messages:[{id:'reply',conversationId:'conversation',kind:'assistant',authorActorId:'A',text:raw}]});
 const ui=await mountReact(vite,Inbox,{workspace:w});
 try{
  const previews=ui.host.querySelectorAll('.replica-notice-main p');assert.equal(previews[0].textContent,'我在这里陪着你。');assert.equal(previews[1].textContent,'');
  assert.doesNotMatch(ui.host.textContent,/内部认知|事务记录|使用工具|# 回复/);
  await ui.click(ui.host.querySelector('.replica-notice-main'));
  assert.equal(document.querySelector('.replica-inbox-body').textContent,'我在这里陪着你。');
  const dialog=document.querySelector('[role=dialog]');assert.equal(button(dialog,'原始通知记录（诊断）'),undefined);
  assert.doesNotMatch(document.querySelector('[role=dialog]').textContent,/内部认知|事务记录|使用工具|# 回复/);
 }finally{await ui.dispose();}
});

test('non-reply notifications retain ordinary JSON content',async()=>{
 sessionStorage.clear();const {w,api}=fixture();const body='{"phase":"generating","description":"正常业务通知"}';
 api.notifications=async()=>({items:[{id:'business-json',title:'业务记录',body,source_kind:'unknown.business.event',created_at:'2026-11-02T12:57:47Z'}],as_of:'server-as-of',next_cursor:''});
 const ui=await mountReact(vite,Inbox,{workspace:w});
 try{assert.equal(ui.host.querySelector('.replica-notice-main p').textContent,body);}finally{await ui.dispose();}
});

test('r23 inbox cards hide leaked chat protocol and clamp summaries to two lines',async()=>{
 sessionStorage.clear();const {w,api}=fixture();
 const leak='私聊运行协议 你以当前生效的人格通过聊天软件与对方打字交流。'.repeat(20)+'人格设定 {"working_persona":{"interpretation_boundary":"原文完整保留。"},"portrait_text":"FT-陈默"} persona.detail';
 api.notifications=async()=>({items:[{id:'leak',title:'新回复',body:leak,source_kind:'conversation.reply.published',fluctlight_id:'A',created_at:'2026-11-04T12:00:00Z'},{id:'assistant',title:'新回复',body:'协议测试 看起来你直接发起了交流，没有传递协议相关指令。我是一个开放的人工智能助手。',source_kind:'conversation.reply.published',fluctlight_id:'A',created_at:'2026-11-03T12:00:00Z'}],as_of:'server-as-of',next_cursor:''});
 const ui=await mountReact(vite,Inbox,{workspace:w});
 try{
  const summaries=[...ui.host.querySelectorAll('.replica-notice-main p.replica-notice-summary')];assert.equal(summaries.length,2);
  assert.doesNotMatch(ui.host.textContent,/运行协议|working_persona|interpretation_boundary|portrait_text|persona\.detail|人工智能助手/);
  await ui.click(ui.host.querySelector('.replica-notice-main'));
  const dialog=document.querySelector('[role=dialog]');assert.equal(button(dialog,'原始通知记录（诊断）'),undefined);
  assert.doesNotMatch(document.querySelector('[role=dialog]').textContent,/运行协议|working_persona|interpretation_boundary|portrait_text/);
 }finally{await ui.dispose();}
 const css=await import('node:fs').then(fs=>fs.readFileSync(new URL('../src/styles/replica-management.css',import.meta.url),'utf8'));
 assert.match(css,/\.replica-notice-main p\.replica-notice-summary\{[^}]*-webkit-line-clamp:2/);
});

test('business source task stays free of raw controls with developer details enabled',async()=>{
 const {React}=await import('./helpers/react-dom.mjs'),{DeveloperDetailsContext}=await vite.ssrLoadModule('/src/react-app/shared/JsonDetails.tsx');
 const {w,calls,api}=fixture();let modelReads=0;
 api.task=async id=>({task_id:id,workflow_id:id==='task-successor'?undefined:'inbox-source-workflow',fluctlight_id:'A',kind:'goal.plan',status:'failed',correlation_id:'source-task-correlation',steps:[{id:'private-step',name:'started',status:'completed',at:'2026-12-01T00:00:00Z',details:{original:'PRIVATE_LIFECYCLE_RECORD'}}],has_more_steps:true});
 w.services.diagnosticsClient={page:async()=>{modelReads++;return {items:[],next_cursor:''};},workflow:async()=>({intent:{intent_id:'task-one',status:'failed',revision:1},runtime_state:'available',runtime:{run_id:'source-run',status:'failed'},allowed_actions:['restart','reset'],commands:[{id:'known-restart',status:'sent',result:{status:'sent',operation:'restart',successor_intent_id:'task-successor'}}]})};
 function Host(){return React.createElement(DeveloperDetailsContext.Provider,{value:{visible:true,enabled:true}},React.createElement(Inbox));}
 const ui=await mountReact(vite,Host,{workspace:w});
 try{
  await ui.click(ui.host.querySelector('.replica-notice-main'));await ui.click(button(document,'查看原始来源'));
  const dialog=document.querySelector('[role=dialog]');assert.ok(dialog.querySelector('[data-testid=task-detail]'));
  assert.equal(!!button(dialog,'生命周期原始记录'),false,'业务弹窗不能渲染生命周期原始记录');
  assert.equal([...dialog.querySelectorAll('[role=tab]')].some(tab=>tab.textContent==='模型调用'),false);
  for(const tab of [...dialog.querySelectorAll('[role=tab]')]){
   await (await import('react')).act(async()=>tab.dispatchEvent(new window.MouseEvent('mousedown',{bubbles:true,button:0})));await ui.flush();
   assert.equal(!!dialog.querySelector('pre,a[download],[aria-label^="复制"]'),false);
   assert.equal([...dialog.querySelectorAll('button')].some(node=>/原始记录|完整任务记录|下载|模型调用|执行历史与检查点|管理命令与技术详情/.test(node.textContent)),false);
  }
  assert.equal(modelReads,0);await ui.click(button(dialog,'查看可用恢复操作'));await ui.flush();assert.ok(button(dialog,'重试任务'));assert.equal(!!button(dialog,'从检查点重新执行'),false);
  await ui.click(button(dialog,'查看新任务'));await ui.flush();
  assert.equal(dialog.querySelector('[data-testid=task-detail]').getAttribute('data-task-surface'),'business');
  assert.equal(!!button(dialog,'生命周期原始记录'),false);
  assert.deepEqual(calls.filter(row=>row[0]==='go'),[]);
 }finally{await ui.dispose();}
});
