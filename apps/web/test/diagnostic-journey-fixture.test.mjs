import test from 'node:test';
import assert from 'node:assert/strict';
import {diagnosticJourneyFixture} from './fixtures/diagnostic-journey-fixture.mjs';
function setup(scenario='normal'){const fixture=diagnosticJourneyFixture({owner:'owner',fid:'A',date:'2026-11-28T00:00:00Z',scenario});return {fixture,request:async(path,method='GET',body={})=>{let response;const url=new URL(path,'http://fixture.test');assert.equal(fixture.handler({path:url.pathname,method,body,url,res:{},json:(_res,value,status=200)=>response={status,value}}),true);return response;}};}
test('workflow mock keeps original failure and run revision while a restart creates one separate successor',async()=>{
 const {fixture,request}=setup(),path='/api/workflow-controls/platform-workflow-journey',initial=(await request(path)).value;
 const body={sourceRunId:initial.runtime.run_id,expectedRevision:initial.intent.revision,reason:'沿用原输入发起新尝试',idempotencyKey:'restart'};
 assert.equal((await request(path+'/restart','POST',{...body,expectedRevision:1})).status,409);
 const receipt=(await request(path+'/restart','POST',body)).value;assert.ok(receipt.successor_intent_id);assert.equal(receipt.status,'sent');assert.deepEqual((await request(path+'/restart','POST',body)).value,receipt);assert.equal(fixture.tasks.size,2);
 assert.equal((await request(path+'/restart','POST',{...body,reason:'不能替换原理由'})).status,409);assert.equal((await request(path)).value.intent.revision,initial.intent.revision);assert.equal(fixture.tasks.get('platform-task-journey').status,'failed');
 assert.equal((await request(path+'/reset','POST',{...body,idempotencyKey:'reset',historyPoint:'4'})).status,400);
 const running=setup('running'),before=(await running.request(path)).value;await running.request(path+'/pause','POST',{...body,sourceRunId:before.runtime.run_id,expectedRevision:before.intent.revision,idempotencyKey:'pause'});const paused=(await running.request(path)).value;assert.equal(paused.runtime.control_state,'paused');assert.equal(paused.intent.revision,before.intent.revision);assert.equal(paused.runtime.run_id,before.runtime.run_id);assert.ok(paused.allowed_actions.includes('resume'));
});
test('diagnostic clear uses the original creation membership and replays one exact receipt',async()=>{
 const {fixture,request}=setup(),page=(await request('/api/diagnostic-records/events?cursor=')).value;assert.equal(page.items.length,2);assert.ok(page.next_cursor);await request('/fixture/diagnostics/late-event','POST');
 const body={datasets:['events','model-runs'],snapshot:page.snapshot,before:page.as_of,filters:page.filters,confirm:true,reason:'只清理已读快照中的诊断',idempotencyKey:'clear'};
 assert.equal((await request('/api/diagnostic-records/clear','POST',{...body,filters:{q:'不同条件'}})).status,400);
 const result=(await request('/api/diagnostic-records/clear','POST',body)).value;assert.deepEqual(result.counts,{events:3,'model-runs':2});assert.equal(result.cleared,5);assert.equal(fixture.sources.get('events').length,1);assert.match(fixture.sources.get('events')[0].ref,/journey-late/);assert.deepEqual((await request('/api/diagnostic-records/clear','POST',body)).value,result);
 assert.equal((await request('/api/diagnostic-records/clear','POST',{...body,reason:'替换输入'})).status,409);assert.equal(fixture.tasks.size,1);
});
