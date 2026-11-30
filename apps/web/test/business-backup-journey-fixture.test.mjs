import test from 'node:test';
import assert from 'node:assert/strict';
import {businessBackupJourneyFixture} from './fixtures/business-backup-journey-fixture.mjs';

test('simulated backup artifacts freeze the source, restore into new targets and preserve failed targets and exact command identities',()=>{
 const workspace={messages:['保留的聊天'],media:new Map([['image',new Uint8Array([1,2,3])]]),revision:1},fixture=businessBackupJourneyFixture({owner:'owner',date:'2026-11-28T00:00:00Z',workspaceSnapshot:()=>workspace,scenario:'restore-failure-once'});
 const request=(path,method='GET',body={})=>{let response;assert.equal(fixture.handler({path,method,body,url:new URL(path,'http://fixture.test'),res:{},json:(_res,value,status=200)=>response={status,value:structuredClone(value)}}),true);return response;};
 const source=request('/api/ops/backups/backup-completed').value,artifact=structuredClone(fixture.artifacts.get(source.result.artifact_id));workspace.messages.push('备份完成后才出现的聊天');workspace.revision++;
 const body={expectedRevision:source.revision,targetName:'fluctlight_restore_attempt01',confirm:true,reason:'明确创建隔离副本',idempotencyKey:'restore'};
 const created=request('/api/ops/backups/backup-completed/restore','POST',body);assert.equal(created.value.accepted,true);assert.deepEqual(request('/api/ops/backups/backup-completed/restore','POST',body),created);
 assert.equal(request('/api/ops/backups/backup-completed/restore','POST',{...body,targetName:'fluctlight_restore_other001'}).status,409);
 const path='/api/ops/backups/'+created.value.id;request(path);request(path);const failed=request(path).value;assert.equal(failed.status,'failed');const old=structuredClone(fixture.targets.get(body.targetName));
 assert.equal(request(path+'/retry','POST',{expectedRevision:failed.revision,targetName:body.targetName,reason:'旧目标不可覆盖',idempotencyKey:'bad-retry'}).status,422);
 assert.equal(request(path+'/retry','POST',{expectedRevision:0,targetName:'fluctlight_restore_attempt02',reason:'过期版本',idempotencyKey:'stale'}).status,409);
 const retry={expectedRevision:failed.revision,targetName:'fluctlight_restore_attempt02',reason:'失败后使用全新隔离目标',idempotencyKey:'retry'};assert.equal(request(path+'/retry','POST',retry).value.status,'queued');request(path);request(path);assert.equal(request(path).value.status,'completed');
 const restored=fixture.targets.get(retry.targetName);assert.equal(restored.complete,true);assert.deepEqual(restored.contents,artifact.snapshot);assert.equal(restored.checksum,artifact.checksum);assert.deepEqual(fixture.targets.get(body.targetName),old);assert.deepEqual(fixture.artifacts.get(artifact.id),artifact);assert.equal(workspace.messages.length,2);
 assert.equal(request('/api/ops/backups/missing').status,404);assert.equal(fixture.jobs.has('missing'),false);
 const queued=request('/api/ops/backups/backup-queued').value;assert.equal(request('/api/ops/backups/backup-queued/cancel','POST',{expectedRevision:queued.revision,reason:'取消尚未开始的原任务',idempotencyKey:'cancel'}).value.status,'cancelled');assert.equal(request('/api/ops/backups/backup-queued/retry','POST',{expectedRevision:queued.revision+1,reason:'取消不等于失败',idempotencyKey:'invalid-retry'}).status,422);
});
