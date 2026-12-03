import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from './support/module-server.mjs';
import {fileURLToPath} from 'node:url';
import {installDOM,mountReact,React,act} from './helpers/react-dom.mjs';
import {proxy,snapshot,subscribe} from 'valtio/vanilla';
const env=installDOM(),vite=await createServer({root:fileURLToPath(new URL('../',import.meta.url)),appType:'custom',logLevel:'silent',server:{middlewareMode:true}});
const load=path=>vite.ssrLoadModule('/src/'+path),button=(host,text)=>[...host.querySelectorAll('button')].find(n=>n.textContent.trim()===text);
test.after(async()=>{await vite.close();env.restore();});
test('configuration categories preserve a newer draft while the actual services and four roles remain independently reachable',async()=>{
 const {default:Management}=await load('react-app/pages/ManagementPage.jsx');const state=proxy({session:{actorId:'management-owner'},managementTab:'配置中心',characters:[],operations:[],runtimeCatalog:{}}),writes=[];
 const w={state,subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state),services:{configurationClient:{read:async()=>({effective_values:{},versions:{},endpoints:[{id:'S',kind:'openai-compatible',base_url:'https://example.test/v1'}],bindings:[]}),models:async()=>({models:[]}),catalog:async()=>({agents:[]}),endpoint:async b=>{writes.push(b);return {};},command:async()=>({applied_versions:{}})},diagnosticsClient:{page:async()=>({items:[],next_cursor:''})}},notify(){},navigatePath(){}};
 const v=await mountReact(vite,Management,{workspace:w});try{const input=v.host.querySelector('#config-服务地址 input[type=url]');await v.input(input,'https://example.test/draft');await v.click(button(v.host,'聊天与视觉'));assert.equal(v.host.querySelector('#config-服务地址').hidden,true);assert.equal(v.host.querySelector('#config-聊天回复').hidden,false);assert.equal(v.host.querySelector('#config-看图理解').hidden,false);await v.click(button(v.host,'模型服务与用途'));assert.equal(input.value,'https://example.test/draft');await act(async()=>[...v.host.querySelectorAll('[role=tab]')].find(n=>n.textContent.includes('用途分配')).dispatchEvent(new window.MouseEvent('mousedown',{bubbles:true,button:0})));await v.flush();assert.equal(v.host.querySelector('#config-模型用途').hidden,false);assert.match(v.host.querySelector('#config-模型用途').textContent,/记忆检索向量/);assert.equal(writes.length,0);await v.click(button(v.host,'放弃修改'));assert.equal(v.host.querySelector('#config-服务地址 input[type=url]').value,'https://example.test/v1');}finally{await v.dispose();}
});
function configurationWorkspace(owner,client){
 const state=proxy({session:{actorId:owner},managementTab:'配置中心',characters:[],operations:[],runtimeCatalog:{}});
 return {state,subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state),services:{configurationClient:{models:async()=>({models:[]}),catalog:async()=>({agents:[]}),...client},diagnosticsClient:{page:async()=>({items:[],next_cursor:''})}},notify(){},navigatePath(){}};
}
test('advanced developer display preference is immediate and independent of configuration readiness and saving',async()=>{
 const {default:Management}=await load('react-app/pages/ManagementPage.jsx'),{DeveloperDetailsContext}=await load('react-app/shared/JsonDetails.tsx');
 for(const unavailable of [false,true]){
  let writes=0,submits=0;const changes=[];
  const w=configurationWorkspace('developer-local-'+unavailable,{read:async()=>{if(unavailable)throw Error('fetch failed');return {effective_values:{},versions:{},endpoints:[],bindings:[]};},save:async()=>{writes++;}});w.state.managementSection='高级';
  const Scope=()=>{const [enabled,setEnabled]=React.useState(false);return React.createElement(DeveloperDetailsContext.Provider,{value:{visible:true,enabled,setEnabled:value=>{changes.push(value);setEnabled(value);}}},React.createElement(Management));};
  const ui=await mountReact(vite,Scope,{workspace:w});
  try{
   const control=ui.host.querySelector('[data-testid=business-developer-details]'),form=ui.host.querySelector('form');form.addEventListener('submit',()=>submits++);
   assert.ok(control);assert.equal(control.getAttribute('role'),'switch');assert.equal(control.getAttribute('aria-checked'),'false');assert.match(control.closest('label').textContent,/在业务页面显示开发者详情/);
   await ui.click(control);assert.equal(control.getAttribute('aria-checked'),'true');assert.deepEqual(changes,[true]);assert.equal(submits,0);assert.equal(writes,0);
   const save=ui.host.querySelector('[data-testid=config-save]');if(unavailable){assert.equal(save,null);assert.ok(ui.host.querySelector('[role=alert]'));}else assert.equal(save.disabled,true);
  }finally{await ui.dispose();}
 }
});
test('r18 opening settings and reading the model directory cannot create a recovered connection draft',async()=>{
 const {default:Management}=await load('react-app/pages/ManagementPage.jsx'),owner='r18-clean-settings',key=`fluctlight-studio:${owner}:configuration:connections:draft`;
 const catalog={effective_values:{},versions:{'endpoint:S':1},endpoints:[{id:'S',kind:'openai-compatible',base_url:'https://model.invalid/v1'}],bindings:[]};
 const w=configurationWorkspace(owner,{read:async()=>structuredClone(catalog),models:async()=>({models:['actual-model']})});let v=await mountReact(vite,Management,{workspace:w});
 try{await v.flush();assert.equal(sessionStorage.getItem(key),null);await v.dispose();v=await mountReact(vite,Management,{workspace:w});await v.flush();assert.equal(sessionStorage.getItem(key),null);assert.doesNotMatch(v.host.textContent,/草稿已恢复|连接草稿已恢复/);await v.input(v.host.querySelector('#config-服务地址 input[type=url]'),'https://real-unsaved-input.invalid/v1');assert.ok(sessionStorage.getItem(key));}finally{await v.dispose();sessionStorage.removeItem(key);}
});
test('a retained async page imports its real diagnostic renderer and creates a working original-read retry after failure',async()=>{
 const {asyncPage}=await load('v3/proto/components/async-page.js'),host=document.createElement('div');document.body.append(host);let reads=0,dispose;
 try{await act(async()=>{dispose=asyncPage(host,async()=>{if(++reads===1)throw Error('fetch failed');return 'original data';},value=>{host.textContent=value;});});await new Promise(resolve=>setImmediate(resolve));assert.equal(host.querySelector('[data-feedback-kind=error]')!==null,true);assert.match(host.textContent,/重新读取/);await host.querySelector('[data-read-retry]').onclick();assert.equal(reads,2);assert.equal(host.textContent,'original data');}finally{dispose?.();host.remove();}
});
test('an original role policy is discovered after remount and a failed retry ends progress without allowing new configuration writes',async()=>{
 const {default:Management}=await load('react-app/pages/ManagementPage.jsx'),owner='feedback-policy-retained',fid='role-original',key='fluctlight:approved-policy:'+JSON.stringify([owner,fid]);
 const original={version:1,idempotencyKey:'policy-original-key',attempts:1,value:{fid,body:{expectedRevision:3,quietHours:{start:'22:00',end:'07:00',timezone:'Asia/Shanghai',days:[0]},policySource:'override'}}};sessionStorage.setItem(key,JSON.stringify(original));let writes=0;
 const w=configurationWorkspace(owner,{read:async()=>({effective_values:{},versions:{},endpoints:[],bindings:[]}),save:async()=>{writes++;}});w.client={saveAutonomyPolicy:async()=>{throw Error('fetch failed');}};const v=await mountReact(vite,Management,{workspace:w});
 try{assert.ok(button(v.host,'重试原角色设置'));assert.equal(v.host.querySelector('[data-testid=config-save]').disabled,true);await act(async()=>v.host.querySelector('form').dispatchEvent(new window.Event('submit',{bubbles:true,cancelable:true})));assert.equal(writes,0);await v.click(button(v.host,'重试原角色设置'));assert.match(v.host.textContent,/服务暂时无法连接/);assert.doesNotMatch(v.host.textContent,/正在核对原角色设置/);assert.equal(JSON.parse(sessionStorage.getItem(key)).idempotencyKey,original.idempotencyKey);}finally{await v.dispose();sessionStorage.removeItem(key);}
});
test('runtime configuration storage denial blocks admission with a real readonly local-record retry',async()=>{
 const {default:Management}=await load('react-app/pages/ManagementPage.jsx'),owner='feedback-config-storage',w=configurationWorkspace(owner,{read:async()=>({effective_values:{},versions:{},endpoints:[],bindings:[]})}),v=await mountReact(vite,Management,{workspace:w}),proto=Object.getPrototypeOf(sessionStorage),key=proto.key;
 try{proto.key=function(){throw new DOMException('Controlled configuration storage denial','SecurityError');};sessionStorage.setItem('unrelated-storage-probe','retained');await act(async()=>v.host.querySelector('form').dispatchEvent(new window.Event('submit',{bubbles:true,cancelable:true})));assert.match(v.host.querySelector('[data-feedback-kind=error]').textContent,/本机提交记录暂时无法读取/);assert.equal(v.host.querySelector('[data-testid=config-save]').disabled,true);proto.key=key;await v.click(button(v.host,'重新读取本机提交记录'));assert.equal(v.host.querySelector('[data-feedback-kind=error]'),null);assert.equal(v.host.querySelector('[data-testid=config-save]').disabled,true);assert.equal(sessionStorage.getItem('unrelated-storage-probe'),'retained');}finally{proto.key=key;sessionStorage.removeItem('unrelated-storage-probe');await v.dispose();}
});
test('an unknown configuration blocks every new save and is rediscovered after remount without changing its identity',async()=>{
 const {default:Management}=await load('react-app/pages/ManagementPage.jsx'),owner='feedback-config-unknown',writes=[];
 const catalog={effective_values:{},versions:{'endpoint:S':1},endpoints:[{id:'S',kind:'openai-compatible',base_url:'https://example.test/v1'}],bindings:[]};
 const w=configurationWorkspace(owner,{read:async()=>structuredClone(catalog),endpoint:async body=>{writes.push(body);throw Object.assign(Error('lost receipt'),{status:503});},save:async body=>{writes.push(body);return {};}});
 let v=await mountReact(vite,Management,{workspace:w});
 try{
  await v.input(v.host.querySelector('#config-服务地址 input[type=url]'),'https://example.test/unknown');await v.click(v.host.querySelector('[data-testid=config-save]'));
  assert.equal(writes.length,1);assert.equal(v.host.querySelector('[data-testid=config-save]').disabled,true);assert.ok(button(v.host,'核对原提交'));
  const key=[...Array(sessionStorage.length)].map((_,i)=>sessionStorage.key(i)).find(key=>key.startsWith('fluctlight:approved-config-command:')&&key.includes(owner)),identity=sessionStorage.getItem(key);
  await act(async()=>v.host.querySelector('form').dispatchEvent(new window.Event('submit',{bubbles:true,cancelable:true})));assert.equal(writes.length,1);
  await v.dispose();v=await mountReact(vite,Management,{workspace:w});assert.ok(button(v.host,'核对原提交'));assert.equal(v.host.querySelector('[data-testid=config-save]').disabled,true);
  await act(async()=>v.host.querySelector('form').dispatchEvent(new window.Event('submit',{bubbles:true,cancelable:true})));assert.equal(writes.length,1);assert.equal(sessionStorage.getItem(key),identity);
 }finally{await v.dispose();for(const key of [...Array(sessionStorage.length)].map((_,i)=>sessionStorage.key(i)))if(key.includes(owner))sessionStorage.removeItem(key);}
});
test('a restored stale connection has a reachable baseline read that preserves draft and unlocks saving only after confirmation',async()=>{
 const {default:Management}=await load('react-app/pages/ManagementPage.jsx'),owner='feedback-config-stale';let reads=0;
 const catalog={effective_values:{},versions:{'endpoint:S':1},endpoints:[{id:'S',kind:'openai-compatible',base_url:'https://example.test/v1'}],bindings:[]};
 const w=configurationWorkspace(owner,{read:async()=>{reads++;return structuredClone(catalog);}});let v=await mountReact(vite,Management,{workspace:w});
 try{
  await v.input(v.host.querySelector('#config-服务地址 input[type=url]'),'https://example.test/retained-draft');await v.dispose();catalog.versions['endpoint:S']=2;v=await mountReact(vite,Management,{workspace:w});
  assert.equal(v.host.querySelector('[data-testid=config-save]').disabled,true);const reread=button(v.host,'读取最新基线（保留输入）');assert.ok(reread);const before=reads;await v.click(reread);assert.equal(reads,before+1);
  assert.equal(v.host.querySelector('#config-服务地址 input[type=url]').value,'https://example.test/retained-draft');assert.equal(v.host.querySelector('[data-testid=config-save]').disabled,false);assert.equal(v.host.querySelector('[role=alert]'),null);
 }finally{await v.dispose();for(const key of [...Array(sessionStorage.length)].map((_,i)=>sessionStorage.key(i)))if(key.includes(owner))sessionStorage.removeItem(key);}
});
test('task records use source actions and never turn a status into numeric progress',async()=>{
 const {default:Task}=await load('react-app/pages/TaskDetailPage.tsx');const state=proxy({session:{actorId:'task-page-owner'}}),w={state,subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state),navigatePath(){},services:{operationsClient:{task:async()=>({task_id:'T',kind:'visual_identity.prepare',status:'running',steps:[]})}}};const v=await mountReact(vite,Task,{workspace:w,props:{surface:'diagnostic',route:{feature:{params:{taskId:'T'}},query:new URLSearchParams()}}});try{assert.equal(v.host.querySelector('[role=progressbar]'),null);assert.equal(v.host.querySelector('[role=tab][data-state=active]').textContent,'执行阶段');await act(async()=>button(v.host,'执行阶段').dispatchEvent(new window.MouseEvent('mousedown',{bubbles:true,button:0})));await v.flush();assert.match(v.host.textContent,/尚无已记录的生命周期事件/);assert.match(v.host.querySelector('.replica-task-overview').textContent,/仍在执行；完成前不会显示为已完成/);assert.equal(button(v.host,'重试任务'),undefined);await act(async()=>button(v.host,'任务信息').dispatchEvent(new window.MouseEvent('mousedown',{bubbles:true,button:0})));await v.flush();await v.click(button(v.host,'查看完整任务记录'));assert.match(v.host.textContent,/完整任务信息与关联来源/);}finally{await v.dispose();}
});
test('data validation refuses a changed input after the read and failed export preserves the exact raw draft',async()=>{
 const {configureDomainService}=await load('v3/proto/services.js'),store=await load('v3/proto/store.js'),{renderRealData}=await load('v3-domain/data-tools.js');store.replaceSnapshot({...store.get(),session:{actorId:'data-test-owner'},characters:{A:{id:'A'}},groups:{}});let finish;configureDomainService('dataTools',{backups:async()=>({items:[],next_cursor:''}),validatePack:()=>new Promise(r=>finish=r),exportPack:async()=>{throw Error('export unavailable');}});const host=document.createElement('div');document.body.append(host);const dispose=renderRealData(host,{navigate(){}});try{const field=host.querySelector('[data-input]');field.value='{"unknown":false,"number":0}';field.dispatchEvent(new window.Event('input',{bubbles:true}));const pending=host.querySelector('[data-validate]').onclick({target:host.querySelector('[data-validate]')});field.value='{"newer":null}';field.dispatchEvent(new window.Event('input',{bubbles:true}));finish({entries:[],external_bindings:[],publish_order:[],digest:'original'});await pending;assert.match(host.querySelector('[data-error]').textContent,/草稿已变化/);assert.equal(host.querySelector('[data-import]'),null);await host.querySelector('[data-export]').onclick({target:host.querySelector('[data-export]')});assert.equal(field.value,'{"newer":null}');assert.equal(host.querySelector('[data-export-result]').textContent,'');assert.match(host.querySelector('[data-error]').textContent,/服务暂时无法连接/);assert.match(host.textContent,/位已读取角色/);assert.equal(host.querySelector('[data-original]').hidden,true);}finally{dispose();host.remove();}
});

