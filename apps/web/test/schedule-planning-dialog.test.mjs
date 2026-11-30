import test from 'node:test';
import assert from 'node:assert/strict';
import {fileURLToPath} from 'node:url';
import {createServer} from './support/module-server.mjs';
import {act,installDOM,mountReact} from './helpers/react-dom.mjs';
import {nativeScheduleWorkspace} from './support/native-schedule-workspace.mjs';
const env=installDOM(),vite=await createServer({root:fileURLToPath(new URL('../',import.meta.url)),appType:'custom',logLevel:'silent',server:{middlewareMode:true}});
test.after(async()=>{await vite.close();env.restore();});
const {default:Page}=await vite.ssrLoadModule('/src/react-app/pages/SchedulePage.jsx');
const button=(root,text)=>[...root.querySelectorAll('button')].find(node=>node.textContent.trim()===text);
const raw={revision:82,source_ref:'private-source',idempotency_key:'private-key',metrics:{trace:'private-trace'},note:null};
const date='2030-01-02',suggestion={...raw,id:'private-suggestion',fluctlight_id:'A',kind:'schedule_item_suggestion',status:'pending',payload:{activity:'改到下午去花店'},decision_reason:'先等她确认时间。'};
async function mount(t,{requests,items=[]}={}){
 const schedule={id:'schedule-A',revision:1,local_date:date,timezone:'Asia/Shanghai',items},f=nativeScheduleWorkspace({date,life:{requests:requests||(()=>Promise.reject(Error('此操作尚未连接真实服务：life.requests。'))),request:async()=>suggestion,schedules:async(_id,query)=>({timezone:'Asia/Shanghai',today:date,from:query.from,days:[{local_date:query.from,schedule}]})}});
 const v=await mountReact(vite,Page,{workspace:f.workspace,props:{route:{query:new URLSearchParams({tab:'suggestions',date})}}});t.after(()=>v.dispose());
 const tab=async name=>{await act(async()=>[...v.host.querySelectorAll('[role=tab]')].find(node=>node.textContent.trim().startsWith(name)).dispatchEvent(new window.MouseEvent('mousedown',{bubbles:true,button:0})));await v.flush();};
 return {...v,tab};
}
const visibleText=node=>{const copy=node.cloneNode(true);copy.querySelectorAll('[hidden],[data-state="closed"]').forEach(child=>child.remove());return copy.textContent;};
async function assertDownload(v,dialog,title,value){
 await v.click(button(dialog,title));const captured=[],create=URL.createObjectURL,revoke=URL.revokeObjectURL,click=window.HTMLAnchorElement.prototype.click;
 URL.createObjectURL=blob=>{captured.push(blob);return 'blob:fictional-download';};URL.revokeObjectURL=()=>{};window.HTMLAnchorElement.prototype.click=()=>{};
 try{await v.click(button(dialog,'下载原始记录'));assert.equal(captured.length,1);assert.deepEqual(JSON.parse(await captured[0].text()),value);}finally{URL.createObjectURL=create;URL.revokeObjectURL=revoke;window.HTMLAnchorElement.prototype.click=click;}
}

for(const item of [
 {name:'空结果',settle:resolve=>resolve({items:[],next_cursor:''}),expected:'还没有读到日程调整建议'},
 {name:'有建议',settle:resolve=>resolve({items:[suggestion],next_cursor:''}),expected:'改到下午去花店',record:true},
 {name:'读取报错',settle:(_resolve,reject)=>reject(Error('private-error')),expected:'日程建议暂时无法读取',failure:true},
 {name:'服务返回404',settle:(_resolve,reject)=>reject(Object.assign(Error('private-endpoint'),{status:404})),expected:'当前服务未提供日程调整建议',failure:true},
 {name:'返回格式错误',settle:resolve=>resolve({message:'private-response'}),expected:'日程调整建议返回格式不正确',failure:true},
])test('native suggestions settle while another tab is selected: '+item.name,async t=>{
 let resolve,reject,calls=0;const pending=new Promise((yes,no)=>{resolve=yes;reject=no;}),v=await mount(t,{requests:()=>{calls++;return pending;}});
 assert.match(v.host.textContent,/正在读取日程建议/);await v.tab('生活倾向');await act(async()=>item.settle(resolve,reject));await v.tab('调整建议');assert.equal(calls,1);assert.match(v.host.textContent,new RegExp(item.expected));assert.doesNotMatch(v.host.textContent,/正在读取日程建议|private-source|private-key|private-trace|private-response/);
 if(item.failure){assert.ok(button(v.host,'重新读取建议'));assert.ok(v.host.querySelector('[role=alert]'));}
 if(item.record){assert.match(v.host.textContent,/先等她确认时间/);await v.click(button(v.host,'查看建议进度与结果'));const d=document.querySelector('[role=dialog]');await assertDownload(v,d,'原请求与运行记录',suggestion);}
});

test('unregistered suggestions remain an honest readable failure and can retry the original read',async t=>{
 const v=await mount(t);assert.match(v.host.textContent,/当前服务未提供日程调整建议/);assert.doesNotMatch(v.host.textContent,/life\.requests|正在读取日程建议/);assert.ok(button(v.host,'重新读取建议'));
});
test('a malformed suggestion page retries into its native list without remounting the page',async t=>{
 let calls=0;const v=await mount(t,{requests:async()=>++calls===1?{message:'private-response'}:{items:[suggestion],next_cursor:''}});
 assert.match(v.host.textContent,/日程调整建议返回格式不正确/);await v.click(button(v.host,'重新读取建议'));assert.equal(calls,2);assert.equal(v.host.querySelector('[role=alert]'),null);assert.match(v.host.textContent,/改到下午去花店/);
});
test('the retained native timeline keeps unplanned summaries, actual times and original records',async t=>{
 const fallback={...raw,id:'private-item',activity:'默认未安排',status:'planned',scene:'未安排',start_at:date+'T00:00:00+08:00',end_at:'2030-01-03T00:00:00+08:00'},business={...fallback,id:'private-duty',activity:'夜间值班',location:'值班室',scene:'轮值',action_status:'completed'};
 const v=await mount(t,{requests:async()=>({items:[],next_cursor:''}),items:[fallback,business]});await v.tab('日程时间线');const unplanned=[...v.host.querySelectorAll('button')].find(node=>node.textContent.includes('这一天还没有安排'));assert.ok(unplanned);assert.equal(unplanned.querySelector('time'),null);assert.doesNotMatch(visibleText(unplanned),/默认未安排|00:00|计划未安排|没有安排计划/);
 await v.click(unplanned);let d=document.querySelector('[role=dialog]');assert.doesNotMatch(visibleText(d),/默认未安排|00:00|地点未记录|场景未记录/);await assertDownload(v,d,'原始日程记录（诊断）',fallback);await v.click(button(d,'关闭'));
 const duty=[...v.host.querySelectorAll('button')].find(node=>node.textContent.includes('夜间值班'));assert.ok(duty);assert.match(duty.textContent,/夜间值班.*值班室/s);await v.click(duty);d=document.querySelector('[role=dialog]');assert.match(visibleText(d),/已完成/);assert.match(visibleText(d),/轮值/);assert.match(visibleText(d),/2030-01-02.*2030-01-03/s);
});
