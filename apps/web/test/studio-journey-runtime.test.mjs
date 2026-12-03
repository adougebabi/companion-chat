import test from 'node:test';
import assert from 'node:assert/strict';
import {worldFixture} from './fixtures/world-fixture.mjs';
import {peopleFixture} from './fixtures/people-fixture.mjs';
import {profileFixture} from './fixtures/profile-fixture.mjs';
import {mediaFixture} from './fixtures/media-fixture.mjs';
import {wardrobeWorldFixture} from './fixtures/wardrobe-world-fixture.mjs';
import {studioJourneyRuntime} from './fixtures/studio-journey-runtime.mjs';
function setup(){
 const fid='A',owner='owner',date='2026-11-28T00:00:00Z',world=worldFixture({owner}),profile=profileFixture({owner}),people=peopleFixture({owner,baseDetail:id=>profile.state(id).detail,worldState:id=>world.state(id)}),media=mediaFixture({owner,defaultFid:fid}),wardrobe=wardrobeWorldFixture({owner,fid,date,journeys:true}),publications=new Map();people.state(fid);
 const runtime=studioJourneyRuntime({owner,date,world,people,profile,media,wardrobe,readPublication:(id,version)=>publications.get(id+':'+version)});
 const apply=(publication,extra={})=>{const preview=runtime(publication,{fluctlightId:fid,resourceVersion:publication.version},true);assert.ok(!preview.error,JSON.stringify(preview));const p=preview.value;return runtime(publication,{fluctlightId:fid,resourceVersion:publication.version,reason:'明确采用发布定义',expectedInstanceRevision:p.instance_revision,expectedRuntimeRevision:p.runtime_revision,...p.world_id?{worldId:p.world_id,expectedWorldRevision:p.world_binding_revision}:{},...p.profile_id?{profileId:p.profile_id,expectedWardrobeRevision:p.wardrobe_revision}:{},choices:p.diff.map(row=>({field:row.field,decision:'override'})),...extra});};
 return {fid,world,people,profile,media,wardrobe,publications,runtime,apply};
}
const publication=(kind,body)=>({id:'source-'+kind,kind,name:'发布的'+kind,version:'published:1',body});
test('Studio mock writes the same world catalogue and rejects stale baselines before side effects',()=>{
 const t=setup(),initial=structuredClone(t.world.state(t.fid)),inventory=structuredClone(t.wardrobe.state());
 for(const [kind,body]of [['place',{description:'有河水的地点',atmosphere:'安静'}],['item',{description:'木质书签',item_kind:'object'}],['npc',{role:'修书师',background:'喜欢旧书'}],['event_template',{description:'树叶轻轻落下',event_type:'environment'}]]){
  const source=publication(kind,body),preview=t.runtime(source,{fluctlightId:t.fid},true).value;
  assert.deepEqual(t.world.state(t.fid),initial);assert.equal(t.runtime(source,{fluctlightId:t.fid,expectedInstanceRevision:preview.instance_revision+1,expectedRuntimeRevision:0},false).error.code,'revision_conflict');
  const result=t.apply(source);assert.ok(!result.error,JSON.stringify(result));const collection=t.world.state(t.fid)[{place:'places',item:'items',npc:'npcs',event_template:'templates'}[kind]];
  const row=collection.find(row=>row.id===result.value.id);assert.equal(row.source_resource_id,source.id);assert.equal(row.source_version,source.version);assert.equal(row.world_id,initial.binding.world_id);
  if(kind==='place')assert.ok(t.world.state(t.fid).definitions.has(row.id));if(kind==='npc')assert.ok(t.people.state(t.fid).records.has(row.id));
  if(kind==='event_template')assert.equal(row.enabled,false);Object.assign(initial,structuredClone(t.world.state(t.fid)));
 }
 assert.deepEqual(t.wardrobe.state(),inventory);assert.deepEqual(t.world.state(t.fid).binding,initial.binding);
});
test('Studio foundation, visual reference and outfit retain their separate business effects',()=>{
 const t=setup(),d=t.profile.state(t.fid).detail,original=structuredClone(d),visual=structuredClone(t.media.state(t.fid).visual),worn=structuredClone(t.wardrobe.state().worn_items);
 const proposal=t.apply(publication('persona_fragment',{schema:'persona-fragment.v1',changes:{identity:{interests:['阅读']}}}));assert.equal(proposal.value.status,'proposed');assert.equal(proposal.value.applied,false);assert.deepEqual(d,original);assert.deepEqual(t.profile.state(t.fid).foundations[0].changes,{identity:{interests:['阅读']}});
 const brief=t.apply(publication('visual_style',{appearance:'深棕短发',constraints:'保持自然五官'}));assert.equal(brief.value.target_kind,'visual_brief');assert.equal(t.media.state(t.fid).brief.brief.appearance,'深棕短发');assert.deepEqual(t.media.state(t.fid).visual,visual);
 const item=publication('item',{item_kind:'wearable',slot:'top',category:'long_sleeve_top'});t.publications.set(item.id+':'+item.version,item);
 const outfit=publication('outfit',{description:'轻松阅读时穿着',members:[{resource_id:item.id,resource_version:item.version}]}),p=t.runtime(outfit,{fluctlightId:t.fid},true).value;assert.ok(p.members[0].candidates.some(row=>row.id==='clothing-0'));
 const saved=t.apply(outfit,{memberItems:[{resourceId:item.id,resourceVersion:item.version,itemId:'clothing-0'}]});assert.ok(!saved.error,JSON.stringify(saved));assert.deepEqual(t.wardrobe.state().outfits[0].itemIds,['clothing-0']);assert.deepEqual(t.wardrobe.state().worn_items,worn);assert.deepEqual(d,original);
});
