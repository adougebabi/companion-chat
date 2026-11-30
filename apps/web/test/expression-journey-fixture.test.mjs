import test from 'node:test';
import assert from 'node:assert/strict';
import {expressionLearningFixture} from './fixtures/expression-learning-fixture.mjs';
function setup(){const fixture=expressionLearningFixture({owner:'owner',fid:'role',date:'2026-11-28T00:00:00Z'});return async(part='',method='GET',body={})=>{let response;const url=new URL('/api/fluctlights/role/expression-learning'+part,'http://fixture.test');assert.equal(await fixture.handler({path:url.pathname,method,body,url,res:{},json:(_res,value,status=200)=>response={status,value}}),true);return response;};}
test('expression mock keeps admission identity and reviews separate from extraction',async()=>{
 const request=setup();assert.deepEqual((await request('/extractions/by-key?key=unknown')).value,{status:'not_found',no_effect:false});
 assert.equal((await request('/settings','PUT',{learningEnabled:true,useEnabled:false,idempotencyKey:'missing'})).status,400);
 const settings={learningEnabled:true,useEnabled:false,expectedRevision:0,idempotencyKey:'settings'};assert.equal((await request('/settings','PUT',settings)).value.revision,1);
 assert.equal((await request('/settings','PUT',{...settings,idempotencyKey:'stale'})).status,409);
 const extraction={sourceMessageId:'shared-fixture-message',idempotencyKey:'extract'};const receipt=await request('/extractions','POST',extraction);
 assert.equal((await request('/extractions','POST',extraction)).value._replay,true);assert.equal((await request('/extractions','POST',{...extraction,sourceMessageId:'other'})).status,409);
 assert.deepEqual((await request('/extractions/by-key?key=extract')).value,{status:'completed',no_effect:false,result:receipt.value});
 const state=(await request()).value;assert.equal(state.items.length,1);assert.equal(state.items[0].status,'pending');assert.equal(state.settings.use_enabled,false);
 const part='/candidates/'+state.items[0].id;assert.equal((await request(part+'/disable','POST',{expectedRevision:1,reason:'尚未启用不能停用',idempotencyKey:'disable'})).status,409);
 assert.equal((await request(part+'/enable','POST',{expectedRevision:1,reason:'只在明确分享时参考',triggerText:'分享',idempotencyKey:'enable'})).value.status,'enabled');
 assert.equal((await request(part+'/revoke','POST',{expectedRevision:1,reason:'过期版本',idempotencyKey:'old'})).status,409);
 assert.equal((await request(part+'/revoke','POST',{expectedRevision:2,reason:'保留历史并停止参考',idempotencyKey:'revoke'})).value.status,'revoked');
 assert.equal((await request(part+'/enable','POST',{expectedRevision:3,reason:'不能重新启用已撤销候选',triggerText:'分享',idempotencyKey:'again'})).status,409);assert.equal((await request()).value.items[0].reviews.length,2);
});
