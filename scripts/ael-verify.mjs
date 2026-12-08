#!/usr/bin/env node
// Runs the project's existing verification gates and turns their results into
// one JSON file for `ael task pass|back --checks-file`.
//
// It exists to keep verification cheap for an agent: full output goes to log
// files outside the repository, the terminal gets a few summary lines, and the
// agent reads screenshots or logs only for the checks that failed.
//
//   node scripts/ael-verify.mjs ui go web-unit
//   node scripts/ael-verify.mjs regression --run-dir <private-run-dir>
//   node scripts/ael-verify.mjs regression --run --case L02 --live --run-dir <dir>
//   node scripts/ael-verify.mjs cmd "pnpm --filter @fluctlight/web typecheck"
//
// Exit codes: 0 every check passed or was skipped, 1 a check failed,
// 4 the environment could not run a gate (nothing was written for it; fix the
// environment instead of reporting the task).
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, writeFileSync, openSync, closeSync } from 'node:fs';
import { homedir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const repo = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const MAX_LISTED = 20;

// ---------- converters (pure, tested in ael-verify.test.mjs) ----------

const ENVIRONMENT = /浏览器环境不可用|Playwright 未产生报告/;

/** ui-gate.json → checks. Returns {checks, uncovered, environment?}. */
export function fromUiGate(result, logPath) {
  const out = { checks: [], uncovered: [], evidence: [logPath, 'apps/web/test-results/ui-gate.json'].filter(Boolean) };
  const reasons = result.reasons || [];
  if (result.status === 'unverified' && reasons.some((r) => ENVIRONMENT.test(r))) {
    out.environment = reasons.join('；');
    return out;
  }
  const scope = `UI 门禁（${result.scope}${result.grep ? ' ' + result.grep : ''}）`;
  const stats = result.stats ? `通过 ${result.stats.expected}，失败 ${result.stats.unexpected}，跳过 ${result.stats.skipped}，不稳定 ${result.stats.flaky}` : '';
  switch (result.status) {
    case 'pass':
      out.checks.push({ name: scope, result: 'pass', detail: stats });
      break;
    case 'not-applicable':
      out.checks.push({ name: 'UI 门禁', result: 'skip', detail: reasons.join('；') || '没有需要浏览器检查的改动' });
      break;
    case 'fail':
      out.checks.push({ name: scope, result: 'fail', detail: stats });
      for (const f of (result.failures || []).slice(0, MAX_LISTED)) out.checks.push({ name: f, result: 'fail' });
      if ((result.failures || []).length > MAX_LISTED) out.checks.push({ name: `另有 ${result.failures.length - MAX_LISTED} 项失败，见日志`, result: 'fail' });
      break;
    default:
      // unverified for reasons the change owns: missing coverage or baselines.
      // AGENTS.md: this is not a pass.
      out.checks.push({ name: scope, result: 'fail', detail: '未验证：' + reasons.join('；') });
  }
  return out;
}

/** `go test -json` lines → one check per package, failed tests in the detail. */
export function fromGoTest(jsonLines, logPath) {
  const pkgs = new Map();
  let skippedTests = 0;
  for (const line of jsonLines.split('\n')) {
    if (!line.startsWith('{')) continue;
    let e;
    try { e = JSON.parse(line); } catch { continue; }
    if (!e.Package) continue;
    const p = pkgs.get(e.Package) || { failed: [], result: null };
    pkgs.set(e.Package, p);
    if (e.Test) {
      if (e.Action === 'fail') p.failed.push(e.Test);
      if (e.Action === 'skip') skippedTests++;
    } else if (['pass', 'fail', 'skip'].includes(e.Action)) {
      p.result = e.Action;
    }
  }
  const out = { checks: [], uncovered: [], evidence: [logPath].filter(Boolean) };
  for (const [name, p] of [...pkgs].sort(([a], [b]) => a.localeCompare(b))) {
    if (p.result === 'skip') continue; // no test files
    if (p.result === 'fail' || p.failed.length) {
      // Parent tests fail with their subtests; list the deepest names.
      const leaves = p.failed.filter((t) => !p.failed.some((o) => o !== t && o.startsWith(t + '/')));
      out.checks.push({ name: 'go ' + name, result: 'fail', detail: leaves.slice(0, MAX_LISTED).join(', ') || '构建或包级失败，见日志' });
    } else if (p.result === 'pass') {
      out.checks.push({ name: 'go ' + name, result: 'pass' });
    }
  }
  // Collapse passing packages so the report stays readable.
  const passed = out.checks.filter((c) => c.result === 'pass');
  if (passed.length > 5) {
    out.checks = out.checks.filter((c) => c.result !== 'pass');
    out.checks.unshift({ name: `go 测试 ${passed.length} 个包`, result: 'pass' });
  }
  if (skippedTests) out.uncovered.push(`${skippedTests} 个 Go 测试被跳过（需要真实模型、隔离数据库等环境开关），未计入通过`);
  return out;
}

const REGRESSION = {
  passed: 'pass',
  preflight_passed: 'skip',
  review_required: 'skip',
  blocked: 'skip',
  failed: 'fail',
  harness_failed: 'fail',
};

/** v3-regression summary.json → one check per case. */
export function fromRegression(summary, runDir) {
  const out = { checks: [], uncovered: [], evidence: [join(runDir, 'summary.json')] };
  for (const c of summary.cases || []) {
    const result = REGRESSION[c.status] || 'fail';
    let detail = c.status;
    if (c.failedSteps?.length) detail = c.failedSteps.slice(0, 5).map((s) => `${s.id}: ${s.status}${s.code ? ' ' + s.code : ''}${s.message ? ' ' + s.message : ''}`).join('；');
    if (c.status === 'harness_failed') detail = c.error || detail;
    if (c.status === 'preflight_passed') detail = '只做了预检，没有运行场景';
    if (c.status === 'review_required') { detail = '自动检查通过，有项目需要人看'; out.uncovered.push(`${c.id} 需要人工复核，见 ${c.report}`); }
    if (c.status === 'blocked') out.uncovered.push(`${c.id} 前置条件不满足，未执行：${detail}`);
    out.checks.push({ name: `${c.id} ${c.title}`, result, detail });
    if (c.report) out.evidence.push(join(runDir, c.report));
  }
  if (summary.executionMode === 'preflight') out.uncovered.push('只做了预检：没有运行真实模型场景');
  return out;
}

export function merge(parts) {
  const out = { checks: [], uncovered: [], evidence: [] };
  for (const p of parts) {
    out.checks.push(...p.checks);
    out.uncovered.push(...p.uncovered);
    out.evidence.push(...p.evidence);
  }
  return out;
}

// ---------- runners ----------

function outputDir(args) {
  const at = args.indexOf('--out-dir');
  const dir = at >= 0 ? args[at + 1] : process.env.FLUCTLIGHT_VERIFY_DIR || join(homedir(), '.cache', 'fluctlight-verify', new Date().toISOString().replace(/[:.]/g, '-'));
  mkdirSync(dir, { recursive: true, mode: 0o700 });
  return resolve(dir);
}

/** Runs a command with all output in a log file; returns {status, log}. */
function quiet(cmd, args, { cwd = repo, log, env } = {}) {
  const fd = openSync(log, 'w');
  try {
    const r = spawnSync(cmd, args, { cwd, stdio: ['ignore', fd, fd], env: { ...process.env, ...env } });
    return { status: r.error ? 127 : r.status ?? 1, error: r.error?.message };
  } finally {
    closeSync(fd);
  }
}

function runUi(dir, args) {
  const log = join(dir, 'ui-gate.log');
  const extra = [];
  const base = args.indexOf('--base');
  if (base >= 0) extra.push('--base', args[base + 1]);
  quiet(process.execPath, [join(repo, 'apps/web/scripts/ui-gate.mjs'), ...extra], { log });
  const file = join(repo, 'apps/web/test-results/ui-gate.json');
  if (!existsSync(file)) return { checks: [], uncovered: [], evidence: [log], environment: `UI 门禁没有写出 ${file}，见 ${log}` };
  return fromUiGate(JSON.parse(readFileSync(file, 'utf8')), log);
}

function runGo(dir) {
  const log = join(dir, 'go-test.jsonl');
  const r = quiet('go', ['test', '-json', '-count=1', './...'], { cwd: join(repo, 'apps/core-go'), log });
  if (r.status === 127) return { checks: [], uncovered: [], evidence: [], environment: 'go 不在 PATH：' + r.error };
  return fromGoTest(readFileSync(log, 'utf8'), log);
}

function runCommand(dir, name, command) {
  const log = join(dir, name.replace(/[^\w.-]+/g, '_') + '.log');
  const r = quiet('sh', ['-c', command], { log });
  return { checks: [{ name, result: r.status === 0 ? 'pass' : 'fail', detail: r.status === 0 ? '' : `退出码 ${r.status}，见日志` }], uncovered: [], evidence: [log] };
}

function runRegression(dir, args) {
  const at = args.indexOf('--run-dir');
  if (at < 0) return { checks: [], uncovered: [], evidence: [], environment: 'regression 需要 --run-dir <私有结果目录>' };
  const runDir = resolve(args[at + 1]);
  if (args.includes('--run')) {
    const forwarded = args.filter((a, i) => !['--run', '--out-dir'].includes(a) && args[i - 1] !== '--out-dir' && !['ui', 'go', 'web-unit', 'regression'].includes(a));
    if (!forwarded.includes('--case')) forwarded.push('--all');
    quiet(process.execPath, [join(repo, 'scripts/e2e/v3-regression/run.mjs'), ...forwarded], { log: join(dir, 'regression.log') });
  }
  const file = join(runDir, 'summary.json');
  if (!existsSync(file)) return { checks: [], uncovered: [], evidence: [], environment: `没有找到 ${file}` };
  return fromRegression(JSON.parse(readFileSync(file, 'utf8')), runDir);
}

function main(argv) {
  if (!argv.length || argv.includes('--help')) {
    console.log(readFileSync(fileURLToPath(import.meta.url), 'utf8').split('\n').slice(1, 17).map((l) => l.replace(/^\/\/ ?/, '')).join('\n'));
    return 0;
  }
  const dir = outputDir(argv);
  const parts = [];
  const problems = [];
  for (let i = 0; i < argv.length; i++) {
    const step = argv[i];
    let part = null;
    if (step === 'ui') part = runUi(dir, argv);
    else if (step === 'go') part = runGo(dir);
    else if (step === 'web-unit') part = runCommand(dir, 'web 单元测试', 'pnpm --filter @fluctlight/web test');
    else if (step === 'regression') part = runRegression(dir, argv);
    else if (step === 'cmd') { part = runCommand(dir, argv[i + 1], argv[i + 1]); i++; }
    else continue;
    if (part.environment) problems.push(`${step}: ${part.environment}`);
    else parts.push(part);
  }
  const report = merge(parts);
  const file = join(dir, 'checks.json');
  writeFileSync(file, JSON.stringify(report, null, 2) + '\n', { mode: 0o600 });
  const count = (r) => report.checks.filter((c) => c.result === r).length;
  console.log(`通过 ${count('pass')}，失败 ${count('fail')}，跳过 ${count('skip')}，未覆盖 ${report.uncovered.length}`);
  for (const c of report.checks.filter((c) => c.result === 'fail')) console.log(`  ✗ ${c.name}${c.detail ? '：' + c.detail : ''}`);
  for (const p of problems) console.log(`  ! 环境：${p}`);
  console.log(`checks: ${file}`);
  if (problems.length) return 4;
  return count('fail') ? 1 : 0;
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  process.exitCode = main(process.argv.slice(2));
}
