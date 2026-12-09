import test from 'node:test';
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { resolve } from 'node:path';

const webRoot = resolve(fileURLToPath(new URL('..', import.meta.url)));
const serverScript = resolve(webRoot, 'test/fixtures/ui-quality-server.mjs');
const fid = 'fluctlight-fixture-one';

let nextPort = 4320;

async function startFixtureServer(envOverrides = {}) {
  const port = nextPort++;
  const child = spawn(process.execPath, [serverScript], {
    cwd: webRoot,
    env: {
      ...process.env,
      FLUCTLIGHT_UI_FIXTURE_PORT: String(port),
      ...envOverrides,
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  });

  const baseUrl = `http://127.0.0.1:${port}`;
  const deadline = Date.now() + 8000;
  let ready = false;
  while (Date.now() < deadline) {
    try {
      const res = await fetch(`${baseUrl}/api/fluctlights`);
      if (res.ok || res.status === 401) {
        ready = true;
        break;
      }
    } catch {
      // retry until listening
    }
    await new Promise((r) => setTimeout(r, 60));
  }
  if (!ready) {
    child.kill('SIGKILL');
    throw new Error(`Fixture server did not start on port ${port}`);
  }

  return {
    baseUrl,
    async close() {
      child.kill('SIGTERM');
      await new Promise((r) => child.once('exit', r));
    },
  };
}

test('FLUCTLIGHT_UI_FIXTURE_ACCEPT_PACK=1 seeds rich data across all T-393 domains', async () => {
  const srv = await startFixtureServer({ FLUCTLIGHT_UI_FIXTURE_ACCEPT_PACK: '1' });
  try {
    const modelRunsRes = await fetch(`${srv.baseUrl}/api/diagnostic-records/model-runs`);
    assert.equal(modelRunsRes.status, 200);
    const modelRuns = await modelRunsRes.json();
    assert.ok(modelRuns.items.length >= 2);
    assert.ok(modelRuns.items.some((r) => (r.data ?? r).status === 'failed'));
    assert.ok(modelRuns.items.some((r) => (r.data ?? r).status === 'completed'));

    const turnRes = await fetch(`${srv.baseUrl}/api/diagnostics/turns/turn-accept-one`);
    assert.equal(turnRes.status, 200);
    const turn = await turnRes.json();
    assert.equal(turn.turnId, 'turn-accept-one');
    assert.ok(Array.isArray(turn.modelRuns) && turn.modelRuns.length >= 1);

    const mediaPromptsRes = await fetch(`${srv.baseUrl}/api/diagnostic-records/media-prompts`);
    assert.equal(mediaPromptsRes.status, 200);
    const mediaPrompts = await mediaPromptsRes.json();
    assert.ok(mediaPrompts.items.some((m) => typeof (m.data ?? m).provider_prompt === 'string'));

    const convRes = await fetch(`${srv.baseUrl}/api/fluctlights/${fid}/conversation`);
    assert.equal(convRes.status, 200);
    const conv = await convRes.json();
    assert.ok(conv.messages.length >= 30);
    assert.ok(conv.messages.some((m) => String(m.text).includes('（心声：')));

    const allPromises = [];
    let cursor = '';
    do {
      const url = `${srv.baseUrl}/api/fluctlights/${fid}/promises${cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''}`;
      const promisesRes = await fetch(url);
      assert.equal(promisesRes.status, 200);
      const promisesPage = await promisesRes.json();
      allPromises.push(...promisesPage.items);
      cursor = promisesPage.next_cursor || '';
    } while (cursor);
    assert.ok(allPromises.length >= 5, `expected >= 5 promises, got ${allPromises.length}`);
    const statuses = new Set(allPromises.map((p) => p.lifecycle ?? p.status));
    for (const expected of ['accepted', 'pending', 'rejected', 'fulfilled']) {
      assert.ok(statuses.has(expected), `missing promise lifecycle: ${expected}`);
    }

    const runsRes = await fetch(
      `${srv.baseUrl}/api/fluctlights/${fid}/world/templates/${fid}-template/runs`,
    );
    assert.equal(runsRes.status, 200);
    const runs = await runsRes.json();
    assert.ok(runs.items.some((r) => r.status === 'failed'));
    assert.ok(runs.items.some((r) => r.status === 'completed'));

    const mediaGenRes = await fetch(`${srv.baseUrl}/api/fluctlights/${fid}/media-generations`);
    assert.equal(mediaGenRes.status, 200);
    const mediaGen = await mediaGenRes.json();
    const genStatuses = new Set(mediaGen.items.map((r) => r.status));
    assert.ok(genStatuses.has('completed'));
    assert.ok(genStatuses.has('failed'));
    assert.ok(genStatuses.has('running'));

    const detailRes = await fetch(`${srv.baseUrl}/api/fluctlights/${fid}/detail`);
    assert.equal(detailRes.status, 200);
    const detail = await detailRes.json();
    assert.equal(detail.core_persona?.personality_system?.mode, 'multiple');
    assert.ok((detail.core_persona?.personality_system?.profiles?.length ?? 0) >= 2);

    const worldEventsRes = await fetch(`${srv.baseUrl}/api/fluctlights/${fid}/world/events`);
    assert.equal(worldEventsRes.status, 200);
    const worldEvents = await worldEventsRes.json();
    assert.ok(Array.isArray(worldEvents.items) && worldEvents.items.length >= 2);

    const t194TaskRes = await fetch(`${srv.baseUrl}/api/diagnostics/tasks/t194-zero-runs-task`);
    assert.equal(t194TaskRes.status, 200);
    const t194Task = await t194TaskRes.json();
    assert.equal(t194Task.runs, 0);
    const lifecycleRes = await fetch(
      `${srv.baseUrl}/api/diagnostic-records/lifecycle?intentId=t194-zero-runs-task`,
    );
    assert.equal(lifecycleRes.status, 200);
    const lifecycle = await lifecycleRes.json();
    assert.ok(lifecycle.items.length >= 2);

    const analysisRes = await fetch(`${srv.baseUrl}/api/fluctlight-creations/analysis`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ input: '测试初始化资料' }),
    });
    assert.equal(analysisRes.status, 200);
    const analysis = await analysisRes.json();
    assert.ok(analysis.core_persona?.identity?.family_ties);
    assert.ok(analysis.core_persona?.identity?.reading_ritual_note);
    assert.ok(analysis.core_persona?.identity?.secret_bookmark_code);
  } finally {
    await srv.close();
  }
});

