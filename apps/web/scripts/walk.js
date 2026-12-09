#!/usr/bin/env node
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { createRequire } from 'node:module';
import { pathToFileURL } from 'node:url';

const require = createRequire(import.meta.url);
function loadPlaywright() {
  const candidates = ['playwright', '@playwright/test', 'playwright-core'];
  const extraRoots = [
    process.cwd(),
    join(process.cwd(), 'apps/web'),
    '/workspace/ux/lib',
  ];
  for (const name of candidates) {
    try { return require(name); } catch {}
    for (const root of extraRoots) {
      try {
        const modPath = join(root, 'node_modules', name);
        if (existsSync(modPath)) return require(modPath);
      } catch {}
    }
  }
  throw new Error('Cannot find playwright or @playwright/test');
}
const { chromium } = loadPlaywright();

function parseArgs(argv) {
  const args = { viewport: 'desktop', out: 'walk-out', allowWrite: false };
  for (let i = 0; i < argv.length; i += 1) {
    const flag = argv[i];
    if (flag === '--steps') args.steps = argv[++i];
    else if (flag === '--base') args.base = argv[++i];
    else if (flag === '--viewport') args.viewport = argv[++i];
    else if (flag === '--out') args.out = argv[++i];
    else if (flag === '--storage-state') args.storageState = argv[++i];
    else if (flag === '--allow-write') args.allowWrite = true;
    else if (flag === '--headless') args.headless = argv[++i] !== 'false';
  }
  if (!args.steps || !args.base) {
    console.error('Usage: node walk.js --steps <steps.json> --base <url> --viewport desktop|phone --out <dir> [--storage-state <state.json>] [--allow-write]');
    process.exit(2);
  }
  return args;
}

function viewportConfig(name) {
  if (name === 'phone') {
    return { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true };
  }
  return { viewport: { width: 1280, height: 800 }, hasTouch: false, isMobile: false };
}

