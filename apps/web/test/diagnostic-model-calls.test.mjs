import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from './support/module-server.mjs';
import {fileURLToPath} from 'node:url';
import {proxy,snapshot,subscribe} from 'valtio/vanilla';
import {act,installDOM,mountReact} from './helpers/react-dom.mjs';
const env=installDOM(),vite=await createServer({root:fileURLToPath(new URL('../',import.meta.url)),appType:'custom',logLevel:'silent',server:{middlewareMode:true}});
test.after(async()=>{await vite.close();env.restore();});
const load=path=>vite.ssrLoadModule('/src/'+path),button=(root,text)=>[...root.querySelectorAll('button')].find(n=>n.textContent.trim()===text);
const row=(ref="initial",data={})=>({ref,kind:'model-runs',occurred_at:'2026-10-30T01:00:00Z',data:{title:'实际用途 '+ref,scenario:'wake_up',status:'completed',model_id:'实际模型',prompt:{messages:[{role:'user',content:'完整请求'}]},response:false,...data}});
let owner=0;
function workspace(page){const state=proxy({session:{actorId:'calls-'+owner++},selectedId:'A',characters:[{id:'A',name:'角色甲'}],managementTab:'运行诊断',operations:[],errors:{},runtimeCatalog:{}});return{state,subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state),currentScope:()=>state.session.actorId+'-A',services:{configurationClient:{read:async()=>({effective_values:{},endpoints:[],bindings:[],versions:{}}),catalog:async()=>({agents:[]})},diagnosticsClient:{page}},notify(){},navigatePath(){}};}
async function mount(w){const previous=window.location.hash;window.location.hash='#/diag?view=calls&correlationId=original';const {default:Management}=await load('react-app/pages/ManagementPage.jsx');const v=await mountReact(vite,Management,{workspace:w});await act(async()=>[...v.host.querySelectorAll('[role=tab]')].find(n=>n.textContent==='模型调用记录').dispatchEvent(new window.MouseEvent('mousedown',{bubbles:true,button:0})));await v.flush();await changeCorrelation('original');await v.flush();return {...v,dispose:async()=>{await v.dispose();window.location.hash=previous;}};}
async function changeCorrelation(value){await act(async()=>{window.location.hash='#/diag?view=calls&correlationId='+value;window.dispatchEvent(new window.HashChangeEvent('hashchange'));});}
test('primary list stays compact and call dialog owns raw values, Close and source focus',async()=>{
 const moves=[],w=workspace(async(kind)=>({items:kind==='model-runs'?[row('physical',{status:'error',error_code:'exact_provider_code',error:{message:'实际调用失败'}})]:[],next_cursor:''}));w.navigatePath=value=>moves.push(value);
 const v=await mount(w);try{const surface=v.host.querySelector('.replica-model-calls-surface');assert.match(surface.textContent,/最近的模型调用/);assert.equal(v.host.querySelector('[data-testid=diag-filters]'),null);assert.equal(v.host.querySelector('[aria-label=更多运行记录]'),null);const source=surface.querySelector('[data-testid=diag-open-physical]');assert.match(source.textContent,/实际用途 physical/);assert.match(source.textContent,/耗时未记录/);assert.match(source.textContent,/失败/);assert.equal(source.querySelectorAll('button').length,0);await v.click(source);let dialog=document.querySelector('[role=dialog]');assert.ok(dialog.classList.contains('replica-model-call-dialog'));assert.ok(!dialog.classList.contains('replica-dialog-wide'));assert.doesNotMatch(dialog.querySelector('[aria-label=调用错误]').textContent,/exact_provider_code/);assert.match(dialog.querySelector('[aria-label=调用错误]').textContent,/实际调用失败/);for(const node of [...dialog.querySelectorAll('.replica-raw-content-trigger[aria-expanded=false]')])await v.click(node);assert.match(dialog.querySelector('[data-testid=call-input]').textContent,/任务数据.*完整请求/s);assert.doesNotMatch(dialog.querySelector('[data-testid=call-input]').textContent,/\\n/);for(const toggle of [...dialog.querySelectorAll('button')].filter(n=>n.textContent.trim()==='查看原始 JSON'))await v.click(toggle);assert.deepEqual([...dialog.querySelectorAll('pre')].slice(-2).map(n=>n.textContent),[JSON.stringify(row('physical').data.prompt,null,2),'false']);assert.match(dialog.querySelector('[aria-label=调用错误]').textContent,/实际调用失败/);await v.click(button(dialog,'查看调用来源与关联记录'));assert.equal(moves.at(-1),'/diag/record/model-runs/physical');await v.click(button(dialog,'关闭'));assert.equal(document.querySelector('[role=dialog]'),null);assert.equal(document.activeElement,source);await v.click(button(v.host,'筛选与更多运行记录'));assert.ok(v.host.querySelector('[data-testid=diag-filters]'));assert.ok(v.host.querySelector('[aria-label=更多运行记录]'));assert.ok(v.host.querySelector('[aria-label=调用类型]'));}finally{await v.dispose();}
});
test('main pagination retries the exact opaque cursor and correlation while retaining confirmed data',async()=>{
 const reads=[];let fail=true;
 const v=await mount(workspace(async(kind,options)=>{reads.push({kind,...options});if(kind!=='model-runs')return{items:[],next_cursor:''};if(options.cursor&&fail)throw Error('fetch failed');return{items:[row(options.cursor?'second':'confirmed')],next_cursor:options.cursor?'':'opaque:/?next=1'};}));
 try{await v.click(button(v.host,'加载更多调用'));assert.match(v.host.textContent,/实际用途 confirmed/);assert.match(v.host.textContent,/调用暂未读全/);assert.doesNotMatch(v.host.textContent,/当前还没有/);fail=false;await v.click(button(v.host,'重新读取调用'));assert.match(v.host.textContent,/实际用途 confirmed/);assert.match(v.host.textContent,/实际用途 second/);assert.deepEqual(reads.filter(r=>r.kind==='model-runs'&&r.correlationId).map(({kind,...o})=>o),[{correlationId:'original',limit:20},{correlationId:'original',limit:20,cursor:'opaque:/?next=1'},{correlationId:'original',limit:20,cursor:'opaque:/?next=1'}]);assert.equal(button(v.host,'加载更多调用'),undefined);}finally{await v.dispose();}
});
test('initial call read failure never looks empty or missing wire fields; retry can reveal actual empty data',async()=>{
 let fail=true;const v=await mount(workspace(async(kind)=>{if(kind==='model-runs'&&fail)throw Error('fetch failed');return{items:[],next_cursor:''};}));
 try{assert.match(v.host.textContent,/调用暂未读全/);assert.doesNotMatch(v.host.textContent,/当前还没有|未记录请求内容|未记录返回内容/);fail=false;await v.click(button(v.host,'重新读取调用'));assert.match(v.host.textContent,/当前还没有这类调用记录/);assert.doesNotMatch(v.host.textContent,/调用暂未读全/);}finally{await v.dispose();}
});
test('correlation switch clears selection and rejects late original pagination',async()=>{
 const reads=[];let resolveOld;const v=await mount(workspace(async(kind,options)=>{reads.push({kind,...options});if(kind!=='model-runs')return{items:[],next_cursor:''};if(options.cursor)return new Promise(resolve=>resolveOld=resolve);return{items:[row(options.correlationId)],next_cursor:options.correlationId==='original'?'old-cursor':''};}));
 try{await v.click(v.host.querySelector('[data-testid=diag-open-original]'));assert.ok(document.querySelector('[role=dialog]'));await changeCorrelation('next');await v.flush();assert.equal(document.querySelector('[role=dialog]'),null);assert.ok(v.host.querySelector('[data-testid=diag-open-next]'));await changeCorrelation('original');await v.flush();await act(async()=>button(v.host,'加载更多调用').click());await changeCorrelation('current');await v.flush();await act(async()=>resolveOld({items:[row('STALE')],next_cursor:'stale-cursor'}));await v.flush();assert.ok(v.host.querySelector('[data-testid=diag-open-current]'));assert.equal(v.host.querySelector('[data-testid=diag-open-STALE]'),null);assert.equal(button(v.host,'加载更多调用'),undefined);assert.deepEqual(reads.filter(r=>r.kind==='model-runs'&&r.correlationId).map(r=>r.correlationId),['original','next','original','original','current']);}finally{await v.dispose();}
});
test('Owner switch retires unresolved main records and selected sources',async()=>{
 const pending=[];const w=workspace((kind)=>kind==='model-runs'?new Promise(resolve=>pending.push(resolve)):Promise.resolve({items:[],next_cursor:''})),v=await mount(w),originalCount=pending.length;
 try{await act(async()=>w.state.session.actorId='new-owner');await v.flush();await act(async()=>{for(const resolve of pending.slice(0,originalCount))resolve({items:[row('STALE OWNER')],next_cursor:'old-owner-cursor'});});await v.flush();assert.equal(v.host.querySelector('[data-testid="diag-open-STALE OWNER"]'),null);assert.equal(document.querySelector('[role=dialog]'),null);}finally{await v.dispose();}
});

