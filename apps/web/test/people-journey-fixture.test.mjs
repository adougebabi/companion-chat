import test from 'node:test';
import assert from 'node:assert/strict';
import {peopleFixture} from './fixtures/people-fixture.mjs';
test('relationship fixture rejects stale writes and restores fields as a new revision within the same profile',async()=>{
 const fixture=peopleFixture({owner:'owner',journeys:true});
 const request=async(part,method='GET',body={})=>{let response;const url=new URL('/api/fluctlights/role/'+part,'http://fixture.test');assert.equal(await fixture.handler({path:url.pathname,method,body,url,res:{},json:(_res,value,status=200)=>response={status,value}}),true);return response;};
 const initial=(await request('actor-context/owner')).value.relationships,original=initial.find(row=>row.id==='role-owner-relation'),other=initial.find(row=>row.id==='role-owner-focused');
 const body={profileId:original.profile_id,expectedRevision:2,summary:'更新当前关系',role:{label:'朋友'},metrics:{...original.metrics,intimacy:.65},evidenceRefs:['message:shared-fixture-message'],reason:'说明当前交流边界'};
 assert.equal((await request('relationships/owner','PUT',{...body,expectedRevision:1})).status,409);
 assert.equal((await request('relationships/owner','PUT',{...body,metrics:{trust:2}})).status,400);
 assert.equal((await request('relationships/owner','PUT',body)).value.revision,3);
 assert.equal((await request('relationships/owner','PUT',body)).status,409);
 const restore={profileId:original.profile_id,targetActorId:'owner',expectedRevision:3,targetRevision:2,evidenceRefs:['message:shared-fixture-message']};
 assert.equal((await request('relationships/rollback','POST',restore)).value.revision,4);
 const final=(await request('actor-context/owner')).value,row=final.relationships.find(r=>r.id===original.id);
 assert.equal(row.summary,original.summary);assert.deepEqual(row.metrics,original.metrics);assert.equal(row.revision,4);assert.deepEqual(final.relationships.find(r=>r.id===other.id),other);assert.equal(final.relationship_history.filter(r=>r.relationship_id===original.id).length,3);
});
