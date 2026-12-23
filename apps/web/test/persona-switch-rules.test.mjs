import test from 'node:test';
import assert from 'node:assert/strict';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import {
  SWITCH_KIND_SCENE, SWITCH_KIND_SCHEDULE, describeSwitchRule, finalizeSwitchRules, newSwitchRule,
  setSwitchRuleKind, switchProfilesOf, switchRulesOf, validateSwitchRules, withSwitchRules,
} from '../src/approved-ui/persona-switch-rules.mjs';
import PersonaSwitchRulesEditor, { PersonaSwitchRulesSummary } from '../src/react-app/shared/PersonaSwitchRulesEditor.jsx';

const system = {
  profiles: [{ id: 'day', name: '白天' }, { id: 'night', name: '夜晚' }],
  switching: { cooldown_seconds: 600, rules: [
    { id: 'clock', kind: SWITCH_KIND_SCHEDULE, condition: '', schedule: { start: '18:00', end: '08:00' }, source_profile_id: 'day', target_profile_id: 'night', enabled: true },
    { id: 'mall', kind: SWITCH_KIND_SCENE, condition: '去商场', target_profile_id: 'night' },
  ] },
};
const profiles = switchProfilesOf(system);

test('rules are read from both declared shapes and written back without losing switching fields', () => {
  assert.equal(switchRulesOf(system).length, 2);
  assert.deepEqual(switchRulesOf({ switching: [{ id: 'a' }, null] }), [{ id: 'a' }]);
  assert.deepEqual(switchRulesOf({}), []);
  assert.deepEqual(withSwitchRules(system.switching, []), { cooldown_seconds: 600, rules: [] });
  assert.deepEqual(withSwitchRules([{ id: 'legacy' }], []), { rules: [] });
});

test('rules read as one Chinese line with persona names', () => {
  assert.equal(describeSwitchRule(system.switching.rules[0], profiles), '定时：每天 18:00–08:00（跨夜） → 切到 夜晚 · 仅从 白天');
  assert.equal(describeSwitchRule(system.switching.rules[1], profiles), '场景：去商场 → 切到 夜晚');
  assert.equal(describeSwitchRule({ condition: '旧规则', target_profile_id: 'night', enabled: false }, profiles), '已停用 · 场景：旧规则 → 切到 夜晚');
});

test('validation mirrors what Core can execute', () => {
  assert.deepEqual(validateSwitchRules(system.switching.rules, profiles), []);
  const problems = validateSwitchRules([
    { id: 'a', kind: SWITCH_KIND_SCHEDULE, schedule: { start: '18:00', end: '18:00' }, target_profile_id: 'night' },
    { id: 'a', kind: SWITCH_KIND_SCHEDULE, schedule: { start: '6点', end: '08:00' }, target_profile_id: 'night' },
    { id: 'c', kind: SWITCH_KIND_SCENE, condition: ' ', target_profile_id: 'ghost' },
    { id: 'd', condition: 'x', source_profile_id: 'night', target_profile_id: 'night' },
    { id: 'e', kind: 'turn_takeover', condition: 'x', target_profile_id: 'night' },
  ], profiles).map((problem) => problem.message);
  assert.ok(problems.some((m) => m.startsWith('第 1 条') && m.includes('不能相同')));
  assert.ok(problems.some((m) => m.startsWith('第 2 条') && m.includes('重复')));
  assert.ok(problems.some((m) => m.startsWith('第 2 条') && m.includes('HH:MM')));
  assert.ok(problems.some((m) => m.startsWith('第 3 条') && m.includes('不在人格档案')));
  assert.ok(problems.some((m) => m.startsWith('第 3 条') && m.includes('写明条件')));
  assert.ok(problems.some((m) => m.startsWith('第 4 条') && m.includes('不能相同')));
  assert.ok(problems.some((m) => m.startsWith('第 5 条') && m.includes('定时或场景')));
});

test('new rules, kind changes and saving keep rules executable', () => {
  const added = newSwitchRule(SWITCH_KIND_SCHEDULE, system.switching.rules, profiles);
  assert.equal(added.kind, SWITCH_KIND_SCHEDULE);
  assert.deepEqual(added.schedule, { start: '18:00', end: '08:00' });
  assert.equal(added.target_profile_id, 'night');
  assert.notEqual(added.id, 'clock');
  const scene = setSwitchRuleKind(added, SWITCH_KIND_SCENE);
  assert.equal(scene.schedule, undefined);
  assert.deepEqual(setSwitchRuleKind(system.switching.rules[0], SWITCH_KIND_SCHEDULE).schedule, { start: '18:00', end: '08:00' });
  const [clock, mall] = finalizeSwitchRules(system.switching.rules);
  assert.equal(clock.condition, '每天 18:00-08:00');
  assert.equal(mall.condition, '去商场');
});

test('summary and editor render readable rules and the add actions', () => {
  const summary = renderToStaticMarkup(React.createElement(PersonaSwitchRulesSummary, { rules: switchRulesOf(system), profiles }));
  assert.match(summary, /定时：每天 18:00–08:00/);
  assert.match(summary, /场景：去商场/);
  assert.match(renderToStaticMarkup(React.createElement(PersonaSwitchRulesSummary, { rules: [], profiles })), /尚未设置切换规则/);
  const editor = renderToStaticMarkup(React.createElement(PersonaSwitchRulesEditor, { rules: switchRulesOf(system), profiles, onChange() {} }));
  assert.match(editor, /开始时间/);
  assert.match(editor, /添加定时切换/);
  assert.match(editor, /添加场景切换/);
  assert.doesNotMatch(editor, /role="alert"/);
  const invalid = renderToStaticMarkup(React.createElement(PersonaSwitchRulesEditor, { rules: [{ id: 'x', kind: SWITCH_KIND_SCENE, condition: '', target_profile_id: 'night' }], profiles, onChange() {} }));
  assert.match(invalid, /场景切换需要写明条件/);
});
