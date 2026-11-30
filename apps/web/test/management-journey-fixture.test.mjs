import test from 'node:test';
import assert from 'node:assert/strict';
import {managementFixture} from './fixtures/management-fixture.mjs';
function setup(){
 const fixture=managementFixture({owner:'owner',fid:'role',date:'2026-11-28T00:00:00Z',journeys:true});
 return async(path,method='GET',body={})=>{let response;const url=new URL(path,'http://fixture.test');assert.equal(await fixture.handler({path:url.pathname,method,body,url,res:{},json:(_res,value,status=200)=>{response={status,value:structuredClone(value)};}}),true);return response;};
}
test('journey configuration rejects incomplete or stale CAS before mutation and replays the exact accepted command',async()=>{
 const request=setup(),path='/api/settings',body={idempotencyKey:'original',values:{'product.notifications':{messages:false,goals:false,media:false}}};
 for(const expectedVersions of [undefined,{}, {'product.notifications':1.5},{'plugins.domains':1}])assert.equal((await request(path,'PUT',{...body,expectedVersions})).status,422);
 assert.equal((await request(path,'PUT',{...body,expectedVersions:{'product.notifications':0}})).status,409);
 assert.equal((await request('/api/configuration-catalog')).value.versions['product.notifications'],1);
 const accepted=await request(path,'PUT',{...body,expectedVersions:{'product.notifications':1}});assert.equal(accepted.status,200);assert.equal(accepted.value.applied_versions['product.notifications'],2);
 assert.deepEqual(await request(path,'PUT',{...body,expectedVersions:{'product.notifications':1}}),accepted);
 assert.equal((await request(path,'PUT',{...body,values:{'product.notifications':{messages:true}},expectedVersions:{'product.notifications':2}})).status,409);
 assert.equal((await request('/api/configuration-catalog')).value.versions['product.notifications'],2);
});
test('cancelling an unaccepted configuration key prevents admission while applied commands recover without another write',async()=>{
 const request=setup();assert.equal((await request('/api/configuration-commands/by-key?key=cancel-me')).status,404);
 assert.equal((await request('/api/configuration-commands/cancel-unaccepted','POST',{key:'cancel-me'})).value.status,'cancelled');
 assert.equal((await request('/api/configuration-commands/recover','POST',{key:'cancel-me'})).value.status,'cancelled');
 const body={idempotencyKey:'cancel-me',values:{'product.notifications':{messages:false}},expectedVersions:{'product.notifications':1}};
 assert.equal((await request('/api/settings','PUT',body)).status,409);
 const result=await request('/api/settings','PUT',{...body,idempotencyKey:'apply-me'});
 assert.deepEqual((await request('/api/configuration-commands/recover','POST',{key:'apply-me'})).value,result.value);
 assert.equal((await request('/api/configuration-commands/cancel-unaccepted','POST',{key:'apply-me'})).value.status,'applied');
 assert.equal((await request('/api/configuration-catalog')).value.versions['product.notifications'],2);
});