test('domain field blur records carrier selection without stealing pointer or Tab focus; explicit restoration still forwards',async()=>{
 const {default:Ports}=await load('react-app/shared/DomainPrimitives.tsx'),{Sheet,SheetContent,SheetTitle,SheetDescription}=await load('components/ui/sheet.tsx');
 function View(){const [root,setRoot]=React.useState(null);return React.createElement(Sheet,{open:true},React.createElement(SheetContent,null,React.createElement(SheetTitle,null,'双字段确认'),React.createElement(SheetDescription,null,'焦点同步回归'),React.createElement('div',{ref:setRoot,dangerouslySetInnerHTML:{__html:'<label>名称<input id="first" name="name" data-domain-ui="field" value="draft value"></label><label>理由<textarea id="second" name="reason" data-domain-ui="field"></textarea></label>'}}),React.createElement(Ports,{root})));}
 const v=await mountReact(vite,View);try{const source=document.querySelector('#first'),first=document.querySelector('#first--ui'),second=document.querySelector('#second--ui'),native=first.setSelectionRange.bind(first);let forwarded=0,related;source.addEventListener('focusout',event=>related=event.relatedTarget);first.setSelectionRange=(...args)=>{forwarded++;native(...args);first.focus();};await act(async()=>{first.focus();native(2,5);second.focus();});assert.equal(document.activeElement,second);assert.equal(source.selectionStart,2);assert.equal(source.selectionEnd,5);assert.equal(forwarded,0);assert.equal(related,second);await act(async()=>{source.focus();source.setSelectionRange(1,4);});assert.equal(document.activeElement,first);assert.equal(first.selectionStart,1);assert.equal(first.selectionEnd,4);assert.equal(forwarded,1);await act(async()=>{first.dispatchEvent(new window.KeyboardEvent('keydown',{key:'Tab',bubbles:true}));second.focus();});assert.equal(document.activeElement,second);assert.equal(source.selectionStart,1);}finally{await v.dispose();}
});

