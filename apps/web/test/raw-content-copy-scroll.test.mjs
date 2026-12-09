import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { fileURLToPath } from 'node:url';
import { createServer } from './support/module-server.mjs';
import { installDOM, mountReact } from './helpers/react-dom.mjs';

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

const { default: RawContent, copyTextWithFallback } = await load('react-app/shared/RawContent.tsx');

test('copyTextWithFallback falls back to execCommand when clipboard API is unavailable or fails', async () => {
  const originalExec = document.execCommand;
  const originalClipboard = navigator.clipboard;
  const originalSecure = globalThis.isSecureContext;
  let execCalls = 0;
  let capturedValue = '';

  try {
    Object.defineProperty(globalThis, 'isSecureContext', { value: false, configurable: true });
    Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true });
    document.execCommand = (cmd) => {
      execCalls += 1;
      assert.equal(cmd, 'copy');
      capturedValue = document.activeElement?.value || '';
      return true;
    };

    const host = document.createElement('div');
    document.body.appendChild(host);
    const res = await copyTextWithFallback('回复内容测试', host);
    assert.deepEqual(res, { ok: true, reason: '' });
    assert.equal(execCalls, 1);
    assert.equal(capturedValue, '回复内容测试');

    // Also falls back when navigator.clipboard.writeText rejects in secure context.
    Object.defineProperty(globalThis, 'isSecureContext', { value: true, configurable: true });
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: async () => { throw new Error('NotAllowedError'); } },
      configurable: true,
    });
    const res2 = await copyTextWithFallback('二次回退测试', host);
    assert.deepEqual(res2, { ok: true, reason: '' });
    assert.equal(execCalls, 2);
    assert.equal(capturedValue, '二次回退测试');

    // Returns understandable reason when both clipboard API and execCommand fail.
    document.execCommand = () => false;
    const res3 = await copyTextWithFallback('失败原因测试', host);
    assert.equal(res3.ok, false);
    assert.match(res3.reason, /手动选择复制/);
    host.remove();
  } finally {
    document.execCommand = originalExec;
    Object.defineProperty(navigator, 'clipboard', { value: originalClipboard, configurable: true });
    Object.defineProperty(globalThis, 'isSecureContext', { value: originalSecure, configurable: true });
  }
});

test('replica-diagnostics.css disables nested scrollbars inside model call detail', () => {
  const css = fs.readFileSync(
    new URL('../src/styles/replica-diagnostics.css', import.meta.url),
    'utf8',
  );
  assert.match(
    css,
    /\.replica-model-call-detail \.replica-raw-content-body\s*\{\s*max-height:\s*none;\s*overflow:\s*visible\s*\}/,
  );
});

test('RawContent renders a visible Chinese failure line near copy button on mobile and desktop', async () => {
  const originalExec = document.execCommand;
  const originalClipboard = navigator.clipboard;
  const originalSecure = globalThis.isSecureContext;
  Object.defineProperty(globalThis, 'isSecureContext', { value: false, configurable: true });
  Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true });
  document.execCommand = () => false;
  const v = await mountReact(vite, RawContent, {
    props: { label: '请求内容', value: { messages: [{ role: 'user', content: '测试\n换行' }] }, missing: '未记录', rawToggle: true, children: '可读视图' },
  });
  try {
    assert.match(v.host.querySelector('.replica-raw-content-size').textContent, /1 条消息/);
    const copyButton = [...v.host.querySelectorAll('button')].find((n) => n.textContent.trim() === '复制');
    assert.ok(copyButton);
    await v.click(copyButton);
    const err = v.host.querySelector('.replica-raw-content-copy-error');
    assert.ok(err, 'failure reason must be rendered visibly, not only in title or sr-only');
    assert.equal(err.classList.contains('sr-only'), false);
    assert.match(err.textContent, /请展开后手动选择复制/);

    const rawToggleBtn = [...v.host.querySelectorAll('button')].find((n) => n.textContent.trim() === '查看原始 JSON');
    await v.click(rawToggleBtn);
    await v.click(copyButton);
    assert.match(v.host.querySelector('.replica-raw-content-copy-error').textContent, /请直接在下方手动选择复制/);
    assert.doesNotMatch(v.host.querySelector('.replica-raw-content-copy-error').textContent, /请展开后/);
  } finally {
    await v.dispose();
    document.execCommand = originalExec;
    Object.defineProperty(navigator, 'clipboard', { value: originalClipboard, configurable: true });
    Object.defineProperty(globalThis, 'isSecureContext', { value: originalSecure, configurable: true });
  }
});

test('RawContent header counts readable content length instead of raw JSON length (T-378)', async () => {
  const vite = await createServer();
  const { default: RawContent } = await vite.ssrLoadModule('/src/react-app/shared/RawContent.tsx');
  const reply = '十九个字的回复正文内容在这里测试一下。';
  const v = await mountReact(vite, RawContent, {
    props: {
      label: '返回内容',
      value: { text: reply, finish_reason: 'stop', usage: { total_tokens: 100 } },
      missing: '未记录',
      rawToggle: true,
      children: '可读视图',
    },
  });
  try {
    assert.equal(v.host.querySelector('.replica-raw-content-size').textContent, `${reply.length} 字`);
  } finally {
    await v.dispose();
  }

  const choicesReply = '这是模型在 choices 里返回的真实回复文字。';
  const v2 = await mountReact(vite, RawContent, {
    props: {
      label: '返回内容',
      value: { choices: [{ message: { role: 'assistant', content: choicesReply } }] },
      missing: '未记录',
      rawToggle: true,
      children: '可读视图',
    },
  });
  try {
    assert.equal(v2.host.querySelector('.replica-raw-content-size').textContent, `${choicesReply.length} 字`);
  } finally {
    await v2.dispose();
  }

  const v3 = await mountReact(vite, RawContent, {
    props: {
      label: '返回内容',
      value: { choices: [{ message: { role: 'assistant', content: '', tool_calls: [{ id: 'tc1' }, { id: 'tc2' }] } }] },
      missing: '未记录',
      rawToggle: true,
      children: '可读视图',
    },
  });
  try {
    assert.equal(v3.host.querySelector('.replica-raw-content-size').textContent, '2 次工具调用');
  } finally {
    await v3.dispose();
    await vite.close();
  }
});
