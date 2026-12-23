import test from 'node:test';
import assert from 'node:assert/strict';
import {pendingSummary} from '../src/v3/pending-presentation.mjs';
import {readFileSync} from 'node:fs';
import {chatContextText} from '../src/v3/chat-feedback.mjs';

test('chat context omits unknown values and labels a schedule as an arrangement',()=>{
 assert.equal(chatContextText(null),'');
 assert.equal(chatContextText({source:'schedule',activity:'看书',location:'书屋'}),'安排 · 看书 · 书屋');
 assert.equal(chatContextText({source:'event',activity:'看书',location:'书屋'}),'看书 · 书屋');
});

test('17 service failures and one running request are not two actual human decisions',()=>{
 const groups=[{kind:'capability',count:1,status:'ok'},{kind:'persona_proposal',count:1,status:'ok'},{kind:'studio_apply',count:0,status:'ok'},{kind:'owner_request',count:1,status:'ok'},{kind:'failed_task',count:17,status:'ok'}];
 assert.deepEqual(pendingSummary(groups),{attention:2,attentionKnown:true,progress:1,progressKnown:true,service:17,serviceKnown:true});
 assert.equal(pendingSummary(groups.map(g=>g.kind==='capability'?{...g,status:'failed'}:g)).attentionKnown,false);
});
function node(){const children=new Map();return {innerHTML:'',textContent:'',isConnected:true,querySelector(s){if(!children.has(s))children.set(s,node());return children.get(s);},querySelectorAll(){return [];}};}
test('default list shows sparse older records and excludes empty diary days without losing their cursor',async()=>{
 const source=readFileSync(new URL('../src/v3/proto/components/calendar-reading.js',import.meta.url),'utf8').replace(/^import .*;\s*$/gm,'').replaceAll('export function ','function ');
 const {mountCalendarReading}=Function('esc','Field','displayTimezone','store','errorMessage',source+';return {mountCalendarReading}') (String,()=>'',()=> 'Asia/Shanghai',{get:()=>({actorId:'owner'}),subscribe(){}},String);
 const el=node();let view;
 const dispose=mountCalendarReading(el,{scope:['role','diary'],initialMode:'list',read:async()=>({items:[{id:'old',date:'2025-01-01',body:'她的旧日记'},{id:'empty',date:'2026-10-23',body:''}],next_cursor:'older'}),dateOf:r=>r.date,visible:r=>!!r.body,render:r=>r.body,onView:v=>view=v});
 await new Promise(resolve=>setImmediate(resolve));assert.match(el.querySelector('[data-papers]').innerHTML,/她的旧日记/);assert.doesNotMatch(el.querySelector('[data-papers]').innerHTML,/empty/);assert.equal(view.month,'');assert.equal(el.querySelector('[data-reading-more]').hidden,false);dispose();
});

test('reading empty states distinguish onboarding, active filters and uncovered dates',async()=>{
 const source=readFileSync(new URL('../src/v3/proto/components/calendar-reading.js',import.meta.url),'utf8').replace(/^import .*;\s*$/gm,'').replaceAll('export function ','function ');
 const {mountCalendarReading}=Function('esc','Field','displayTimezone','store','errorMessage',source+';return {mountCalendarReading}')(String,()=>'',()=> 'Asia/Shanghai',{get:()=>({actorId:'owner'}),subscribe(){}},String);
 for(const scenario of ['new','filtered','uncovered']){
  const el=node(),stop=mountCalendarReading(el,{scope:[scenario],initialMode:'list',initialDate:scenario==='uncovered'?'2025-01-01':'',filtered:scenario==='filtered',emptyText:'新手空态',read:async()=>({items:scenario==='uncovered'?[{id:'recent',date:'2026-10-23'}]:[],next_cursor:scenario==='uncovered'?'older':''}),dateOf:r=>r.date,render:()=>''});
  await new Promise(resolve=>setImmediate(resolve));const html=el.querySelector('[data-papers]').innerHTML;
  assert.match(html,scenario==='new'?/新手空态/:scenario==='filtered'?/当前筛选没有已载入/:/尚未读到这个日期范围/);if(scenario!=='new')assert.doesNotMatch(html,/新手空态/);stop();
 }
});
