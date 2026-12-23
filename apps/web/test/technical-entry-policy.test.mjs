import assert from 'node:assert/strict';
import {spawnSync} from 'node:child_process';
import {cpSync,copyFileSync,mkdirSync,mkdtempSync,rmSync,symlinkSync,writeFileSync,appendFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {fileURLToPath} from 'node:url';
import test from 'node:test';

test('both policy modes resolve real JSX and React factories across module boundaries',t=>{
 const web=fileURLToPath(new URL('..',import.meta.url));
 const root=mkdtempSync(join(tmpdir(),'technical-entry-policy-'));
 t.after(()=>rmSync(root,{recursive:true,force:true}));
 cpSync(join(web,'src'),join(root,'src'),{recursive:true});
 copyFileSync(join(web,'tsconfig.json'),join(root,'tsconfig.json'));
 symlinkSync(join(web,'node_modules'),join(root,'node_modules'),'dir');
 mkdirSync(join(root,'scripts'));
 for(const name of ['check-technical-entry-policy.mjs','technical-entry-components.mjs']){
  copyFileSync(join(web,'scripts',name),join(root,'scripts',name));
 }
 const dir=join(root,'src','policy-probe');mkdirSync(dir);
 const fixture=(name,source)=>writeFileSync(join(dir,name+'.tsx'),source);
 fixture('exports',`export {default as Raw,DeveloperDetails as Safe} from '@/react-app/shared/JsonDetails';
   export {default as Task} from '@/react-app/pages/TaskDetailPage';`);
 fixture('safe',`import {Safe} from './exports';export const Legal=()=> <Safe>readable</Safe>;
   export const create=()=>document.createElement('div');`);
 const run=mode=>spawnSync(process.execPath,['scripts/check-technical-entry-policy.mjs',...mode],{cwd:root,encoding:'utf8'});
 for(const mode of [[],['--legacy-only']]){
  const result=run(mode);assert.equal(result.status,0,result.stderr);
 }
 fixture('barrel',`import {Raw as Renamed} from './exports';export const Bad=()=> <Renamed/>;`);
 fixture('namespace',`import * as UI from './exports';export const Bad=()=> <UI.Raw/>;`);
 fixture('task-embed',`import {Task as Embedded} from './exports';export const Bad=()=> <Embedded surface="diagnostic"/>;`);
 fixture('lazy',`import {lazy} from 'react';const Delayed=lazy(()=>import('@/react-app/shared/JsonDetails'));export const Bad=()=> <Delayed/>;`);
 fixture('lazy-named',`import React from 'react';const Delayed=React.lazy(()=>import('./exports').then(m=>({default:m.Raw})));export const Bad=()=> <Delayed/>;`);
 fixture('factory',`import {createElement as h} from 'react';import * as UI from './exports';export const Bad=()=>h(UI.Raw,{});`);
 fixture('global-business-entry',`import Entry from '@/react-app/shared/OperationIssueEntry';export const Bad=()=> <Entry/>;`);
 fixture('unscoped-recovery-link',`export const Bad=()=> <a href="#/diag/recovery">排查记录</a>;`);
 fixture('legacy-jsx',`declare const RawRecordDownload: any; export const Bad=()=> <RawRecordDownload/>;`);
 appendFileSync(join(root,'src/react-app/shared/JsonDetails.tsx'),'\nexport function UnregisteredWrapper(){return <JsonDetails value={{}}/>;}\n');
 fixture('via-wrapper',`import {UnregisteredWrapper} from '@/react-app/shared/JsonDetails';export const Bad=()=> <UnregisteredWrapper/>;`);
 for(const mode of [[],['--legacy-only']]){
  const result=run(mode);assert.equal(result.status,1,result.stderr);
  for(const name of ['barrel','namespace','task-embed','lazy','lazy-named','factory','legacy-jsx','global-business-entry','unscoped-recovery-link']){
   assert.ok(result.stderr.includes('policy-probe/'+name+'.tsx:'),name+' '+result.stderr);
  }
  assert.match(result.stderr,/未登记的原件阅读组件：UnregisteredWrapper/);
  assert.doesNotMatch(result.stderr,/policy-probe\/safe\.tsx/);
 }
});
