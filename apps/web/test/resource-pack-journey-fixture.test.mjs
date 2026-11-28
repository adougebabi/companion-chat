import test from 'node:test';
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {studioFixture} from './fixtures/studio-fixture.mjs';
import {resourcePackJourneyFixture,resourcePackChecksum} from './fixtures/resource-pack-journey-fixture.mjs';
test('public pack checksums preserve the Go JSON ordering and escaping contract',()=>{
 const expected=String.raw`{"10":"\u003c\u0026\u003e","2":0,"name":"公开"}`;
 assert.equal(resourcePackChecksum({name:'公开','2':0,'10':'<&>'}),createHash('sha256').update(expected).digest('hex'));
 assert.equal(resourcePackChecksum({b:false,a:{y:0,x:null}}),resourcePackChecksum({a:{x:null,y:0},b:false}));
});
test('pack import creates independent mapped drafts and group adoption preserves current memberships and settings',()=>{
 const studio=studioFixture({owner:'owner',fid:'A',journeys:true}),groups=[{id:'original',name:'原分组',actor_ids:['A']}],configuration={effective_values:{'product.notifications':{messages:false,goals:true,media:false}}},fixture=resourcePackJourneyFixture({owner:'owner',date:'2026-11-28T00:00:00Z',studio:()=>studio,groups:()=>groups,configuration:()=>configuration});
 const request=(path,method='GET',body={})=>{let response;const url=new URL(path,'http://fixture.test');assert.equal(fixture.handler({path:url.pathname,method,body,url,res:{},json:(_res,value,status=200)=>response={status,value:structuredClone(value)}}),true);return response;};
 const exported=request('/api/studio/packs/export').value;assert.equal(exported.pack.schema,'fluctlight-resource-pack.v1');assert.ok(exported.complete);assert.ok(exported.pack.resources.some(row=>row.source==='published'));assert.equal(fixture.validate({...exported.pack,checksum:'bad'}).status,422);
 const original=structuredClone([...studio.resources]),settings=structuredClone(configuration),body={pack:exported.pack,expectedDigest:exported.validation.digest,reason:'导入独立设定，不自动应用',idempotencyKey:'import'};const imported=request('/api/studio/packs','POST',body);assert.equal(imported.status,200);assert.equal(imported.value.life_write,false);assert.equal(imported.value.published,false);const count=studio.resources.size;
 assert.deepEqual(request('/api/studio/packs','POST',body),imported);assert.equal(studio.resources.size,count);assert.equal(request('/api/studio/packs','POST',{...body,reason:'替换原输入'}).status,409);
 const pack=request('/api/studio/packs/'+imported.value.pack_id).value;for(const row of pack.resource_versions){const current=studio.resources.get(row.resource_id);assert.equal(current.status,'draft');assert.equal(current.published_version,null);assert.ok(!original.some(([id])=>id===current.id));}
 const outfit=pack.resource_versions.find(row=>row.kind==='outfit'),member=studio.resources.get(outfit.resource_id).body.members[0];assert.ok(pack.resource_versions.some(row=>row.resource_id===member.resource_id));assert.equal(member.resource_version,'1');
 for(const [id,value]of original)assert.deepEqual(studio.resources.get(id),value);
 const group=request('/api/studio/packs/'+pack.id+'/groups/0/adopt','POST',{name:'包建议的新分组',expectedRevision:1,reason:'只采用名称建议',idempotencyKey:'group'}).value;assert.equal(group.members_moved,false);assert.equal(group.pack_revision,2);assert.equal(groups.length,2);assert.deepEqual(groups[0].actor_ids,['A']);assert.deepEqual(groups[1].actor_ids,[]);assert.deepEqual(configuration,settings);
});