test('a received durable command recovers failed readback after reopening without a second mutation',async()=>{
 const {default:OverlayHost}=await load('react-app/shared/OverlayHost.tsx'),{durableCommandDrawer}=await load('v3/proto/components/durable-command-drawer.js'),store=await load('v3/proto/store.js');
 store.replaceSnapshot({...store.get(),session:{actorId:'drawer-readback-owner'}});
 const state=proxy({session:{actorId:'drawer-readback-owner'}}),w={state,subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state)};
 const v=await mountReact(vite,OverlayHost,{workspace:w});let writes=0,reads=0,fail=true,d;
 const options={slot:'readback-proof',title:'原结果恢复',body:'<input name="reason" value="original">',read:el=>({reason:el.querySelector('input').value}),execute:async()=>{writes++;return {id:'confirmed'};},onSaved:async result=>{reads++;assert.equal(result.id,'confirmed');if(fail)throw Error('GET unavailable');}};
 try{
  await act(async()=>{d=durableCommandDrawer(options);});await v.flush();
  await act(async()=>{d.el.querySelector('[data-command-send]').click();});await v.flush();
  assert.match(d.el.textContent,/原操作已有回执/);assert.equal(d.el.querySelector('[data-command-error]').dataset.feedbackKind,'action-required');assert.equal(d.el.querySelector('[data-command-send]').disabled,true);
  await act(async()=>d.close());await v.flush();
  await act(async()=>{d=durableCommandDrawer(options);});await v.flush();
  assert.equal(d.el.querySelector('[data-command-send]').disabled,true);assert.match(d.el.querySelector('[data-command-retry]').textContent,/重新读取原结果/);
  d.el.querySelector('input').value='newer recovery reason';fail=false;await act(async()=>d.el.querySelector('[data-command-retry]').click());await v.flush();
  assert.equal(writes,1);assert.equal(reads,2);assert.ok(d.el.isConnected);assert.equal(d.el.querySelector('input').value,'newer recovery reason');assert.equal(sessionStorage.getItem('fluctlight-studio:drawer-readback-owner:readback-proof:command:accepted'),null);
 }finally{await v.dispose();}
});