test('disabled debug reading explains operator authorization and cannot look like an empty call list',async()=>{
 const v=await mount(workspace(async()=>{throw Object.assign(new Error('diagnostic_debug_read_disabled'),{code:'diagnostic_debug_read_disabled',status:403});}));
 try{
  assert.equal((v.host.textContent.match(/诊断读取未开启，需要管理员在服务端开启后再查看。/g)||[]).length,1);
  assert.doesNotMatch(v.host.textContent,/FLUCTLIGHT_DIAGNOSTIC_DEBUG_READ|diagnostic_debug_read_disabled|重启 API/);
  assert.doesNotMatch(v.host.textContent,/当前还没有这类调用记录/);
  assert.equal(document.querySelector('[role=dialog]'),null);
 }finally{await v.dispose();}
});

test('model call prompt renders messages by role with real newlines and keeps raw JSON behind toggle',async()=>{
 const multiline={messages:[{role:'system',content:'第一行\n第二行'},{role:'user',content:'你好\n世界'}]};
 const v=await mount(workspace(async(kind)=>({items:kind==='model-runs'?[row('multiline',{prompt:multiline,response:{reply:'收到\n回复'}})] : [],next_cursor:''})));
 try{
  await v.click(v.host.querySelector('[data-testid=diag-open-multiline]'));
  const dialog=document.querySelector('[role=dialog]');
  await v.click([...dialog.querySelectorAll('.replica-raw-content-trigger')].find(n=>n.textContent.startsWith('请求内容')));
  const input=dialog.querySelector('[data-testid=call-input]');
  assert.ok(input);
  assert.match(input.textContent,/运行规则.*第一行\n第二行.*任务数据.*你好\n世界/s);
  assert.doesNotMatch(input.textContent,/\\n/);
  assert.equal(dialog.querySelector('pre.replica-model-call-wire'),null);
  await v.click(button(dialog,'查看原始 JSON'));
  const raw=dialog.querySelector('pre.replica-model-call-wire');
  assert.ok(raw);
  assert.equal(raw.textContent,JSON.stringify(multiline,null,2));
  assert.ok(button(dialog,'复制'));
 }finally{await v.dispose();}
});

