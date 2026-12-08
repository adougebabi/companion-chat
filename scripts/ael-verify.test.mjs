import test from 'node:test';
import assert from 'node:assert/strict';
import { fromUiGate, fromGoTest, fromRegression, merge } from './ael-verify.mjs';

test('ui gate: pass, not-applicable, fail, unverified', () => {
  const stats = { expected: 12, unexpected: 0, skipped: 1, flaky: 0 };
  assert.deepEqual(fromUiGate({ status: 'pass', scope: 'areas', grep: '@chat', stats, reasons: [] }, 'ui.log').checks, [
    { name: 'UI 门禁（areas @chat）', result: 'pass', detail: '通过 12，失败 0，跳过 1，不稳定 0' },
  ]);
  assert.equal(fromUiGate({ status: 'not-applicable', scope: 'none', reasons: ['没有改动'] }).checks[0].result, 'skip');

  const failed = fromUiGate({ status: 'fail', scope: 'shared', stats: { ...stats, unexpected: 2 }, reasons: [], failures: ['chat › 手机发送按钮被遮挡', 'visual › 抽屉'] });
  assert.deepEqual(failed.checks.map((c) => c.result), ['fail', 'fail', 'fail']);
  assert.equal(failed.checks[1].name, 'chat › 手机发送按钮被遮挡');

  // Missing coverage belongs to the change: it is not a pass.
  const uncovered = fromUiGate({ status: 'unverified', scope: 'areas', reasons: ['以下改动没有浏览器检查覆盖：src/x.tsx'] });
  assert.equal(uncovered.checks[0].result, 'fail');
  assert.match(uncovered.checks[0].detail, /未验证/);

  // A missing browser is the environment's problem: nothing to report.
  const env = fromUiGate({ status: 'unverified', scope: 'areas', reasons: ['浏览器环境不可用：no chromium'] });
  assert.equal(env.checks.length, 0);
  assert.match(env.environment, /浏览器环境不可用/);
});

test('go test json: packages, failing leaves, skipped tests', () => {
  const lines = [
    { Action: 'pass', Package: 'x/a' },
    { Action: 'run', Package: 'x/b', Test: 'TestChat' },
    { Action: 'fail', Package: 'x/b', Test: 'TestChat/empty_reply' },
    { Action: 'fail', Package: 'x/b', Test: 'TestChat' },
    { Action: 'skip', Package: 'x/b', Test: 'TestLiveProvider' },
    { Action: 'fail', Package: 'x/b' },
    { Action: 'skip', Package: 'x/none' },
  ].map((e) => JSON.stringify(e)).join('\n') + '\nnot json\n';
  const out = fromGoTest(lines, 'go.jsonl');
  assert.deepEqual(out.checks, [
    { name: 'go x/a', result: 'pass' },
    { name: 'go x/b', result: 'fail', detail: 'TestChat/empty_reply' },
  ]);
  assert.match(out.uncovered[0], /1 个 Go 测试被跳过/);
});

test('go test json collapses many passing packages', () => {
  const lines = Array.from({ length: 8 }, (_, i) => JSON.stringify({ Action: 'pass', Package: 'p' + i })).join('\n');
  assert.deepEqual(fromGoTest(lines).checks, [{ name: 'go 测试 8 个包', result: 'pass' }]);
});

test('regression summary: one check per case, gaps listed as uncovered', () => {
  const out = fromRegression({
    executionMode: 'scenario',
    cases: [
      { id: 'L01', title: '初始化', status: 'passed', report: 'L01.json' },
      { id: 'L02', title: '关于你', status: 'failed', report: 'L02.json', failedSteps: [{ id: 'reply', status: 'failed', code: 'TIMEOUT', message: '600s 没有回复' }] },
      { id: 'L06', title: '日记', status: 'blocked', failedSteps: [{ id: 'material', status: 'blocked', code: 'PREREQUISITE_NOT_MET' }] },
      { id: 'L09', title: '视觉', status: 'review_required', report: 'L09.json' },
      { id: 'L10', title: '自主', status: 'harness_failed', error: 'child crashed' },
    ],
  }, '/runs/a');
  assert.deepEqual(out.checks.map((c) => [c.name, c.result]), [
    ['L01 初始化', 'pass'], ['L02 关于你', 'fail'], ['L06 日记', 'skip'], ['L09 视觉', 'skip'], ['L10 自主', 'fail'],
  ]);
  assert.match(out.checks[1].detail, /reply: failed TIMEOUT 600s 没有回复/);
  assert.equal(out.checks[4].detail, 'child crashed');
  assert.equal(out.uncovered.length, 2);
  assert.ok(out.evidence.includes('/runs/a/L02.json'));

  const pre = fromRegression({ executionMode: 'preflight', cases: [{ id: 'L01', title: '初始化', status: 'preflight_passed' }] }, '/r');
  assert.equal(pre.checks[0].result, 'skip');
  assert.match(pre.uncovered.at(-1), /只做了预检/);
});

test('merge keeps every part', () => {
  const m = merge([{ checks: [{ name: 'a', result: 'pass' }], uncovered: ['u'], evidence: ['e1'] }, { checks: [], uncovered: [], evidence: ['e2'] }]);
  assert.equal(m.checks.length, 1);
  assert.deepEqual(m.evidence, ['e1', 'e2']);
});