test('a durable command checkpoints a late receipt after close, but never after logout and same-Owner re-entry',async()=>{
 const {default:OverlayHost}=await load('react-app/shared/OverlayHost.tsx'),{durableCommandDrawer}=await load('v3/proto/components/durable-command-drawer.js'),store=await load('v3/proto/store.js');
 const owner='drawer-late-owner';store.replaceSnapshot({...store.get(),session:{actorId:owner}});
 const state=proxy({session:{actorId:owner}}),w={state,subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state)},v=await mountReact(vite,OverlayHost,{workspace:w});
 let finish,d,writes=0,reads=0;const options={slot:'late-proof',title:'迟到回执',body:'<input name="reason" value="original">',read:()=>({reason:'original'}),execute:()=>{writes++;return new Promise(resolve=>finish=resolve);},onSaved:async()=>{reads++;}};
 const key=`fluctlight-studio:${owner}:late-proof:command`;
 try{
  await act(async()=>{d=durableCommandDrawer(options);});await v.flush();await act(async()=>{d.el.querySelector('[data-command-send]').click();});
  await act(async()=>d.close());await act(async()=>finish({id:'late'}));await v.flush();assert.ok(sessionStorage.getItem(key+':accepted'));assert.equal(reads,0);
  await act(async()=>{d=durableCommandDrawer(options);});await v.flush();await act(async()=>d.el.querySelector('[data-command-retry]').click());await v.flush();assert.equal(writes,1);assert.equal(reads,1);
  await act(async()=>{d=durableCommandDrawer(options);});await v.flush();await act(async()=>d.el.querySelector('[data-command-send]').click());
  await act(async()=>{store.replaceSnapshot({...store.get(),session:null});store.replaceSnapshot({...store.get(),session:{actorId:owner}});});
  const newer='{"version":1,"idempotencyKey":"new-session","value":{"reason":"new"},"attempts":1}';sessionStorage.setItem(key,newer);
  await act(async()=>finish({id:'obsolete'}));await v.flush();assert.equal(sessionStorage.getItem(key),newer);assert.equal(sessionStorage.getItem(key+':accepted'),null);assert.equal(reads,1);
 }finally{await v.dispose();}
});