test('formal call detail opens and closes readonly replay through diagnostic GET facade',async()=>{
 const reads=[];
 const w=workspace(async(kind,query)=>{
  reads.push({kind,...query});
  if(query.limit===30)return {items:kind==='events'?[{ref:'tool-failed',kind,occurred_at:'2026-11-13T00:00:00Z',data:{event_type:'adk.tool.result',status:'failed'}}]:[],next_cursor:'',snapshot:'fixture-snapshot'};
  return {items:kind==='model-runs'?[row('replay-entry',{correlation_id:'formal-parent'})]:[],next_cursor:''};
 });
 const v=await mount(w);
 try{
  await v.click(v.host.querySelector('[data-testid=diag-open-replay-entry]'));
  const dialog=document.querySelector('[role=dialog]');
  await act(async()=>button(dialog,'只读回放此运行').dispatchEvent(new window.KeyboardEvent('keydown',{key:'Enter',bubbles:true})));await v.flush();
  assert.match(dialog.querySelector('[data-testid=replay-record] a[href*="/diag/record/"]').getAttribute('href'),/tool-failed/);
  assert.equal(reads.filter(read=>read.limit===30).length,9);
  assert.ok(reads.filter(read=>read.limit===30).every(read=>read.correlationId==='formal-parent'));
  await act(async()=>button(dialog,'请求与返回').dispatchEvent(new window.KeyboardEvent('keydown',{key:'Enter',bubbles:true})));await v.flush();
  assert.equal(dialog.querySelector('[data-testid=diagnostic-replay]'),null);
 }finally{await v.dispose();}
});

