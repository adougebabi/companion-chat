import test from 'node:test';
import assert from 'node:assert/strict';
import {wardrobeWorldFixture} from './fixtures/wardrobe-world-fixture.mjs';
import {mediaFixture} from './fixtures/media-fixture.mjs';
function setup(){
 const wardrobe=wardrobeWorldFixture({fid:'role',owner:'owner',date:'2026-11-28T00:00:00Z',journeys:true});
 const media=mediaFixture({defaultFid:'role',owner:'owner',externalInventory:true,readInventoryItem:(fid,id)=>fid==='role'?wardrobe.state().items.find(row=>row.id===id):null});
 const request=async(path,method='GET',body={})=>{let response;const args={path,method,body,url:new URL(path,'http://fixture.test'),res:{},json:(_res,value,status=200)=>{response={status,value:structuredClone(value)};}};assert.ok(await media.handler(args)||await wardrobe(args));return response;};
 return {wardrobe,request};
}
test('single wear and remove retain separate original requests, real worn state and stable terminal revisions',async()=>{
 const {wardrobe,request}=setup(),body={itemId:'clothing-8',slot:'outer',expectedRevision:3,reason:'试穿外套',idempotencyKey:'wear'};
 const accepted=await request('/api/fluctlights/role/wardrobe/wear','POST',body),id=accepted.value.request.id;assert.equal(accepted.value.request.status,'pending');
 for(let count=0;count<3;count++)await request('/api/owner-requests/'+id);
 assert.ok(wardrobe.state().worn_items.some(row=>row.id==='clothing-8'));assert.ok(wardrobe.state().items.find(row=>row.id==='clothing-8').worn);assert.equal(wardrobe.state().revision,4);
 for(let count=0;count<3;count++)assert.equal((await request('/api/owner-requests/'+id)).value.status,'completed');assert.equal(wardrobe.state().revision,4);
 assert.deepEqual(await request('/api/fluctlights/role/wardrobe/wear','POST',body),accepted);
 assert.equal((await request('/api/fluctlights/role/wardrobe/wear','POST',{...body,reason:'同身份改写'})).status,409);
 assert.equal((await request('/api/fluctlights/role/inventory/requests','POST',{kind:'remove',slots:['outer'],expectedRevision:3,idempotencyKey:'old',reason:'过期'})).status,409);
 const remove=await request('/api/fluctlights/role/inventory/requests','POST',{kind:'remove',slots:['outer'],expectedRevision:4,idempotencyKey:'remove',reason:'脱下外套'});
 assert.notEqual(remove.value.request.id,id);for(let count=0;count<3;count++)await request('/api/owner-requests/'+remove.value.request.id);
 assert.equal(wardrobe.state().items.find(row=>row.id==='clothing-8').worn,null);assert.equal(wardrobe.state().revision,5);assert.equal((await request('/api/owner-requests/'+id)).value.status,'completed');assert.equal((await request('/api/fluctlights/role/inventory/wearing-history')).value.items.length,2);
});
test('registered item history preserves before/after facts and photos use the exact item version without changing wearing',async()=>{
 const {wardrobe,request}=setup(),original=structuredClone(wardrobe.state().items[0]),item={itemKind:'wearable',category:original.category,slot:original.slot,clothingType:original.clothing_type,seasons:original.seasons,ownership:'owned',availability:'available',description:'修正的上衣'};
 const edit={item,reason:'核对登记',expectedRevision:3,expectedItemRevision:1,idempotencyKey:'edit'};
 assert.equal((await request('/api/fluctlights/role/inventory/items/clothing-0','PUT',{...edit,expectedItemRevision:undefined})).status,409);
 assert.equal((await request('/api/fluctlights/role/inventory/items/clothing-0','PUT',edit)).value.item.revision,2);
 const history=(await request('/api/fluctlights/role/inventory/items/clothing-0/history')).value.items[0];assert.equal(history.before_value.description,original.description);assert.equal(history.after_value.description,'修正的上衣');assert.equal(history.owner_audit.reason,'核对登记');
 const before=structuredClone(wardrobe.state()),photo={prompt:'上衣参考图',reason:'只生成画面',expectedItemRevision:1,idempotencyKey:'photo'};
 assert.equal((await request('/api/fluctlights/role/wardrobe/items/clothing-0/photos','POST',photo)).status,409);
 const accepted=await request('/api/fluctlights/role/wardrobe/items/clothing-0/photos','POST',{...photo,expectedItemRevision:2});assert.equal(accepted.value.request.kind,'item_photo');let result;
 for(let count=0;count<3;count++)result=await request('/api/fluctlights/role/media-generations/'+accepted.value.request.id);
 assert.equal(result.value.media.status,'completed');assert.equal(result.value.asset.readable,true);assert.deepEqual(wardrobe.state(),before);
});
