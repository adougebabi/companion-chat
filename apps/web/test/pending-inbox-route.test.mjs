import test from 'node:test';
import assert from 'node:assert/strict';
import {approvedRoute} from '../src/approved-ui/routing.mjs';
import {featureRouteInventory} from '../src/approved-ui/feature-routes.mjs';
import {inboxViewFromHash,inboxViewPath,pendingInboxPath,inboxSourcePath} from '../src/approved-ui/inbox-location.mjs';
import {nativePending} from './support/native-pending.mjs';
import {act} from './helpers/react-dom.mjs';

test('the retired pending route canonicalizes to the native pending tab without a second loader',()=>{
 for(const role of ['','fluctlight A/中文']){
  const query=new URLSearchParams({charId:role,returnTo:'#/diag?view=tasks',filter:'kept & exact'}),route=approvedRoute('#/diag/pending?'+query);
  assert.equal(route.page,'通知与待处理');assert.equal(route.path,'/inbox');assert.equal(route.feature,undefined);
  const target=approvedRoute(route.redirectHash);
  assert.equal(target.redirectHash,undefined);assert.equal(target.query.get('mode'),'pending');assert.equal(target.query.get('charId'),role);
  assert.equal(target.query.get('returnTo'),'#/diag?view=tasks');assert.equal(target.query.get('filter'),'kept & exact');assert.equal(target.fid,null,'a pending role filter does not select the active chat role');
 }
 assert.equal(featureRouteInventory.some(row=>row.path==='/diag/pending'),false);
 assert.equal(approvedRoute('#/diag/pending?legacy=1').removed,true);
});

test('inbox location fields are explicit, keep an empty all-role range, and never mutate source query data',()=>{
 assert.deepEqual(inboxViewFromHash('#/diag/pending'),{mode:'pending',fid:''});
 assert.deepEqual(inboxViewFromHash('#/inbox?mode=pending'),{mode:'pending',fid:''});
 assert.deepEqual(inboxViewFromHash('#/inbox'),{});
 assert.deepEqual(inboxViewFromHash('#/inbox?mode=unknown&charId=A'),{fid:'A'});
 assert.deepEqual(inboxViewFromHash('#/elsewhere?mode=pending&charId=A'),{});
 const query=new URLSearchParams({mode:'unread',charId:'old',returnTo:'#/diag',other:'原值 & keep'}),before=query.toString();
 const path=inboxViewPath({mode:'pending',fid:''},query);
 assert.equal(query.toString(),before);assert.equal(new URL(path,'http://fixture.test').searchParams.get('charId'),'');
 const target=inboxSourcePath('#/c/A/governance/capability/one?from=record&returnTo=old','#'+pendingInboxPath('A'));
 const params=new URL(target,'http://fixture.test').searchParams;
 assert.equal(params.get('from'),'record');assert.deepEqual(params.getAll('returnTo'),['#/inbox?mode=pending&charId=A']);
 assert.equal(inboxSourcePath('https://outside.invalid/record'),'');assert.equal(inboxSourcePath('//outside.invalid'),'');
});

const emptyGroups=()=>['capability','persona_proposal','studio_apply','failed_task','owner_request'].map(kind=>({kind,status:'ok',count:0,items:[]}));
test('the first native read uses the URL role, overriding an old preference, and user controls can leave the pending tab',async t=>{
 const {host,view,w,calls}=await nativePending(t,{groups:emptyGroups(),hash:'#/diag/pending?charId=A',preferences:{mode:'unread',fid:'saved-other'},characters:{A:{id:'A',name:'林青'},B:{id:'B',name:'季川'}}});
 assert.equal(host.querySelector('.replica-inbox-layout').dataset.mode,'pending');assert.equal(host.querySelector('.replica-notice-panel'),null);
 assert.equal(calls.find(row=>row[0]==='pending')[1],'A');assert.equal(calls.find(row=>row[0]==='notifications')[3],'A');
 await view.click(host.querySelector('[aria-label="通知角色范围"]'));await view.click([...document.querySelectorAll('[role=option]')].find(node=>node.textContent==='季川'));
 assert.equal(new URL(location.hash.slice(1),'http://fixture.test').searchParams.get('charId'),'B');
 assert.ok(calls.some(row=>row[0]==='pending'&&row[1]==='B'));assert.equal(w.state.selectedId,'');
 const all=[...host.querySelectorAll('[role=tab]')].find(node=>node.textContent.startsWith('全部通知'));
 await act(async()=>all.dispatchEvent(new window.MouseEvent('mousedown',{bubbles:true,button:0})));await view.flush();
 assert.equal(all.getAttribute('aria-selected'),'true');assert.ok(host.querySelector('.replica-notice-panel'));
 const url=new URL(location.hash.slice(1),'http://fixture.test');assert.equal(url.pathname,'/inbox');assert.equal(url.searchParams.get('mode'),null);
});

test('an all-role pending bookmark cannot silently retain the previous Owner display filter',async t=>{
 const {host,calls}=await nativePending(t,{groups:emptyGroups(),hash:'#/inbox?mode=pending',preferences:{mode:'all',fid:'saved-other'}});
 assert.equal(host.querySelector('.replica-inbox-layout').dataset.mode,'pending');assert.equal(calls.find(row=>row[0]==='pending')[1],'');
 assert.equal(calls.some(row=>row[0]==='pending'&&row[1]==='saved-other'),false);
});