test('targeted failure and edge-case switches return expected HTTP statuses', async () => {
  const srv = await startFixtureServer({
    FLUCTLIGHT_UI_FIXTURE_ACCEPT_PACK: '1',
    FLUCTLIGHT_UI_FIXTURE_DIAGNOSTICS: 'debug-disabled',
    FLUCTLIGHT_UI_FIXTURE_CREATION: 'analysis-timeout',
    FLUCTLIGHT_UI_FIXTURE_WORLD: 'template-check-failure',
    FLUCTLIGHT_UI_FIXTURE_PROFILE: 'switch-422',
  });
  try {
    const diagRes = await fetch(`${srv.baseUrl}/api/diagnostic-records/model-runs`);
    assert.equal(diagRes.status, 403);
    const diagBody = await diagRes.json();
    assert.equal(diagBody.code, 'diagnostic_debug_read_disabled');

    const turnRes = await fetch(`${srv.baseUrl}/api/diagnostics/turns/turn-1`);
    assert.equal(turnRes.status, 403);

    const analysisRes = await fetch(`${srv.baseUrl}/api/fluctlight-creations/analysis`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({}),
    });
    assert.equal(analysisRes.status, 504);
    assert.equal((await analysisRes.json()).code, 'request_timeout');

    const templateRunRes = await fetch(
      `${srv.baseUrl}/api/fluctlights/${fid}/world/templates/${fid}-template/runs`,
      {
        method: 'POST',
        headers: { 'content-type': 'application/json' },
        body: JSON.stringify({ expectedRevision: 6 }),
      },
    );
    assert.equal(templateRunRes.status, 422);
    assert.equal((await templateRunRes.json()).code, 'template_check_failed');

    const switchRes = await fetch(`${srv.baseUrl}/api/fluctlights/${fid}/persona-switch`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ targetPersonaId: 'focused' }),
    });
    assert.equal(switchRes.status, 422);
    assert.equal((await switchRes.json()).code, 'persona_switch_invalid');

    const detailRes = await fetch(`${srv.baseUrl}/api/fluctlights/${fid}/detail`);
    const detail = await detailRes.json();
    const revRes = await fetch(`${srv.baseUrl}/api/fluctlights/${fid}/foundation-revisions`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({
        expectedRevision: detail.current_revision,
        reason: '测试切换规则保存 422',
        idempotencyKey: 't393-switch-422-rev',
        changes: {
          personality_system: {
            switching: {
              rules: [{ kind: 'time_window', start: '18:00', end: '18:00', target_profile_id: 'focused' }],
            },
          },
        },
      }),
    });
    assert.equal(revRes.status, 422);
    assert.equal((await revRes.json()).code, 'switch_rules_invalid');
  } finally {
    await srv.close();
  }
});

test('FLUCTLIGHT_UI_FIXTURE_WRITE_MODE intercepts mutations uniformly', async () => {
  const conflictSrv = await startFixtureServer({
    FLUCTLIGHT_UI_FIXTURE_ACCEPT_PACK: '1',
    FLUCTLIGHT_UI_FIXTURE_WRITE_MODE: 'conflict',
  });
  try {
    const res = await fetch(`${conflictSrv.baseUrl}/api/settings`, {
      method: 'PUT',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({}),
    });
    assert.equal(res.status, 409);
    assert.equal((await res.json()).code, 'revision_conflict');
  } finally {
    await conflictSrv.close();
  }

  const unknownSrv = await startFixtureServer({
    FLUCTLIGHT_UI_FIXTURE_ACCEPT_PACK: '1',
    FLUCTLIGHT_UI_FIXTURE_WRITE_MODE: 'unknown',
  });
  try {
    const res = await fetch(`${unknownSrv.baseUrl}/api/settings`, {
      method: 'PUT',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({}),
    });
    assert.equal(res.status, 503);
    assert.equal((await res.json()).code, 'upstream_timeout');
  } finally {
    await unknownSrv.close();
  }
});
