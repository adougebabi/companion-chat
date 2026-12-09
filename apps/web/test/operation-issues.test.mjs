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
test('business feedback only publishes data; the diagnostics link works with zero or more records',async()=>{
 const env=installDOM(),vite=await createServer();let view;
 try{
  const store=await vite.ssrLoadModule('/src/approved-ui/operation-issue-store.mjs'),{default:Entry}=await vite.ssrLoadModule('/src/react-app/shared/OperationIssueEntry.tsx'),{default:useIssue}=await vite.ssrLoadModule('/src/react-app/shared/useOperationIssue.ts');
  store.setOperationIssueOwner('hook-A');const workspace={state:{session:{actorId:'hook-A'}}};
  function Probe({needed}){useIssue({needed,title:'原提交待核对',data:original,identity:'same-original',persist:true});return React.createElement('main');}
  view=await mountReact(vite,Probe,{workspace,props:{needed:false}});
  await view.update({needed:true});assert.equal(view.host.querySelector('[data-technical-entry]'),null);
  assert.deepEqual(store.operationIssues('hook-A')[0].data,original);
  await act(()=>{store.setOperationIssueOwner('hook-B');workspace.state.session={actorId:'hook-B'};});
  await view.update({needed:true});assert.equal(store.operationIssues('hook-B').length,0);
  await view.dispose();view=await mountReact(vite,Entry,{workspace});
  assert.equal(view.host.querySelector('a').getAttribute('href'),'#/diag/recovery');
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

test('leaving a source preserves its transient snapshot without pinning an unrelated page',()=>{
 const owner='departing';issue.setOperationIssueOwner(owner);
 for(const [key,returnTo] of [['one','#/settings?section=通知'],['two','#/feed']])issue.publishOperationIssue({owner,key,title:key,data:{key},returnTo});
 issue.pinOperationIssues(owner,'#/settings?section=通知');
 issue.releaseOperationIssue(owner,'one',{unmount:true});issue.releaseOperationIssue(owner,'two',{unmount:true});
 const records=issue.operationIssues(owner);assert.equal(records.length,1);assert.equal(records[0].key,'one');assert.equal(records[0].active,false);
});

for(const [returnTo,record] of [['#/settings',''],['#/settings','missing-record'],['//invalid.example','']])test('diagnostic page does not substitute an unrelated record: '+returnTo+' '+record,async()=>{
 const env=installDOM(),vite=await createServer();let view;
 try{
  const store=await vite.ssrLoadModule('/src/approved-ui/operation-issue-store.mjs'),{default:Page}=await vite.ssrLoadModule('/src/react-app/pages/OperationIssuesPage.tsx');
  store.setOperationIssueOwner('page-owner');store.publishOperationIssue({owner:'page-owner',key:'other',data:{marker:'unrelated'},returnTo:'#/inbox',persist:true});
  const query=new URLSearchParams({returnTo,...(record?{record}:{})});
  view=await mountReact(vite,Page,{workspace:{state:{session:{actorId:'page-owner'}},navigatePath(){}},props:{route:{query}}});
  assert.equal(!!view.host.querySelector('a[download]'),false,'无匹配记录时不能展示其他页面的原件');
  assert.match(view.host.textContent,/选择|未找到|没有/);
 }finally{if(view)await view.dispose();await vite.close();env.restore();}
});

test('explicit diagnostic identity stays selected when newer records arrive and is isolated by Owner',async()=>{
 const env=installDOM(),vite=await createServer();let view;
 try{
  const store=await vite.ssrLoadModule('/src/approved-ui/operation-issue-store.mjs'),{default:Page}=await vite.ssrLoadModule('/src/react-app/pages/OperationIssuesPage.tsx');
  const actor='explicit-owner';store.setOperationIssueOwner(actor);
  const a=store.publishOperationIssue({owner:actor,key:'A',data:{marker:'original-A'},returnTo:'#/c/A/profile',persist:true});
  store.publishOperationIssue({owner:actor,key:'B',data:{marker:'later-B'},returnTo:'#/inbox',persist:true});
  const query=new URLSearchParams({returnTo:'#/c/A/profile',record:a}),workspace={state:{session:{actorId:actor}},navigatePath(){}};
  view=await mountReact(vite,Page,{workspace,props:{route:{query}}});
  const selected=()=>JSON.parse(decodeURIComponent(view.host.querySelector('a[download]').getAttribute('href').split(',')[1]));
  assert.equal(selected().marker,'original-A');
  await act(()=>store.publishOperationIssue({owner:actor,key:'C',data:{marker:'latest-C'},returnTo:'#/settings',persist:true}));
  await view.flush();assert.equal(selected().marker,'original-A');
  await act(()=>{store.setOperationIssueOwner('other-owner');workspace.state.session={actorId:'other-owner'};});
  await view.update({route:{query}});assert.equal(!!view.host.querySelector('a[download]'),false);
 }finally{if(view)await view.dispose();await vite.close();env.restore();}
});

test('source selection preserves query scope, ignores parameter ordering and rejects foreign or resolved context',()=>{
 const actor='query-owner';issue.setOperationIssueOwner(actor);
 const id=issue.publishOperationIssue({owner:actor,key:'unread',data:{original:true},returnTo:'#/inbox?mode=unread&scope=A'});
 assert.equal(issue.operationIssueForSource(actor,'/inbox?scope=A&mode=unread')?.id,id);
 for(const source of ['#/inbox?mode=all&scope=A','https://external.test/inbox?mode=unread&scope=A','//external.test/inbox','/\\external.test/inbox'])assert.equal(issue.operationIssueForSource(actor,source),null);
 assert.equal(issue.operationIssueForSource('another-owner','#/inbox?mode=unread&scope=A'),null);
 issue.pinOperationIssues(actor);issue.releaseOperationIssue(actor,'unread');
 assert.equal(issue.operationIssues(actor)[0].active,false);
 assert.equal(issue.operationIssueForSource(actor,'#/inbox?mode=unread&scope=A'),null);
});

test('each source selects its last observed task even when another source revisits it',()=>{
 const owner='multiple-origins',pending='#/inbox?mode=pending',notices='#/inbox?mode=unread';
 issue.setOperationIssueOwner(owner);
 const observe=(key,returnTo)=>issue.publishOperationIssue({owner,key,data:{task:key},returnTo,persist:true});
 const first=observe('A',pending),second=observe('B',pending);
 assert.equal(observe('A',notices),first);
 assert.equal(issue.operationIssues(owner).length,2);
 assert.equal(issue.operationIssueForSource(owner,pending)?.id,second);
 const a=issue.operationIssueForSource(owner,notices);
 assert.equal(a?.id,first);
 assert.equal(issue.operationIssueReturnTo(a,pending),pending);
 assert.equal(issue.operationIssueReturnTo(a,'#/feed'),notices);
 issue.dismissOperationIssue(owner,second);
 assert.equal(issue.operationIssueForSource(owner,pending)?.id,first);
 issue.dismissOperationIssue(owner,first);
 assert.equal(issue.operationIssueForSource(owner,notices),null);
});
