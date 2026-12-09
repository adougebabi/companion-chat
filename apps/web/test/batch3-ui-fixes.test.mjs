import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { fileURLToPath } from 'node:url';
import { createServer } from './support/module-server.mjs';
import { installDOM } from './helpers/react-dom.mjs';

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

const { formatChineseInstant } = await load('lib/instant.ts');
const { promiseWindowLabel } = await load('approved-ui/promise-presentation.mjs');
const { timezoneOptions } = await load('v3/presentation-time.mjs');
const { creationPreviewLabel, creationPreviewLabeler } = await load('react-app/shared/CreationPreviewValue.jsx');

test('T-361 & T-363: formatChineseInstant and promiseWindowLabel include year and full-width Beijing label', () => {
  assert.equal(formatChineseInstant('2026-10-13T01:00:00Z'), '2026年10月13日 09:00（北京时间）');
  assert.equal(formatChineseInstant('2026-10-13T01:00:00Z', { includeSeconds: true }), '2026年10月13日 09:00:00（北京时间）');
  const win = promiseWindowLabel('2026-12-08T01:00:00Z', '2026-12-08T02:30:00Z');
  assert.match(win, /^2026年12月8日/);
});

test('T-362: timezoneOptions provide Chinese city labels and Combobox uses substring matching', () => {
  const options = timezoneOptions();
  const sred = options.find((o) => o.value === 'Asia/Srednekolymsk');
  const rio = options.find((o) => o.value === 'America/Rio_Branco');
  assert.ok(sred && !/Srednekolymsk/.test(sred.label));
  assert.ok(rio && !/Rio Branco/.test(rio.label));

  const combobox = fs.readFileSync(
    new URL('../src/react-app/shared/Combobox.tsx', import.meta.url),
    'utf8',
  );
  assert.match(combobox, /<Command filter=\{filterOption\}>/);
});

test('T-358 & T-357: unknown keys do not expose raw English names and array item add labels use groupLabel', () => {
  assert.equal(creationPreviewLabel('keep'), '保留方式');
  assert.equal(creationPreviewLabel('hometown vibe'), '家乡氛围');
  assert.equal(creationPreviewLabel('family_ties'), '家庭关系');
  assert.equal(creationPreviewLabel('completely_unknown_field_xyz', 2), '其他设定 · 补充扩展项 3');

  const editor = fs.readFileSync(
    new URL('../src/react-app/shared/CreationStructureEditor.jsx', import.meta.url),
    'utf8',
  );
  assert.match(editor, /\^第\\s\*\\d\+\\s\*项\$/);
  assert.match(editor, /groupLabel=\{template \? template\[0\] : labelFor\(field\)\}/);
});

test('T-359 & T-360: TimeField scrolls selected option into view and ManagementPage marks overnight quietEnd', () => {
  const timeField = fs.readFileSync(
    new URL('../src/react-app/shared/TimeField.tsx', import.meta.url),
    'utf8',
  );
  const mgmtView = fs.readFileSync(
    new URL('../src/react-app/views/ManagementPage.jsx', import.meta.url),
    'utf8',
  );
  assert.match(timeField, /scrollIntoView\(\{\s*block:\s*"center",\s*inline:\s*"nearest"\s*\}\)/);
  assert.match(mgmtView, /nextDay=\{Boolean\(\s*view\.quiet\.value\.start\s*&&/);
});

test('T-371, T-377 & T-381: timezone labels have no ASCII letters, support modern city aliases, and fallback numbering starts at 1', () => {
  const opts = timezoneOptions();
  assert.equal(opts.filter((o) => /[A-Za-z]/.test(o.label)).length, 0);
  for (const query of ['Kolkata', 'Beijing', 'Delhi', 'Kyiv', 'Ho Chi Minh', 'Yangon', 'Kathmandu', 'Mumbai', 'Nuuk', '乌鲁木齐']) {
    const hit = opts.find((o) => (o.label + ' ' + o.keywords).toLowerCase().includes(query.toLowerCase()));
    assert.ok(hit, `expected timezone search hit for ${query}`);
    assert.doesNotMatch(hit.label, /[A-Za-z]/);
  }
  const labelFor = creationPreviewLabeler();
  assert.equal(labelFor('style'), '风格');
  assert.equal(labelFor('fit'), '版型');
  assert.equal(labelFor('completely_unknown_field_xyz'), '其他设定 · 补充扩展项 1');
});

test('T-381: CreationStructureEditor numbers unknown fields from 1 even after known fields', async () => {
  const { default: CreationStructureEditor } = await load('react-app/shared/CreationStructureEditor.jsx');
  const { installDOM, mountReact } = await import('./helpers/react-dom.mjs');
  const env = installDOM();
  try {
    const v = await mountReact(vite, CreationStructureEditor, {
      props: {
        field: 'profiles',
        value: [{ id: 'p1', name: '小禾', extra_sample: '测试值' }],
        onChange() {},
      },
    });
    try {
      assert.match(v.host.textContent, /其他设定 · 补充扩展项 1/);
      assert.doesNotMatch(v.host.textContent, /其他设定 · 补充扩展项 3/);
    } finally {
      await v.dispose();
    }
  } finally {
    env.restore();
  }
});
