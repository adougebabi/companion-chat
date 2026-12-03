import test from 'node:test';
import assert from 'node:assert/strict';
import {JOURNEYS} from '../e2e/journeys/catalog.mjs';
import {journeyCoverage,journeyCatalogDigest} from '../e2e/support/journey-coverage.mjs';
const report=()=>({config:{metadata:{gitHead:'current',journeyCatalogDigest:journeyCatalogDigest()}},suites:[{specs:JOURNEYS.map(entry=>({title:'journey '+entry.id+': '+entry.area,tests:['phone-390','desktop-1440'].map(projectName=>({projectName,results:[{status:'passed'}]}))}))}]});
test('every primary journey requires executed passes on both PC and phone',()=>{
  const data=report();assert.equal(journeyCoverage(data,{head:'current'}).status,'pass');
  data.suites[0].specs[0].tests[0].results=[{status:'skipped'}];
  assert.deepEqual(journeyCoverage(data,{head:'current'}).missing,['phone-390:'+JOURNEYS[0].id]);
  data.suites[0].specs.pop();assert.equal(journeyCoverage(data,{head:'current'}).missing.length,3);
});
test('an old report or changed catalogue is not current journey evidence',()=>{
  const data=report();assert.equal(journeyCoverage(data,{head:'other'}).status,'unverified');
  data.config.metadata.journeyCatalogDigest='old';assert.equal(journeyCoverage(data,{head:'current'}).status,'unverified');
});
test('exploratory reuse of a frozen build cannot become final journey acceptance',()=>{
 const data=report();data.config.metadata.explorationOnly=true;assert.equal(journeyCoverage(data,{head:'current'}).status,'unverified');
});
