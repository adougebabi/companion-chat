import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from './support/module-server.mjs';
import {installDOM,mountReact,act} from './helpers/react-dom.mjs';

for(const stage of ['proposal','accept'])test('profile '+stage+' failure retains service diagnostics through the operation snapshot and retry',async()=>{
 const env=installDOM(),vite=await createServer();let w,view;
 try{
  const {createWorkspace}=await vite.ssrLoadModule('/src/state/workspace.mjs'),store=await vite.ssrLoadModule('/src/v3/proto/store.js'),{profileSaveCommand}=await vite.ssrLoadModule('/src/approved-ui/profile-fields.mjs'),issues=await vite.ssrLoadModule('/src/approved-ui/operation-issue-store.mjs'),{ActionFeedback}=await vite.ssrLoadModule('/src/react-app/components.tsx');
  w=createWorkspace();store.replaceSnapshot({...store.get(),session:{actorId:'profile-diagnostics-owner'},characters:{A:{id:'A',name:'档案角色'}},ui:{charId:'A'}});issues.setOperationIssueOwner('profile-diagnostics-owner');
  const details={request_id:'server-request-original',correlation_id:'server-correlation-original',trace_id:'server-trace-original',future:{flag:false,count:0,missing:null}},failure=Object.assign(Error('PRIVATE_PROVIDER_FAILURE'),{status:stage==='accept'?422:503,code:'profile_service_rejected',details,transport:{method:'POST',path:'/api/fluctlights/A/foundation-revisions',headers:{'x-request-id':'header-request-original'},identifiers:{}}});
  let fail=true;const calls=[];const client={submitFoundationRevision:async(fid,body)=>{calls.push(['propose',body.idempotencyKey]);if(fail&&stage==='proposal')throw failure;return {id:'original-proposal',fluctlight_id:fid};},acceptFoundationRevision:async(fid,id)=>{calls.push(['accept',id]);if(fail&&stage==='accept')throw failure;return {id,fluctlight_id:fid,revision:2,status:'accepted'};}};
  const command=w.command('角色详情','profile:A',{expectedRevision:1,changes:{identity:{name:'已编辑的名字'}},reason:'修改名字'},profileSaveCommand({client,fid:'A',live:()=>true}),{preAdmissionConflicts:['revision_conflict','foundation_proposal_stale']});
  await assert.rejects(command.completion);view=await mountReact(vite,ActionFeedback,{workspace:w,props:{labels:['角色详情']}});
  const [problem]=issues.operationIssues('profile-diagnostics-owner');assert.ok(problem?.data?.failure,'原异常不能仅降成中文提示');
  let error=problem.data.failure;while(error.cause)error=error.cause;
  assert.equal(error.code,failure.code);assert.equal(error.status,failure.status);assert.deepEqual(error.details,details);assert.equal(error.transport.headers['x-request-id'],'header-request-original');
  assert.equal(problem.data.request_id,undefined,'HTTP追踪号不能冒充异步业务请求ID');assert.match(problem.data.original_input,/expectedRevision/);
  assert.doesNotMatch(view.host.textContent,/PRIVATE_PROVIDER_FAILURE|server-request-original|profile_service_rejected/);
  const key=[...Array(sessionStorage.length)].map((_,i)=>sessionStorage.key(i)).find(key=>key.includes('approved-command:')&&key.includes('profile:A'));assert.ok(key);assert.equal(JSON.parse(sessionStorage.getItem(key)).rejection,undefined,'接受阶段422仍保留原提交身份');
  fail=false;await act(async()=>{await command.run();});await view.flush();assert.equal(command.status,'success');assert.equal(command.failure,null);assert.equal(issues.operationIssues('profile-diagnostics-owner').length,0);assert.equal(calls.filter(row=>row[0]==='propose').at(-1)[1],calls[0][1]);
 }finally{if(view)await view.dispose();w?.dispose();await vite.close();env.restore();}
});

test('failure diagnostics serialize nested causes and report missing server tracking without inventing an ID',async()=>{
 const vite=await createServer();try{
  const {errorRecord}=await vite.ssrLoadModule('/src/v3/domain-presentation.mjs'),{operationFailureFacts}=await vite.ssrLoadModule('/src/approved-ui/operation-failure-facts.mjs');
  const server=Object.assign(Error('received failure'),{code:'foundation_failed',status:503,transport:{method:'POST',path:'/api/fluctlights/A/foundation-revisions',identifiers:{},headers:{}}}),wrapped=Error('中文业务提示',{cause:server}),record=JSON.parse(JSON.stringify(errorRecord(wrapped))),result=operationFailureFacts(record);
  assert.equal(record.cause.code,'foundation_failed');assert.equal(record.cause.message,'received failure');assert.equal(result.hasServerResponse,true);assert.equal(result.hasTracking,false);assert.equal(result.facts.find(row=>row.label==='失败原因').value,'身份设定保存失败');
  const unknownResult=operationFailureFacts({code:'fixture_worker_failed'});
  assert.doesNotMatch(unknownResult.facts.find(row=>row.label==='失败原因').value,/fixture_worker_failed/);
  server.cause=wrapped;assert.doesNotThrow(()=>JSON.stringify(errorRecord(wrapped)));assert.equal(server.cause,wrapped);
 }finally{await vite.close();}
});
