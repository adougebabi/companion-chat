import test from 'node:test';
import assert from 'node:assert/strict';
import * as issue from '../src/approved-ui/operation-issue-store.mjs';
import {diagnosticRecordExport} from '../src/approved-ui/diagnostic-record-export.mjs';
import {diagnosticObjectKinds,readDiagnosticObject} from '../src/approved-ui/diagnostic-object-read.mjs';
import {createServer} from './support/module-server.mjs';
import {installDOM,mountReact,React,act} from './helpers/react-dom.mjs';

const original=JSON.parse('{"unknown":{"constructor":"原样保留","__proto__":{"kept":true}},"values":[false,0,null,"<&\\\"单引号\u0027中文"],"messages":[{"type":"image_url","image_url":{"url":"/api/media/exact-image"}}],"tool_calls":[{"id":"call-original","function":{"name":"original_tool","arguments":"{\\\"value\\\":0}"}}]}');
test('problem snapshots are detached, account scoped, and cannot be recreated by an old account',()=>{
 issue.setOperationIssueOwner('snapshot-A');const copy=structuredClone(original);
 issue.publishOperationIssue({owner:'snapshot-A',key:'original',data:copy,title:'原提交未知',persist:true,returnTo:'#/library/create'});
 copy.values[0]='changed';assert.deepEqual(issue.operationIssues('snapshot-A')[0].data,original);
 issue.releaseOperationIssue('snapshot-A','original',{unmount:true});assert.equal(issue.operationIssues('snapshot-A').length,1);
 issue.pinOperationIssues('snapshot-A');issue.releaseOperationIssue('snapshot-A','original');assert.equal(issue.operationIssues('snapshot-A')[0].active,false);
 const [snapshot]=issue.operationIssues('snapshot-A');issue.dismissOperationIssue('snapshot-A',snapshot.id);assert.equal(issue.operationIssues('snapshot-A').length,0);
 issue.setOperationIssueOwner('snapshot-B');assert.equal(issue.operationIssues('snapshot-A').length,0);
 assert.equal(issue.publishOperationIssue({owner:'snapshot-A',key:'late-response',data:original}),null);
 assert.equal(issue.operationIssues('snapshot-B').length,0);
});
test('selected record export preserves unknown fields, native tools, real images and JSON scalar values',()=>{
 const result=diagnosticRecordExport(original);assert.equal(result.filename,'diagnostic-record.json');
 assert.deepEqual(JSON.parse(decodeURIComponent(result.href.slice(result.href.indexOf(',')+1))),original);
 assert.equal(Object.hasOwn(original.unknown,'__proto__'),true);
});
for(const adapter of diagnosticObjectKinds)test('diagnostic lookup is explicitly read only: '+adapter[0],async()=>{
 const [kind,,service,method,scoped,identified,options={}]=adapter,calls=[];
 const clients={[service]:{[method]:async(...args)=>{calls.push(args);return original;}}};
 const value=await readDiagnosticObject(clients,kind,{fid:'role-original',ref:'record-original',cursor:'cursor-original',revision:'7'});
 assert.equal(value,original);
 const expected=[...(scoped?['role-original']:[]),...(identified?['record-original']:[])];
 if(options.variant)expected.push(options.variant);if(options.revision)expected.push(7);if(options.page)expected.push('cursor-original');if(options.pageOptions)expected.push({cursor:'cursor-original'});
 assert.deepEqual(calls,[expected]);
});
test('lookup rejects missing scope, invalid revision and unknown adapters before a service call',async()=>{
 await assert.rejects(readDiagnosticObject({},'memory',{ref:'record'}),/所属.*角色/);
 await assert.rejects(readDiagnosticObject({},'memory-sources',{fid:'role',ref:'record',revision:'-1'}),/实际修订序号/);
 await assert.rejects(readDiagnosticObject({},'delete',{fid:'role',ref:'record'}),/未支持/);
});
test('one shell action appears only for an active problem; inspection pins context without a business call',async()=>{
 const env=installDOM(),vite=await createServer();let view;
 try{
  const store=await vite.ssrLoadModule('/src/approved-ui/operation-issue-store.mjs'),{default:Entry}=await vite.ssrLoadModule('/src/react-app/shared/OperationIssueEntry.tsx'),{default:useIssue}=await vite.ssrLoadModule('/src/react-app/shared/useOperationIssue.ts');
  store.setOperationIssueOwner('hook-A');const navigations=[],workspace={state:{session:{actorId:'hook-A'}},navigatePath:path=>navigations.push(path)};
  function Probe({needed}){useIssue({needed,title:'原提交待核对',data:original,identity:'same-original',persist:true});return React.createElement(Entry);}
  view=await mountReact(vite,Probe,{workspace,props:{needed:false}});assert.equal(view.host.querySelector('[data-technical-entry]'),null);
  await view.update({needed:true});assert.equal(view.host.querySelectorAll('[data-technical-entry]').length,1);
  await view.click(view.host.querySelector('button'));assert.match(navigations[0],/^\/diag\/recovery\?returnTo=/);assert.deepEqual(store.operationIssues('hook-A')[0].data,original);
  await view.update({needed:false});assert.equal(view.host.querySelector('[data-technical-entry]'),null);assert.equal(store.operationIssues('hook-A')[0].active,false);
  await act(()=>{store.setOperationIssueOwner('hook-B');workspace.state.session={actorId:'hook-B'};});await view.update({needed:true});assert.equal(store.operationIssues('hook-B').length,0);assert.equal(view.host.querySelector('[data-technical-entry]'),null);
 }finally{if(view)await view.dispose();await vite.close();env.restore();}
});
test('legacy readers publish the complete error to the same owner snapshot without a local raw outlet',async()=>{
 const env=installDOM(),vite=await createServer();let panel;
 try{
  const snapshots=await vite.ssrLoadModule('/src/approved-ui/operation-issue-store.mjs'),domain=await vite.ssrLoadModule('/src/v3/proto/store.js'),{mountCursorRecords}=await vite.ssrLoadModule('/src/v3/proto/components/cursor-records.js');
  domain.replaceSnapshot({...domain.get(),session:{actorId:'legacy-problem-owner'}});snapshots.setOperationIssueOwner('legacy-problem-owner');
  const host=document.body.appendChild(document.createElement('div')),error=Object.assign(Error('完整原始错误 <&>'),{code:'fixture_read_failed',details:{unchanged:[null,false,0]}});
  panel=mountCursorRecords(host,{read:async()=>{throw error;},render:()=>'',label:'来源记录'});await new Promise(resolve=>setImmediate(resolve));
  assert.equal(host.querySelector('a[download],pre'),null);const [problem]=snapshots.operationIssues('legacy-problem-owner');assert.equal(problem.data.message,error.message);assert.equal(problem.data.stack,error.stack);assert.deepEqual(problem.data.details,error.details);
 }finally{panel?.dispose();await vite.close();env.restore();}
});