test('a durable receipt readback retains input edited while submission is waiting',async()=>{
 const {default:OverlayHost}=await load('react-app/shared/OverlayHost.tsx'),{durableCommandDrawer}=await load('v3/proto/components/durable-command-drawer.js'),store=await load('v3/proto/store.js');
 const owner='drawer-newer-owner';store.replaceSnapshot({...store.get(),session:{actorId:owner}});const state=proxy({session:{actorId:owner}}),w={state,subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state)},v=await mountReact(vite,OverlayHost,{workspace:w});let finish,d;
 try{await act(async()=>{d=durableCommandDrawer({slot:'newer-proof',title:'保留新输入',body:'<input name="reason" value="original">',read:el=>({reason:el.querySelector('input').value}),execute:()=>new Promise(resolve=>finish=resolve),onSaved:async()=>{}});});await v.flush();await act(async()=>d.el.querySelector('[data-command-send]').click());d.el.querySelector('input').value='newer';await act(async()=>finish({id:'saved'}));await v.flush();assert.ok(d.el.isConnected);assert.equal(d.el.querySelector('input').value,'newer');assert.match(d.el.textContent,/新输入仍保留/);}finally{await v.dispose();}
});

test('unreadable durable records show a real local reread and never replace the original identity with a fresh command',async()=>{
 const {default:OverlayHost}=await load('react-app/shared/OverlayHost.tsx'),{durableCommandDrawer}=await load('v3/proto/components/durable-command-drawer.js'),store=await load('v3/proto/store.js');
 const owner='drawer-unreadable-owner';store.replaceSnapshot({...store.get(),session:{actorId:owner}});const state=proxy({session:{actorId:owner}}),w={state,subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state)},v=await mountReact(vite,OverlayHost,{workspace:w});let d,writes=0,reads=0;
 const key=`fluctlight-studio:${owner}:unreadable:command:accepted`,raw='{original-unreadable';sessionStorage.setItem(key,raw);
 try{
  await act(async()=>{d=durableCommandDrawer({slot:'unreadable',title:'核对原记录',body:'<input name="reason" value="newer">',read:el=>({reason:el.querySelector('input').value}),execute:async()=>{writes++;return {id:'new'};},onSaved:async result=>{reads++;assert.equal(result.id,'original-result');}});});await v.flush();
  assert.equal(d.el.querySelector('[data-command-send]').disabled,true);assert.equal(d.el.querySelector('[data-command-error]').dataset.feedbackKind,'error');assert.match(d.el.querySelector('[data-command-retry]').textContent,/重新读取原提交记录/);assert.equal(sessionStorage.getItem(key),raw);assert.equal(writes,0);
  await act(async()=>d.el.querySelector('[data-command-retry]').click());await v.flush();assert.equal(sessionStorage.getItem(key),raw);assert.equal(writes,0);
  sessionStorage.setItem(key,JSON.stringify({version:1,idempotencyKey:'original-key',value:{reason:'original'},result:{id:'original-result'}}));
  await act(async()=>d.el.querySelector('[data-command-retry]').click());await v.flush();assert.match(d.el.querySelector('[data-command-retry]').textContent,/重新读取原结果/);assert.equal(reads,0);
  await act(async()=>d.el.querySelector('[data-command-retry]').click());await v.flush();assert.equal(writes,0);assert.equal(reads,1);assert.equal(sessionStorage.getItem(key),null);assert.equal(d.el.querySelector('input').value,'newer');
 }finally{await v.dispose();}
});


