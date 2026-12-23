import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { fileURLToPath } from 'node:url';
import { createServer } from './support/module-server.mjs';
import { act, React, installDOM, mountReact } from './helpers/react-dom.mjs';

const env = installDOM();
const vite = await createServer({
  root: fileURLToPath(new URL('../', import.meta.url)),
  appType: 'custom',
  logLevel: 'silent',
  server: { middlewareMode: true },
});
const load = (path) => vite.ssrLoadModule('/src/' + path);
test.after(async () => {
  await vite.close();
  env.restore();
});

const { isTransientPollError } = await load('react-app/shared/useMediaFollow.js');

test('isTransientPollError identifies timeouts and network errors only', () => {
  assert.equal(isTransientPollError({ code: 'browser_request_timeout' }), true);
  assert.equal(isTransientPollError({ code: 'browser_network_error' }), true);
  assert.equal(isTransientPollError({ status: 408 }), true);
  assert.equal(isTransientPollError({ status: 504 }), true);
  assert.equal(isTransientPollError({ status: 409, code: 'visual_review_conflict' }), false);
  assert.equal(isTransientPollError(new Error('原会话已经变化')), false);
  assert.equal(isTransientPollError(null), false);
});

test('VisualWorkspace and WorkspaceCommandDialog surface progress and resilient readback', () => {
  const visual = fs.readFileSync(
    new URL('../src/react-app/shared/VisualWorkspace.jsx', import.meta.url),
    'utf8',
  );
  const dialog = fs.readFileSync(
    new URL('../src/react-app/shared/WorkspaceCommandDialog.jsx', import.meta.url),
    'utf8',
  );
  assert.match(dialog, /state\.busy\s*&&\s*!visibleError/);
  assert.match(dialog, /<InlineFeedback kind="progress">/);
  assert.match(visual, /busyMessage:\s*"正在提交人工评审并确认视觉身份状态，请稍候…"/);
  assert.match(visual, /async function retryTransientRead\(/);
  assert.match(visual, /void timeline\.load\(\)/);
  assert.match(visual, /void m\.service\.refresh\(\)\.catch/);
});
