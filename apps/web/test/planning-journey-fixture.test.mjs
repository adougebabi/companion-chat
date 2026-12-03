import test from 'node:test';
import assert from 'node:assert/strict';
import {goalPlanningFixture} from './fixtures/goal-planning-fixture.mjs';
import {goalsFixture} from './fixtures/goals-fixture.mjs';
function setup(){
 const planning=goalPlanningFixture({autoRuns:true}),goals=goalsFixture({goals:[],owner:'owner',scenario:'normal',date:'2026-11-28T00:00:00Z',externalGoals:fid=>planning.state(fid).goals,externalHistory:planning.history,onChanged:fid=>{planning.state(fid).revision++;}});
 const request=async(path,method='GET',body={})=>{let response;const args={path,method,body,url:new URL(path,'http://fixture.test'),res:{},json:(_res,value,status=200)=>{response={status,value:structuredClone(value)};}};assert.ok(await planning.handle(args)||await goals(args));return response;};
 return {planning,request};
}
test('accepted planning advances the original run without changing the goal set or creating a second run',async()=>{
 const {request}=setup(),root='/api/fluctlights/role',before=(await request(root+'/goal-set')).value,body={idempotencyKey:'original-plan'};
 const receipt=await request(root+'/goal-planning','POST',body);assert.equal(receipt.value.idempotency_key,body.idempotencyKey);
 for(let count=0;count<3;count++)await request(root+'/goal-planning');
 const completed=(await request(root+'/goal-planning')).value;assert.equal(completed.length,1);assert.equal(completed[0].status,'succeeded');assert.equal(completed[0].result.decision,'no_change');
 assert.deepEqual(await request(root+'/goal-planning','POST',body),receipt);assert.deepEqual((await request(root+'/goal-set')).value,before);
});
test('candidate decisions and reasons are read through the same goal identity and never invent another goal evidence source',async()=>{
 const {request}=setup(),root='/api/fluctlights/role';
 const result=await request(root+'/goal-set','PUT',{expectedVersion:1,expectedFactsRevision:'facts-planning-1',idempotencyKey:'adopt',reason:'明确采纳原候选',changes:[{id:'candidate-one',operation:'resume',expected_revision:1}]});assert.equal(result.value.commit_succeeded,true);
 const detail=(await request(root+'/goals/candidate-one')).value;assert.equal(detail.id,'candidate-one');assert.equal(detail.status,'active');assert.equal(detail.revision,2);
 assert.equal((await request(root+'/goals/candidate-one/history')).value.items[0].reason,'明确采纳原候选');assert.deepEqual((await request(root+'/goals/active-one/evidence')).value.items,[]);
});
