import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from './support/module-server.mjs';
import {installDOM,mountReact} from './helpers/react-dom.mjs';
const raw=JSON.parse('{"kind":"model-runs","ref":"exact / ?#","data":{"status":"failed","constructor":"future-field","messages":[{"type":"image_url","image_url":{"url":"/api/media/real-input"}}],"tool_calls":[{"id":"native-call","function":{"name":"native_tool","arguments":"{\\\"flag\\\":false}"}}],"unknown":[null,false,0]}}');
test('native diagnostic route reads the requested identity, returns to source, and exports the full selected record',async()=>{
 const env=installDOM(),vite=await createServer();let view;
 try{
  const {default:Page}=await vite.ssrLoadModule('/src/react-app/pages/DiagnosticRecordPage.tsx'),calls=[];
  const workspace={subscribe:()=>()=>{},getSnapshot:()=>workspace.state,state:{session:{actorId:'diagnostic-owner'}},services:{diagnosticsClient:{record:async(kind,ref)=>{calls.push([kind,ref]);return raw;}}}};
  view=await mountReact(vite,Page,{workspace,props:{route:{feature:{params:{kind:'model-runs',recordRef:'exact / ?#'}},query:new URLSearchParams({returnTo:'#/library/create?resume=original'})}}});
  assert.deepEqual(calls,[['model-runs','exact / ?#']]);assert.equal(view.host.querySelectorAll('a[download]').length,1);
  const link=view.host.querySelector('a[download]');assert.equal(link.download,'diagnostic-record.json');assert.deepEqual(JSON.parse(decodeURIComponent(link.getAttribute('href').split(',')[1])),raw);
  assert.equal(view.host.querySelector('img').getAttribute('src'),'/api/media/real-input');assert.match(view.host.textContent,/future-field|native_tool/);
  assert.equal([...view.host.querySelectorAll('a')].find(a=>a.textContent==='返回来源页面').getAttribute('href'),'#/library/create?resume=original');
 }finally{if(view)await view.dispose();await vite.close();env.restore();}
});
test('diagnostic fields retain their meaning, original prose and distinct unknown values',async()=>{
 const env=installDOM(),vite=await createServer();let view;
 try{
  const {default:Reader}=await vite.ssrLoadModule('/src/react-app/shared/RecordView.tsx');
  const value={decided_by:'agent',text:'agent',description:'inbox_demo',usage_source:'not_reported_by_provider',
   result_refs:['life_ctx_demo','cognition_intent:123'],unknown_alpha:'first value',unknown_beta:'second value',
   arguments:JSON.stringify({owner_switch_status:'assessment_required',title:'原始标题'})};
  view=await mountReact(vite,Reader,{props:{value,diagnosticReading:true}});
  const fields=new Map([...view.host.querySelectorAll('dt')].map(dt=>[dt.textContent,dt.nextElementSibling.textContent]));
  assert.equal(fields.get('决定者'),'角色代理');
  assert.equal(fields.get('正文'),'agent');
  assert.equal(fields.get('描述'),'inbox_demo');
  assert.equal(fields.get('用量来源'),'模型服务未提供');
  assert.equal(fields.get('人格切换评估状态'),'需要评估');
  assert.equal(fields.get('扩展字段 1'),'first value');
  assert.equal(fields.get('扩展字段 2'),'second value');
  assert.doesNotMatch(view.host.textContent,/life_ctx_demo|cognition_intent:123|unknown_alpha|unknown_beta/);
 }finally{if(view)await view.dispose();await vite.close();env.restore();}
});
test('a late response is discarded when its owner changes',async()=>{
 const env=installDOM(),vite=await createServer();let view,finish;
 try{
  const {default:Page}=await vite.ssrLoadModule('/src/react-app/pages/DiagnosticRecordPage.tsx'),workspace={subscribe:()=>()=>{},getSnapshot:()=>workspace.state,state:{session:{actorId:'old-owner'}},services:{diagnosticsClient:{record:()=>new Promise(resolve=>finish=resolve)}}};
  view=await mountReact(vite,Page,{workspace,props:{route:{feature:{params:{kind:'model-runs',recordRef:'late'}},query:new URLSearchParams()}}});
  workspace.state.session={actorId:'new-owner'};finish(raw);await view.flush();assert.equal(view.host.querySelector('a[download]'),null);assert.doesNotMatch(view.host.textContent,/native_tool|future-field/);
 }finally{if(view)await view.dispose();await vite.close();env.restore();}
});
