import test from 'node:test';
import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import {existsSync,readFileSync,writeFileSync,rmSync,mkdirSync} from 'node:fs';
import {fileURLToPath} from 'node:url';

test('a browser configuration failure cannot pass by consuming an earlier successful report',()=>{
  const web=fileURLToPath(new URL('../',import.meta.url)),report=new URL('../test-results/ui-gate-report.json',import.meta.url),result=new URL('../test-results/ui-gate.json',import.meta.url);
  mkdirSync(new URL('../test-results/',import.meta.url),{recursive:true});
  const savedReport=existsSync(report)?readFileSync(report):null,savedResult=existsSync(result)?readFileSync(result):null;
  try{
    writeFileSync(report,JSON.stringify({stats:{startTime:'2020-01-01T00:00:00Z',expected:999,unexpected:0,skipped:0,flaky:0},suites:[],errors:[]}));
    const run=spawnSync(process.execPath,['scripts/ui-gate.mjs','--full'],{cwd:web,env:{...process.env,UI_GATE_WORKERS:'invalid'},encoding:'utf8',timeout:15000});
    assert.equal(run.status,2,run.stdout+run.stderr);
    const gate=JSON.parse(readFileSync(result,'utf8'));
    assert.equal(gate.status,'unverified');assert.equal(gate.stats,null);
    assert.doesNotMatch(run.stdout,/UI 质量门禁：通过/);
  }finally{
    if(savedReport)writeFileSync(report,savedReport);else rmSync(report,{force:true});
    if(savedResult)writeFileSync(result,savedResult);else rmSync(result,{force:true});
  }
});