test('logout clears configuration recovery and inactive management preferences for exactly the original Owner',async()=>{
 const store=await load('v3/proto/store.js');await load('v3/proto/components/studio-draft-storage.js');
 const owner='config-cleanup-owner';store.replaceSnapshot({...store.get(),session:{actorId:owner}});
 const keys=[`fluctlight:approved-config-command:${JSON.stringify([owner,'endpoint'])}`,`fluctlight:approved-policy:${JSON.stringify([owner,'A'])}`,`fluctlight:management-view:${owner}:inbox`];
 const foreign=`fluctlight:approved-policy:${JSON.stringify(['other-owner','A'])}`;
 for(const key of [...keys,foreign])sessionStorage.setItem(key,'original');
 store.replaceSnapshot({...store.get(),session:null});
 for(const key of keys)assert.equal(sessionStorage.getItem(key),null);assert.equal(sessionStorage.getItem(foreign),'original');
});

test('the native history deep route waits for its role directory, retries the original cursor and returns without losing the chat draft',async()=>{
 const {approvedRoute}=await load('approved-ui/routing.mjs'),{createConversationController}=await load('state/conversation.ts');
 const route=approvedRoute('#/c/A/chat/history?q=bookmark&returnTo=%23%2Fc%2FA%2Fchat%3Fmessage%3Danchor');assert.equal(route.feature.native,'chat-history');
 const Chat=await route.feature.load(),store=createConversationController();store.fluctlightId='A';store.conversation={id:'C'};store.messages=[];
 const state=proxy({session:{actorId:'history-route-owner'},selectedId:'A',characters:[{id:'A',name:'原角色',schedule:[],garments:[],wearing:{},_directory:{}}],errors:{},loading:{}});
 let finishDirectory,fail=true;const calls=[],moves=[];
 const w={state,subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state),current:{get value(){return state.characters[0];}},currentScope:()=>JSON.stringify([state.session.actorId,state.selectedId]),isCurrent:(owner,fid)=>owner===state.session.actorId&&fid===state.selectedId,conversation:()=>store,openConversation:async()=>{},clock:()=>'',detail:async()=>{},loadWardrobe:async()=>{},services:{mediaClient:{url:id=>id}},navigatePath:path=>moves.push(path),client:{conversationDirectory:fid=>{calls.push(['directory',fid]);return new Promise(resolve=>finishDirectory=resolve);},searchConversationMessages:async(fid,q,options)=>{calls.push(['search',fid,q,options]);if(options.cursor&&fail){fail=false;throw Error('append unavailable');}return {items:[{id:options.cursor?'older':'current',kind:'assistant',text:options.cursor?'older row':'original row'}],nextCursor:options.cursor?'':'frozen-cursor'};},selectDirectConversation:async()=>{throw Error('browsing must never select');}}};
 const props={preview:false,onGo(){},historyRoute:route};const v=await mountReact(vite,Chat,{workspace:w,props});
 try{
  assert.deepEqual(calls,[['directory','A']]);
  await act(async()=>finishDirectory({items:[{conversation:{id:'C',title:'原会话'},unreadCount:0}],currentConversationId:'C',nextCursor:''}));await v.flush();
  assert.equal(calls[1][1],'A');assert.equal(calls[1][2],'bookmark');const dialog=()=>document.querySelector('[role=dialog]');
  await v.click(button(dialog(),'加载更多消息'));assert.match(dialog().textContent,/original row/);assert.match(dialog().textContent,/服务暂时无法连接/);
  await v.input(dialog().querySelector('input'),'new unsubmitted query');await v.click(button(dialog(),'重新读取历史'));assert.deepEqual(calls[3],calls[2]);assert.equal(dialog().querySelector('input').value,'new unsubmitted query');assert.match(dialog().textContent,/older row/);
  await act(async()=>document.dispatchEvent(new window.KeyboardEvent('keydown',{key:'Escape',bubbles:true})));assert.equal(moves.at(-1),'/c/A/chat?message=anchor');
  await v.update({...props,historyRoute:undefined});const composer=v.host.querySelector('textarea[aria-label="聊天消息"]');await v.input(composer,'unsent role A draft');
  const next=approvedRoute('#/c/A/chat/history?q=second');await v.update({...props,historyRoute:next});await act(async()=>finishDirectory({items:[{conversation:{id:'C',title:'原会话'},unreadCount:0}],currentConversationId:'C',nextCursor:''}));await v.flush();assert.equal(calls.at(-1)[2],'second');
  await act(async()=>document.dispatchEvent(new window.KeyboardEvent('keydown',{key:'Escape',bubbles:true})));assert.equal(moves.at(-1),'/c/A/chat');await v.update({...props,historyRoute:undefined});assert.equal(v.host.querySelector('textarea[aria-label="聊天消息"]'),composer);assert.equal(composer.value,'unsent role A draft');
 }finally{await v.dispose();}
});


