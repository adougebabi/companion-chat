import test from 'node:test';
import assert from 'node:assert/strict';
import {profileFixture} from './fixtures/profile-fixture.mjs';
import {operationsJourneyFixture} from './fixtures/operations-journey-fixture.mjs';

test('notice read boundaries, pending filters and source decisions use independent shared projections',()=>{
 const profile=profileFixture({owner:'owner'}),fixture=operationsJourneyFixture({owner:'owner',fid:'A',date:'2026-11-28T00:00:00Z',characters:[{id:'A'},{id:'B'}],profile:profile.state,tasks:new Map([['task',{task_id:'task',fluctlight_id:'A',status:'failed'}]])});
 const request=(path,method='GET',body={})=>{let response;const url=new URL(path,'http://fixture.test');assert.equal(fixture.handler({path:url.pathname,method,body,url,res:{},json:(_res,value,status=200)=>response={status,value}}),true);return response;};
 assert.deepEqual(request('/api/notifications/unread-count').value,{count:4,alert_count:3});const page=request('/api/notifications?fluctlightId=A').value;assert.equal(page.items.length,2);assert.equal(request('/api/notifications?fluctlightId=B&cursor='+page.next_cursor).status,409);
 const pending=request('/api/pending?fluctlightId=A&kind=capability').value.groups[0];assert.equal(pending.count,3);assert.equal(pending.items.length,2);assert.ok(pending.items[0].href.includes('/governance/capability/'));
 const before=structuredClone(profile.state('A').capabilities);const read={before:page.as_of,idempotencyKey:'all'};request('/api/notifications/read-all','POST',read);assert.deepEqual(profile.state('A').capabilities,before);assert.equal(fixture.notices.get('notice-second').read_at,page.as_of);assert.equal(fixture.notices.get('notice-late').read_at,null);assert.equal(request('/api/notifications/unread-count').value.count,1);
 profile.state('A').capabilities[0].status='reviewing';assert.equal(request('/api/pending?fluctlightId=A&kind=capability').value.groups[0].count,3);profile.state('A').capabilities[0].status='accepted';assert.equal(request('/api/pending?fluctlightId=A&kind=capability').value.groups[0].count,2);assert.equal(request('/api/pending?fluctlightId=B&kind=capability').value.groups[0].count,1);
});
