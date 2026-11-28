import { availableParallelism } from 'node:os';
import { defineConfig, devices } from '@playwright/test';
import { baselineDir } from './support/baselines.mjs';
import {execFileSync} from 'node:child_process';
import {fileURLToPath} from 'node:url';
import {journeyCatalogDigest} from './support/journey-coverage.mjs';

// Real-browser UI acceptance. Chromium only; never replaced by jsdom checks.
// Screenshots go to test-results/; visual baselines to <repo>/.ui-baselines/.
// Both are git-ignored: images are never committed (AGENTS.md).
const port = Number(process.env.UI_LAB_PORT || 5199);
const scenarioPort = Number(process.env.UI_SCENARIO_PORT || 5198);
const desktopChrome = devices['Desktop Chrome'];
const workerSetting=process.env.UI_GATE_WORKERS?.trim();
const workers=workerSetting?.endsWith('%')&&/^[1-9]\d*%$/.test(workerSetting)?workerSetting as `${number}%`
  :workerSetting&&/^[1-9]\d*$/.test(workerSetting)&&Number.isSafeInteger(Number(workerSetting))?Number(workerSetting)
  :!workerSetting?Math.max(1,availableParallelism()-1):null;
if(workers===null)throw new Error('UI_GATE_WORKERS 必须是正整数或正整数百分比，例如 6 或 50%。');
// Interaction-only specs assert the same behaviour at every width; their
// phone- and desktop-specific branches (tap targets, sheet width) have no
// tablet variant. Tablet keeps every layout and visual check (visual.spec,
// schedule-settings.spec), so tablet rendering stays fully covered.
const interactionOnly = /(gallery|task-diagnostics|inbox|visual-submission-review|chat-turn-details|layout-checker\.self-test)\.spec\.ts$/;

// Baselines change only through `pnpm ui:baselines approve --reason …`, which
// sets UI_BASELINE_APPROVAL_REASON. A failing test never re-records itself and
// a missing baseline is a failure (UNVERIFIED), not an automatic recording.
const approving = !!process.env.UI_BASELINE_APPROVAL_REASON;
if (!approving && process.argv.some(arg => arg === '-u' || arg.startsWith('--update-snapshots')))
  throw new Error('禁止直接 --update-snapshots：视觉基准只能经设计审核后用 `pnpm ui:baselines approve --reason "<变更与审核说明>"` 更新。');

export default defineConfig({
  metadata:{gitHead:execFileSync('git',['rev-parse','HEAD'],{cwd:fileURLToPath(new URL('../../../',import.meta.url)),encoding:'utf8'}).trim(),journeyCatalogDigest:journeyCatalogDigest()},
  testDir: '.',
  globalSetup: './support/build-product.mjs',
  outputDir: '../test-results/ui',
  snapshotPathTemplate: `${baselineDir()}/{projectName}/{arg}{ext}`,
  updateSnapshots: approving ? 'all' : 'none',
  fullyParallel: true,
  // All cores but one: the default (half) left the gate CPU-idle, while every
  // core starved the two Vite dev servers and made scenario reloads time out.
  workers,
  forbidOnly: !!process.env.CI,
  retries: 0,
  reporter: process.env.CI ? [['list'], ['html', { outputFolder: '../playwright-report', open: 'never' }]] : [['list']],
  expect: {
    // Same-environment baselines render deterministically: no pixel budget.
    // A ratio tolerance (e.g. 0.2%) let a global radius change pass unnoticed.
    toHaveScreenshot: { animations: 'disabled', caret: 'hide', scale: 'css', maxDiffPixels: 0, threshold: 0.2 },
  },
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    browserName: 'chromium',
    locale: 'zh-CN',
    timezoneId: 'Asia/Shanghai',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [
    { name: 'phone-390', use: { ...desktopChrome, viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, deviceScaleFactor: 2 } },
    { name: 'tablet-768', testIgnore: interactionOnly, use: { ...desktopChrome, viewport: { width: 768, height: 1024 }, hasTouch: true } },
    { name: 'desktop-1440', use: { ...desktopChrome, viewport: { width: 1440, height: 900 } } },
  ],
  webServer: [
    {
      command: 'node scripts/mobile-mock-preview.mjs', cwd: '..',
      url: 'http://127.0.0.1:5197/', reuseExistingServer: !process.env.CI, timeout: 120_000,
    },
    {
      command: `node ./node_modules/vite/bin/vite.js --port ${port} --strictPort --host 127.0.0.1`,
      cwd: '..',
      url: `http://127.0.0.1:${port}/ui-lab/`,
      reuseExistingServer: !process.env.CI,
      timeout: 120_000,
    },
    {
      // The real app in scenario preview mode (business API answered at the
      // fetch boundary); used by e2e/task-diagnostics.spec.ts.
      command: `node ./node_modules/vite/bin/vite.js --port ${scenarioPort} --strictPort --host 127.0.0.1`,
      cwd: '..',
      env: { VITE_API_SCENARIOS: '1' },
      url: `http://127.0.0.1:${scenarioPort}/`,
      reuseExistingServer: !process.env.CI,
      timeout: 120_000,
    },
  ],
});
