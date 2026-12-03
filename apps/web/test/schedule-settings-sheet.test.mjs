import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from './support/module-server.mjs';
import {fileURLToPath} from 'node:url';
import {act,installDOM,mountReact} from './helpers/react-dom.mjs';
import {nativeScheduleWorkspace} from './support/native-schedule-workspace.mjs';
const env=installDOM(),vite=await createServer({root:fileURLToPath(new URL('../',import.meta.url)),appType:'custom',logLevel:'silent',server:{middlewareMode:true}});
test.after(async()=>{await vite.close();env.restore();});
const {default:Page}=await vite.ssrLoadModule('/src/react-app/pages/SchedulePage.jsx'),{approvedRoute}=await vite.ssrLoadModule('/src/approved-ui/routing.mjs');
const change=async(v,label)=>{await act(async()=>[...v.host.querySelectorAll('[role=tab]')].find(node=>node.textContent.trim().startsWith(label)).dispatchEvent(new window.MouseEvent('mousedown',{bubbles:true,button:0})));await v.flush();};

for(const section of ['promises','intentions','upcoming'])test('old '+section+' links reach the native promise tab without mounting an old page',async()=>{
 const f=nativeScheduleWorkspace(),route=approvedRoute('#/c/A/life/schedule/planning?section='+section+'&date='+f.date),v=await mountReact(vite,Page,{workspace:f.workspace,props:{route}});
 try{assert.equal(route.feature,undefined);assert.equal(v.host.querySelector('[role=tab][aria-selected=true]').textContent,'约定与意向');assert.ok(v.host.querySelector('[data-testid=promise-workspace]'));assert.equal(v.host.querySelector('[data-schedule-section]'),null);assert.equal(document.querySelector('[role=dialog]'),null);assert.doesNotMatch(v.host.textContent,/undefined|active_profile_id|context_revision|接下来几天/);}finally{await v.dispose();}
});

test('native tabs retain the selected date and do not recreate the retired seven-day workspace',async()=>{
 const calls=[],f=nativeScheduleWorkspace({life:{schedules:async(_id,query)=>{calls.push(query);return {timezone:'Asia/Shanghai',today:'2030-01-02',from:query.from,to:query.to,days:[{local_date:query.from,schedule:null}]};}}});
 const v=await mountReact(vite,Page,{workspace:f.workspace,props:{route:approvedRoute('#/c/A/life/schedule?date='+f.date)}});
 try{for(const label of ['约定与意向','生活倾向','调整建议','日程时间线']){await change(v,label);assert.ok(v.host.querySelector('[role=tab][aria-selected=true]').textContent.startsWith(label));assert.match(f.moves.at(-1),/date=2030-01-02/);}assert.ok(calls.length);assert.ok(calls.every(query=>query.from===query.to));assert.equal(document.querySelector('[role=dialog]'),null);}finally{await v.dispose();}
});

test('today and habits aliases still retain dates, source context and their native tabs',()=>{
 for(const [section,tab] of [['today','timeline'],['habits','habits']]){const route=approvedRoute('#/c/A/life/schedule/planning?section='+section+'&date=2030-01-03&returnTo=%23%2Finbox');assert.equal(route.query.get('tab'),tab);assert.equal(route.query.get('date'),'2030-01-03');assert.equal(route.query.get('returnTo'),'#/inbox');assert.equal(approvedRoute(route.redirectHash).redirectHash,undefined);}
});

test('archived characters retain reading while proposal admission is disabled',async()=>{
 const f=nativeScheduleWorkspace({status:'archived'}),v=await mountReact(vite,Page,{workspace:f.workspace,props:{route:approvedRoute('#/c/A/life/schedule?tab=promises&date='+f.date)}});
 try{const propose=[...v.host.querySelectorAll('button')].find(node=>node.textContent==='和她约定');assert.equal(propose.disabled,true);assert.match(v.host.textContent,/只供阅读/);assert.ok(v.host.querySelector('[data-testid=promise-workspace]'));}finally{await v.dispose();}
});
