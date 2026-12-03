import assert from 'node:assert/strict';
import test from 'node:test';
import {acceptancePath} from '../src/v3/mock-navigation.mjs';
import {approvedRoute} from '../src/approved-ui/routing.mjs';
test('System One bookmarks resolve to current React configuration and diagnostic pages',()=>{
 const setting=approvedRoute('#'+acceptancePath('/settings','?section=system_one'));
 assert.equal(setting.page,'管理中心');assert.equal(setting.query.get('section'),'高级');
 const diagnostic=approvedRoute('#'+acceptancePath('/diagnostics','?section=system-one-decisions'));
 assert.equal(diagnostic.page,'管理中心');assert.equal(diagnostic.feature.params.section,'system_one');
 assert.equal(approvedRoute('#/diag/system-one?legacy=1').removed,true);
});

test('old decision bookmarks resolve to the canonical sections',()=>{
 assert.equal(approvedRoute('#/settings/kev').query.get('section'),'高级');
 assert.equal(approvedRoute('#/settings?section=kev').query.get('section'),'高级');
 assert.equal(approvedRoute('#/diag/kev').feature.params.section,'system_one');
 assert.equal(approvedRoute('#/diagnostics?section=kev-decisions').feature.params.section,'system_one');
});