test('r21 clean settings disable writes and preserve actual SYSTEM_ONE fields across edits and discard',async()=>{
 const {default:Management}=await load('react-app/pages/ManagementPage.jsx');let writes=0;
 const initial={enabled:false,media_enabled:true,endpoint:'https://actual-system-one.invalid/v1',min_probability:0,min_margin:0,timeout_ms:10000,budget_ms:10000,concurrency:1,batch_size:8,retention_days:7,model:'actual-model',model_revision:'actual-version',max_deferrals:3,deferral_seconds:60,strategy:'choice_argmax',request_bytes:262144,response_bytes:1048576,custom:{zero:0,disabled:false}};
 const catalog={effective_values:{system_one:initial},versions:{system_one:7},value_sources:{system_one:'runtime_default'},endpoints:[],bindings:[]};
 const w=configurationWorkspace('r21-system-one-read',{read:async()=>structuredClone(catalog),save:async()=>{writes++;},endpoint:async()=>{writes++;}});w.state.managementSection='高级';
 const ui=await mountReact(vite,Management,{workspace:w});
 try{
  const main=ui.host.querySelector('#config-高级 .settings-system-one-card'),save=ui.host.querySelector('[data-testid=config-save]');
  assert.equal(main.querySelector('h2').textContent,'决策模型（System One）');assert.equal(main.querySelector('[aria-label="服务地址"]').value,initial.endpoint);assert.equal(main.querySelector('[aria-label="最低置信概率精确值"]').value,'0');assert.equal(main.querySelector('[aria-label="领先候选最小差值精确值"]').value,'0');
  assert.ok(!main.querySelector('[data-slot=collapsible]'));assert.equal(main.querySelector('[aria-label="启用决策模型"]').getAttribute('aria-checked'),'false');assert.equal(main.querySelector('[aria-label="用于媒体决策"]').getAttribute('aria-checked'),'true');
  assert.equal(save.disabled,true);assert.equal(button(ui.host,'放弃修改').disabled,true);assert.match(ui.host.querySelector('[data-testid=config-save-bar]').textContent,/系统默认/);
  await ui.click(save);await act(async()=>ui.host.querySelector('form').dispatchEvent(new window.Event('submit',{bubbles:true,cancelable:true})));assert.equal(writes,0);assert.deepEqual(catalog.effective_values.system_one,initial);
  await ui.input(main.querySelector('[aria-label="服务地址"]'),'https://edited.invalid/v1');assert.equal(save.disabled,false);assert.equal(button(ui.host,'放弃修改').disabled,false);await ui.click(button(ui.host,'放弃修改'));assert.equal(main.querySelector('[aria-label="服务地址"]').value,initial.endpoint);assert.equal(save.disabled,true);assert.equal(writes,0);
 }finally{await ui.dispose();}
});

