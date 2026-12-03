import test from 'node:test';
import assert from 'node:assert/strict';
import {nativePending,assertNativePendingDownload} from './support/native-pending.mjs';

const roleId = 'fluctlight_pending_role';

async function mount(t, groups, characters) {
  const result=await nativePending(t,{groups,characters});
  assert.equal(result.route.page,'通知与待处理');assert.equal(result.route.path,'/inbox');assert.equal(result.route.feature,undefined);
  assert.equal(new URL(result.route.redirectHash.slice(1),'http://fixture.test').searchParams.get('mode'),'pending');
  return result;
}

test('完整待处理显示中文来源、角色和北京时间，诊断下载保留原对象', async t => {
  const item = {
    id: 'workflow:private-pending-id',
    source_id: 'private-source-id',
    fluctlight_id: roleId,
    title: 'persona.compile',
    status: 'failed',
    href: '#/diag/task/private-source-id?from=pending&label=%22original%22',
    created_at: '2026-11-23T17:06:19.004+00:00',
    revision: 98765,
    source_ref: 'private-source-ref',
    idempotency_key: 'private-retry-key',
    metrics: {latency: 76543, detail: '原始记录 <&> "引号"'},
    correlation_id: 'private-correlation-id',
    optional: null,
  };
  const {host,view} = await mount(t, [{kind: 'failed_task', status: 'ok', count: 1, items: [item]}], {
    [roleId]: {id: roleId, name: '小禾 <北馆> & 夏棠'},
  });
  const row = host.querySelector('[data-ui-record-item]');
  assert.ok(row, host.textContent);
  assert.equal(row.querySelector('.ui-record-item__title').textContent, '人格资料整理');
  assert.equal(row.querySelector('[data-slot=badge]').textContent, '执行失败');
  assert.match(row.textContent, /后台服务未完成这项工作/);
  assert.match(row.textContent, /来源：失败任务 · 角色：小禾 <北馆> & 夏棠/);
  assert.equal(row.querySelector('time').textContent, '2026-11-24 01:06 (北京时间)');
  assert.equal(row.querySelector('time').hasAttribute('datetime'), false);
  const navigation = [...row.querySelectorAll('a:not([download])')];
  assert.deepEqual(navigation.map(link => link.textContent), ['人格资料整理', '打开来源']);
  for(const link of navigation){
    const target=new URL(link.getAttribute('href').slice(1),'http://fixture.test');
    assert.equal(target.searchParams.get('returnTo'),'#/inbox?mode=pending&charId=');
    target.searchParams.delete('returnTo');
    assert.equal('#'+target.pathname+target.search,item.href);
  }
  assert.doesNotMatch(host.textContent, /fluctlight_|private-(?:pending|source|retry|correlation)|2026-11-23T17:06|#\/diag\/task\/|98765|76543|版本|标识|事项来源与标识|尚未记录|\b(?:id|href|revision|source[ _](?:id|ref)|idempotency(?:_key)?|metrics|correlation(?:_id)?|created_at)\b/i);
  await assertNativePendingDownload(t,view,row,item);
});

test('完整待处理标记系统任务并省略未解析的角色，仍下载完整诊断记录', async t => {
  const empty = {id:'empty',title: '手动确认', fluctlight_id: '', created_at: null, href: '', status: ''};
  const unresolved = {...empty,id:'unresolved', fluctlight_id: 'fluctlight_missing', created_at: 'invalid-time'};
  const {host,view} = await mount(t, [{kind: 'capability', status: 'ok', count: 2, items: [empty, unresolved]}], {});
  const rows = [...host.querySelectorAll('[data-ui-record-item]')];
  assert.equal(rows.length, 2);
  for (const [index, row] of rows.entries()) {
    assert.equal(row.querySelector('.ui-record-item__meta').textContent, index === 0 ? '来源：能力请求 · 系统任务' : '来源：能力请求');
    assert.equal(row.querySelector('a, time, [data-slot=badge]'), null);
    assert.doesNotMatch(row.textContent, /角色|fluctlight_|invalid-time|打开来源|尚未记录|时间未知|状态待确认/);
    assert.equal(row.textContent.split('系统任务').length - 1, index === 0 ? 1 : 0);
    await assertNativePendingDownload(t,view,row,[empty, unresolved][index]);
  }
});
