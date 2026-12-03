import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from './support/module-server.mjs';
import {fileURLToPath} from 'node:url';
import {mountReact,installDOM} from './helpers/react-dom.mjs';
const env=installDOM();
const vite=await createServer({root:fileURLToPath(new URL('../',import.meta.url)),appType:'custom',logLevel:'silent',server:{middlewareMode:true}});
const load=path=>vite.ssrLoadModule('/src/'+path);
test.after(async()=>{await vite.close();env.restore();});

const debugDisabled=()=>Object.assign(new Error('diagnostic debug read is disabled'),{code:'diagnostic_debug_read_disabled',status:403});
const agentRun={ref:'agent-1',kind:'agent-runs',data:{agent_id:'conversation_reply',status:'completed',created_at:'2026-11-16T02:00:00Z'}};

async function mountDrawer(read){
 const {default:Drawer}=await load('react-app/shared/TurnTimeline.tsx');
 const workspace={state:{session:{actorId:'turn-reads'}},subscribe:()=>()=>{},getSnapshot:()=>workspace.state,services:{}};
 const view=await mountReact(vite,Drawer,{workspace,props:{turnId:'turn-reads',onClose(){},read}});
 await view.flush();
 return {view,sheet:document.querySelector('[data-testid="turn-details"]')};
}

test('debug-read refusal of model-runs only marks the model section; agent runs still render',async()=>{
 const {view,sheet}=await mountDrawer(async kind=>{if(kind==='model-runs')throw debugDisabled();return {items:[agentRun],next_cursor:''};});
 try{
  assert.equal(sheet.querySelector('[data-turn-timeline]').dataset.state,'ready');
  const notice=sheet.querySelector('[data-turn-model-runs-unread]');
  assert.ok(notice,'model section explains that its records were not read');
  assert.match(notice.textContent,/诊断读取未开启/);
  assert.match(sheet.querySelector('[aria-label="Agent 运行"]').textContent,/1 次/);
  assert.match(sheet.querySelector('[data-turn-summary]').textContent,/模型调用记录未读取.*记录了 1 次 Agent 运行/s);
  assert.doesNotMatch(sheet.textContent,/共 0 次模型调用|这一轮没有记录到模型调用/);
 }finally{await view.dispose();}
});

test('agent-runs failure keeps model calls visible and the whole drawer only fails when both reads fail',async()=>{
 const call={ref:'call-1',kind:'model-runs',data:{status:'completed',model_id:'m',created_at:'2026-11-16T02:00:00Z'}};
 let mounted=await mountDrawer(async kind=>{if(kind==='agent-runs')throw Object.assign(new Error('x'),{status:503,code:'diagnostics_temporarily_unavailable'});return {items:[call],next_cursor:''};});
 try{
  assert.equal(mounted.sheet.querySelectorAll('.replica-task-result-list > li').length,1);
  assert.ok(mounted.sheet.querySelector('[data-turn-agent-runs-unread]'));
 }finally{await mounted.view.dispose();}
 mounted=await mountDrawer(async()=>{throw debugDisabled();});
 try{
  assert.equal(mounted.sheet.querySelector('[data-turn-timeline]').dataset.state,'error');
 }finally{await mounted.view.dispose();}
});

test('read notices follow the HTTP outcome before route wording',async()=>{
 const {serviceUnavailableNotice,readErrorCause}=await load('approved-ui/service-unavailable.mjs');
 const notice=(status,code,message)=>serviceUnavailableNotice(readErrorCause(Object.assign(new Error(message),{status,code})));
 assert.equal(notice(404,'conversation_not_found','Conversation is unavailable').kind,'not_found');
 assert.match(notice(403,'fluctlights_unavailable','Fluctlights are unavailable').reason,/没有读取此内容的权限/);
 assert.equal(notice(401,'unauthenticated','Authentication is required').kind,'session');
 const retry=notice(503,'history_temporarily_unavailable','The service is temporarily unavailable; retry later');
 assert.equal(retry.kind,'service');assert.doesNotMatch(retry.reason,/权限|没有找到/);
 const {readErrorMessage,errorMessage}=await load('v3/domain-presentation.mjs');
 assert.equal(readErrorMessage(Object.assign(new Error('x'),{status:503,code:'fluctlights_temporarily_unavailable'})),'服务暂时无法连接，请稍后重新读取。');
 assert.equal(errorMessage(Object.assign(new Error('x'),{status:503,code:'history_temporarily_unavailable'})),'更早的对话记录暂时无法读取，请重试。');
 assert.match(readErrorMessage(Object.assign(new Error('Fluctlights are unavailable'),{status:403,code:'fluctlights_unavailable'})),/没有读取此内容的权限/);
 assert.match(readErrorMessage(Object.assign(new Error('Conversation is unavailable'),{status:404,code:'conversation_not_found'})),/没有找到/);
});