test('decision model Authorization token shows only configured state and writes set, replace and clear under system_one:systemone',async()=>{
 const {default:Management}=await load('react-app/pages/ManagementPage.jsx');const writes=[];
 const system_one={enabled:true,media_enabled:false,endpoint:'https://system-one.invalid/v1/systemone',min_probability:0.65,min_margin:0.15,timeout_ms:10000,budget_ms:10000,concurrency:1,batch_size:8,retention_days:7,model:'m',model_revision:'r',max_deferrals:3,deferral_seconds:60,strategy:'choice_guarded',request_bytes:262144,response_bytes:1048576};
 for(const configured of [false,true]){
  writes.length=0;
  const catalog={effective_values:{system_one},versions:{system_one:3,...(configured?{'secret:system_one:systemone':2}:{})},value_sources:{system_one:'stored'},endpoints:[],bindings:[],configured_secrets:configured?['system_one:systemone','provider:S']:['provider:S']};
  const w=configurationWorkspace('system-one-token-'+configured,{read:async()=>structuredClone(catalog),save:async body=>{writes.push(structuredClone(body));return {};},command:async()=>({applied_versions:{}})});w.state.managementSection='高级';
  const ui=await mountReact(vite,Management,{workspace:w});
  try{
   const main=ui.host.querySelector('#config-高级 .settings-system-one-card'),token=main.querySelector('[aria-label="授权令牌（Authorization）"]'),status=main.querySelector('[data-secret-status]'),save=ui.host.querySelector('[data-testid=config-save]');
   assert.equal(main.querySelector('h2').textContent,'决策模型（System One）');
   assert.equal(token.type,'password');assert.equal(token.value,'');assert.equal(status.dataset.secretStatus,configured?'configured':'unconfigured');assert.match(status.textContent,configured?/已配置/:/未配置/);
   assert.equal(!!main.querySelector('[aria-label="清除已保存的令牌"]'),configured);assert.equal(save.disabled,true);
   await ui.input(token,'  new-token  ');assert.equal(save.disabled,false);
   await ui.click(save);for(let i=0;i<50&&!writes.length;i++)await act(async()=>new Promise(resolve=>setTimeout(resolve,5)));
   assert.equal(writes.length,1);assert.deepEqual(writes[0].secrets,{'system_one:systemone':'new-token'});assert.equal(writes[0].clearSecrets,undefined);assert.equal(writes[0].values,undefined);assert.equal(writes[0].expectedVersions['secret:system_one:systemone'],configured?2:0);
   for(let i=0;i<50&&token.value;i++)await act(async()=>new Promise(resolve=>setTimeout(resolve,5)));
   assert.equal(token.value,'');assert.equal(main.querySelector('[data-secret-status]').dataset.secretStatus,'configured');assert.ok(!ui.host.textContent.includes('new-token'));
   const clear=main.querySelector('[aria-label="清除已保存的令牌"]');assert.ok(clear);await ui.click(clear);
   await ui.click(save);for(let i=0;i<50&&writes.length<2;i++)await act(async()=>new Promise(resolve=>setTimeout(resolve,5)));
   assert.equal(writes.length,2);assert.deepEqual(writes[1].clearSecrets,['system_one:systemone']);assert.equal(writes[1].secrets,undefined);
   for(let i=0;i<50&&main.querySelector('[data-secret-status]').dataset.secretStatus!=='unconfigured';i++)await act(async()=>new Promise(resolve=>setTimeout(resolve,5)));
   assert.equal(main.querySelector('[data-secret-status]').dataset.secretStatus,'unconfigured');assert.equal(main.querySelector('[aria-label="清除已保存的令牌"]'),null);
  }finally{await ui.dispose();}
 }
});

test('r21 data domain navigation icons survive and summary reaches real backup controls without mutation',async()=>{
 const {configureDomainService}=await load('v3/proto/services.js'),store=await load('v3/proto/store.js'),{renderRealData}=await load('v3-domain/data-tools.js'),{default:Ports}=await load('react-app/shared/DomainPrimitives.tsx');let writes=0,reads=0;
 store.replaceSnapshot({...store.get(),session:{actorId:'r21-backup-navigation'},characters:{},groups:{}});
 configureDomainService('dataTools',{backups:async()=>{reads++;return {items:[],next_cursor:''};},backupCommand:async()=>{writes++;}});
 const host=document.createElement('div');document.body.append(host);const dispose=renderRealData(host,{navigate(){}}),ui=await mountReact(vite,Ports,{props:{root:host}});
 try{
  await ui.flush();const links=[...host.querySelectorAll('nav a[data-slot=button]')];assert.equal(links.length,9);assert.equal(links.filter(link=>link.querySelector('svg')).length,9);assert.equal(links.find(link=>link.textContent.includes('诊断与任务')).getAttribute('href'),'#/diag?view=tasks');assert.equal(links.find(link=>link.getAttribute('aria-current')==='page').textContent,'数据管理');
  const heading=host.querySelector('[data-backup-heading]');let scrolled=false;heading.scrollIntoView=()=>scrolled=true;
  await ui.click(button(host,'查看业务备份与创建任务'));assert.equal(scrolled,true);assert.equal(heading.ownerDocument.activeElement,heading);assert.ok(button(host,'创建备份任务'));assert.equal(writes,0);assert.equal(reads,1);assert.match(host.textContent,/最大 3 MiB/);assert.doesNotMatch(host.textContent,/组已修改的数据|份本地备份/);
 }finally{await ui.dispose();dispose();host.remove();}
});