test('multi-round calls merge across read pages and keep single-call detail, peer navigation and original focus',async()=>{
 const reads=[];
 const common={logical_run_id:'run-main',correlation_id:'original',fluctlight_id:'A',role:'conversation_cognition',binding_role:'generic_llm'};
 const w=workspace(async(kind,options)=>{
  reads.push({kind,...options});
  if(kind!=='model-runs')return {items:[],next_cursor:''};
  return options.cursor?{items:[row('first',{...common,sequence:1,stage:'tool_request'}),row('writer',{...common,logical_run_id:'reply:child',parent_run_id:'run-main',role:'fact_only_reply'})],next_cursor:''}:{items:[row('second',{...common,sequence:2,stage:'failed',status:'failed',error_code:'provider_unavailable',round_count:99})],next_cursor:'opaque-loop-next'};
 });
 const v=await mount(w);
 try{
  const retained=v.host.querySelector('[data-testid=diag-open-second]');
  await v.click(button(v.host,'加载更多调用'));
  assert.ok(v.host.querySelector('[data-testid=diag-open-second]')===retained,'追加同组调用不替换原入口节点');
  const group=v.host.querySelector('[data-model-call-group]');
  assert.ok(group);assert.equal(group.querySelectorAll('[data-testid^=diag-open-]').length,2);
  assert.match(v.host.textContent,/已读取 2 次调用 · 1 次失败/);
  assert.doesNotMatch(group.textContent,/99|任务已完成/);
  assert.equal(group.querySelector('[data-testid^=diag-open-]').dataset.testid,'diag-open-first');
  const source=group.querySelector('[data-testid=diag-open-first]');
  await v.click(source);
  let dialog=document.querySelector('[role=dialog]');
  assert.match(dialog.querySelector('nav[aria-label=同组调用] [role=status]').getAttribute('aria-label'),/当前查看第 1 条/);
  await v.click(button(dialog,'下一条调用'));
  dialog=document.querySelector('[role=dialog]');
  assert.equal(document.querySelectorAll('[role=dialog]').length,1);
  assert.doesNotMatch(dialog.querySelector('[aria-label=调用错误]').textContent,/provider_unavailable/);
 assert.match(dialog.querySelector('[aria-label=调用错误]').textContent,/模型服务/);
  assert.match(dialog.querySelector('nav[aria-label=同组调用] [role=status]').getAttribute('aria-label'),/当前查看第 2 条/);
  assert.equal(button(dialog,'下一条调用').disabled,true);
  await v.click(button(dialog,'关闭'));
  assert.equal(document.activeElement,source);
  assert.equal(reads.find(read=>read.cursor)?.cursor,'opaque-loop-next');
 }finally{await v.dispose();}
});