function resolveTargetUrl(base, target) {
  if (/^https?:\/\//i.test(target)) return target;
  const normalizedBase = base.endsWith('/') ? base.slice(0, -1) : base;
  if (target.startsWith('#')) return `${normalizedBase}/${target}`;
  if (target.startsWith('/')) return `${normalizedBase}${target}`;
  return `${normalizedBase}/${target}`;
}

function locatorFor(page, step, { useIndex = true } = {}) {
  let loc = page.locator(step.selector);
  if (step.text) loc = loc.filter({ hasText: step.text });
  const nth = Number.isInteger(step.selectorIndex)
    ? step.selectorIndex
    : useIndex && Number.isInteger(step.index)
      ? step.index
      : null;
  if (nth !== null) loc = loc.nth(nth);
  return loc;
}

async function runStep(page, step, index, ctx) {
  const timeout = step.timeout ?? 10000;
  switch (step.type) {
    case 'goto': {
      const url = resolveTargetUrl(ctx.base, step.url || '/');
      await page.goto(url, { waitUntil: step.waitUntil || 'domcontentloaded', timeout });
      return { url: page.url() };
    }
    case 'click': {
      const loc = locatorFor(page, step);
      await loc.click({ timeout });
      return { clicked: step.selector };
    }
    case 'fill': {
      const loc = locatorFor(page, step);
      await loc.fill(String(step.value ?? ''), { timeout });
      return { filled: step.selector };
    }
    case 'press': {
      if (step.selector) {
        await locatorFor(page, step).press(step.key, { timeout });
      } else {
        await page.keyboard.press(step.key);
      }
      return { pressed: step.key };
    }
    case 'select': {
      const loc = locatorFor(page, step, { useIndex: false });
      const optIdx = Number.isInteger(step.optionIndex) ? step.optionIndex : step.index;
      const option = step.label !== undefined ? { label: step.label }
        : optIdx !== undefined ? { index: optIdx }
          : String(step.value ?? '');
      const selected = await loc.selectOption(option, { timeout });
      return { selected };
    }
    case 'hover': {
      await locatorFor(page, step).hover({ timeout });
      return { hovered: step.selector };
    }
    case 'scroll': {
      if (step.selector) {
        const loc = locatorFor(page, step);
        if (step.intoView) {
          await loc.scrollIntoViewIfNeeded({ timeout });
          return { scrolledIntoView: step.selector };
        }
        const pos = await loc.evaluate((el, opts) => {
          if (opts.toBottom) el.scrollTop = el.scrollHeight;
          else el.scrollBy(opts.x ?? 0, opts.y ?? 0);
          return { scrollTop: el.scrollTop, scrollLeft: el.scrollLeft, scrollHeight: el.scrollHeight };
        }, { x: step.x ?? 0, y: step.y ?? 0, toBottom: !!step.toBottom });
        return pos;
      }
      const pos = await page.evaluate((opts) => {
        if (opts.toBottom) window.scrollTo(0, document.documentElement.scrollHeight);
        else window.scrollBy(opts.x ?? 0, opts.y ?? 0);
        return { scrollX: window.scrollX, scrollY: window.scrollY };
      }, { x: step.x ?? 0, y: step.y ?? 0, toBottom: !!step.toBottom });
      return pos;
    }
    case 'waitFor': {
      if (step.ms) await page.waitForTimeout(step.ms);
      if (step.selector) {
        await locatorFor(page, step).waitFor({ state: step.state || 'visible', timeout });
      }
      if (step.text) {
        await page.waitForFunction(
          (expected) => document.body?.innerText?.includes(expected),
          step.text,
          { timeout },
        );
      }
      return { waited: true };
    }
    case 'measure': {
      const loc = locatorFor(page, step);
      await loc.waitFor({ state: 'attached', timeout });
      const styles = Array.isArray(step.styles) && step.styles.length
        ? step.styles
        : ['fontSize', 'lineHeight', 'color', 'display', 'position', 'overflow'];
      const measurement = await loc.evaluate((el, styleKeys) => {
        const rect = el.getBoundingClientRect();
        const cs = getComputedStyle(el);
        const computedStyle = Object.fromEntries(styleKeys.map((k) => [k, cs[k]]));
        const vw = window.innerWidth;
        const vh = window.innerHeight;
        const ix = Math.max(0, Math.min(rect.right, vw) - Math.max(rect.left, 0));
        const iy = Math.max(0, Math.min(rect.bottom, vh) - Math.max(rect.top, 0));
        const area = Math.max(0, rect.width) * Math.max(0, rect.height);
        const visibleRatio = area > 0 ? Number(((ix * iy) / area).toFixed(4)) : 0;
        const cx = rect.left + rect.width / 2;
        const cy = rect.top + rect.height / 2;
        let occluded = false;
        let occludedBy = null;
        if (cx >= 0 && cx <= vw && cy >= 0 && cy <= vh && area > 0) {
          const hit = document.elementFromPoint(cx, cy);
          if (hit && hit !== el && !el.contains(hit)) {
            occluded = true;
            occludedBy = hit.tagName.toLowerCase() + (hit.className ? '.' + String(hit.className).trim().split(/\s+/).join('.') : '');
          }
        }
        return {
          boundingBox: {
            x: Math.round(rect.x),
            y: Math.round(rect.y),
            width: Math.round(rect.width),
            height: Math.round(rect.height),
            top: Math.round(rect.top),
            right: Math.round(rect.right),
            bottom: Math.round(rect.bottom),
            left: Math.round(rect.left),
          },
          computedStyle,
          visibleRatio,
          occluded,
          occludedBy,
        };
      }, styles);
      return measurement;
    }
    case 'assertText': {
      const actual = step.selector
        ? await locatorFor(page, step).innerText({ timeout })
        : await page.locator('body').innerText({ timeout });
      if (step.equals !== undefined && actual.trim() !== step.equals) {
        throw new Error(`Expected exact text ${JSON.stringify(step.equals)}, got ${JSON.stringify(actual.slice(0, 120))}`);
      }
      if (step.includes !== undefined && !actual.includes(step.includes)) {
        throw new Error(`Expected text to include ${JSON.stringify(step.includes)}, got ${JSON.stringify(actual.slice(0, 120))}`);
      }
      if (step.regex !== undefined && !new RegExp(step.regex).test(actual)) {
        throw new Error(`Expected text to match /${step.regex}/, got ${JSON.stringify(actual.slice(0, 120))}`);
      }
      return { matched: true, length: actual.length };
    }
    case 'assertVisible': {
      const loc = locatorFor(page, step);
      const expected = step.visible !== false;
      const actual = await loc.isVisible();
      if (actual !== expected) {
        throw new Error(`Expected ${step.selector} visible=${expected}, got ${actual}`);
      }
      return { visible: actual };
    }
    case 'screenshot': {
      const file = step.name
        ? (step.name.endsWith('.png') ? step.name : `${step.name}.png`)
        : `step-${String(index + 1).padStart(2, '0')}.png`;
      const path = join(ctx.outDir, file);
      await page.screenshot({ path, fullPage: !!step.fullPage });
      return { screenshot: path };
    }
    case 'evaluate': {
      const value = await page.evaluate((expr) => {
        // Read-only value expression evaluation.
        return Function(`"use strict"; return (${expr});`)();
      }, step.expression);
      return { value };
    }
    default:
      throw new Error(`Unsupported step type: ${step.type}`);
  }
}

export async function runWalk(argv = process.argv.slice(2)) {
  const args = parseArgs(argv);
  const outDir = resolve(args.out);
  mkdirSync(outDir, { recursive: true });
  const rawSteps = JSON.parse(readFileSync(resolve(args.steps), 'utf8'));
  const steps = Array.isArray(rawSteps) ? rawSteps : rawSteps.steps;
  if (!Array.isArray(steps)) throw new Error('steps.json must be an array or { steps: [...] }');

  const baseHost = new URL(args.base).host;
  const is13001 = baseHost.endsWith(':13001');
  let activeStep = null;
  let blockedWrites = 0;

  const browser = await chromium.launch({ headless: args.headless ?? true });
  const context = await browser.newContext({
    ...viewportConfig(args.viewport),
    ...(args.storageState ? { storageState: resolve(args.storageState) } : {}),
  });
  const page = await context.newPage();

  await page.route('**/*', async (route) => {
    const req = route.request();
    const method = req.method().toUpperCase();
    if (method === 'GET' || method === 'HEAD' || method === 'OPTIONS') {
      await route.continue();
      return;
    }
    const reqHost = new URL(req.url()).host;
    const targetIs13001 = reqHost.endsWith(':13001') || (is13001 && reqHost === baseHost);
    const stepAllowsMockWrite = !targetIs13001 && (args.allowWrite || activeStep?.allowWrite === true);
    if (stepAllowsMockWrite) {
      await route.continue();
      return;
    }
    blockedWrites += 1;
    await route.fulfill({
      status: 403,
      contentType: 'application/json',
      body: JSON.stringify({ code: 'walk_write_blocked', message: `Blocked ${method} ${req.url()}` }),
    });
  });

  const startedAt = new Date().toISOString();
  const results = [];
  for (let i = 0; i < steps.length; i += 1) {
    const step = steps[i];
    activeStep = step;
    const t0 = Date.now();
    try {
      const data = await runStep(page, step, i, { base: args.base, outDir });
      const entry = { index: i, id: step.id ?? null, name: step.name ?? null, type: step.type, status: 'pass', durationMs: Date.now() - t0, data };
      if (data?.screenshot) entry.screenshot = data.screenshot;
      results.push(entry);
    } catch (err) {
      results.push({
        index: i,
        id: step.id ?? null,
        name: step.name ?? null,
        type: step.type,
        status: 'fail',
        durationMs: Date.now() - t0,
        error: err instanceof Error ? err.message : String(err),
      });
    }
  }
  activeStep = null;
  await browser.close();

  const passed = results.filter((r) => r.status === 'pass').length;
  const failed = results.length - passed;
  const report = {
    base: args.base,
    viewport: args.viewport,
    startedAt,
    finishedAt: new Date().toISOString(),
    summary: { total: results.length, passed, failed, blockedWrites },
    steps: results,
  };
  const resultPath = join(outDir, 'result.json');
  writeFileSync(resultPath, JSON.stringify(report, null, 2));
  const summaryLine = `walk.js [${args.viewport}] ${passed}/${results.length} passed, ${failed} failed, ${blockedWrites} writes blocked -> ${resultPath}`;
  console.log(summaryLine);
  return report;
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  runWalk().then((report) => {
    process.exit(report.summary.failed > 0 ? 1 : 0);
  }).catch((err) => {
    console.error(err);
    process.exit(2);
  });
}
