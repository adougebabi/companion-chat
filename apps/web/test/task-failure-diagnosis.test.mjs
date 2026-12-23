import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from './support/module-server.mjs';
import {fileURLToPath} from 'node:url';
import {proxy,snapshot,subscribe} from 'valtio/vanilla';
import {act,mountReact,installDOM} from './helpers/react-dom.mjs';
const env=installDOM(),vite=await createServer({root:fileURLToPath(new URL('../',import.meta.url)),envFile:false,appType:'custom',logLevel:'silent',server:{middlewareMode:true}});
test.after(async()=>{await vite.close();env.restore();});
const button=text=>[...document.querySelectorAll('button')].find(node=>node.textContent.trim()===text);
async function tab(v,label){await act(async()=>[...document.querySelectorAll('[role=tab]')].find(node=>node.textContent.trim().startsWith(label)).dispatchEvent(new window.MouseEvent('mousedown',{bubbles:true,button:0})));await v.flush();}
const attempts=[
 {capability:'conversation.reply',call_id:'reply-1',status:'handled',code:'invalid_arguments',attempt:1,detail:'required field "decision" is missing',model_call_id:'call-1',model_sequence:1},
 {capability:'conversation.reply',call_id:'reply-2',status:'failed',code:'direct_reply_decision_invalid',attempt:2,model_sequence:2},
 {capability:'conversation.reply',call_id:'reply-3',status:'handled',code:'invalid_arguments',attempt:3,detail:'unexpected argument field; use the published tool schema',model_sequence:3},
];
const task={task_id:'turn-task',kind:'cognition.processing',type:'cognition.processing',title:'cognition.processing',status:'failed',workflow_id:'',correlation_id:'turn:abc',created_at:'2026-12-04T00:00:00Z',runs:1,has_more_steps:false,steps:[],turn_id:'turn-1',reply_delivered:false,error_code:'direct_reply_arguments_unresolved',source:{error_code:'direct_reply_arguments_unresolved',turn_id:'turn-1',reply_delivered:false},
 failure_diagnosis:{stage:'termination',reason:'direct_reply_arguments_unresolved',iterations:3,tool_call_count:3,failed_tool_results:attempts,at:'2026-12-04T00:01:00Z'}};

test('failure diagnosis names the stop reason, failing step and each attempt in Chinese',async()=>{
 const {taskFailureDiagnosis,attemptDetailText,callToolProblems}=await vite.ssrLoadModule('/src/approved-ui/task-failure-presentation.mjs');
 const {taskFailureReason,taskRoundRecords}=await vite.ssrLoadModule('/src/approved-ui/task-presentation.mjs');
 const diagnosis=taskFailureDiagnosis(task);
 assert.equal(diagnosis.stop,'聊天回复连续多次没有通过校验，系统已停止重复尝试');
 assert.equal(diagnosis.title,'发送私聊消息');
 assert.equal(diagnosis.step,'发送私聊消息（conversation.reply）');
 assert.deepEqual(diagnosis.attempts.map(row=>[row.label,row.reason]),[['第 1 次尝试','参数校验不通过'],['第 2 次尝试','回复决定没有通过校验'],['第 3 次尝试','参数校验不通过']]);
 assert.equal(diagnosis.attempts[0].hint,'缺少必填字段 decision');
 assert.equal(diagnosis.attempts[2].hint,'包含工具未定义的字段');
 assert.equal(attemptDetailText('field "decision.reason" must not be empty'),'字段 decision.reason 不符合要求（must not be empty）');
 const reason=taskFailureReason(task);
 assert.match(reason,/^回复未发送：聊天回复连续多次没有通过校验/);
 assert.match(reason,/失败步骤：发送私聊消息/);
 assert.match(reason,/第 3 次尝试：参数校验不通过，包含工具未定义的字段/);
 assert.doesNotMatch(reason,/conversation\.reply|invalid_arguments/);
 // Without a recorded diagnosis the existing message is unchanged.
 assert.match(taskFailureReason({...task,failure_diagnosis:undefined}),/模型多次未能完成回复处理/);
 // A completed physical call whose Tool result was rejected is not shown as success.
 const call={status:'completed',sequence:1,tool_summaries:[{call_id:'reply-1',capability:'conversation.reply',status:'handled',error_code:'invalid_arguments',warning_code:'invalid_arguments',detail:'required field "decision" is missing'}]};
 assert.equal(callToolProblems(call)[0].reason,'参数校验不通过');
 assert.equal(taskRoundRecords([{ref:'a',data:call}])[0].status,'tool_failure');
 assert.equal(taskRoundRecords([{ref:'b',data:{...call,tool_summaries:[{call_id:'m',capability:'memory.search',status:'completed'}]}}])[0].status,'success');
});

test('task detail shows the diagnosis card, expandable raw error and flags rejected tool rounds',async()=>{
 const {default:Page}=await vite.ssrLoadModule('/src/react-app/pages/TaskDetailPage.tsx');
 const state=proxy({session:{actorId:'owner'},characters:[]});
 const calls=attempts.map((row,index)=>({kind:'model-runs',ref:'run-'+index,id:'run-'+index,occurred_at:`2026-12-04T00:00:0${index}Z`,data:{status:'completed',sequence:index+1,started_at:`2026-12-04T00:00:0${index}Z`,metrics:{run_id:'r'},role:'conversation',tool_summaries:[{call_id:row.call_id,capability:row.capability,status:row.status,error_code:row.code,detail:row.detail}]}}));
 const w={state,subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state),navigatePath(){},services:{operationsClient:{task:async()=>task},diagnosticsClient:{page:async()=>({items:calls,next_cursor:''})}}};
 const v=await mountReact(vite,Page,{workspace:w,props:{route:{feature:{params:{taskId:task.task_id}},query:new URLSearchParams()},embedded:true,surface:'diagnostic'}});
 try{
  await v.flush();
  const card=v.host.querySelector('[data-testid=task-failure-diagnosis]');
  assert.ok(card,'diagnosis card rendered');
  assert.match(card.textContent,/停止原因聊天回复连续多次没有通过校验/);
  assert.match(card.textContent,/失败步骤发送私聊消息（conversation\.reply）/);
  assert.match(card.textContent,/第 2 次尝试 · 回复决定没有通过校验/);
  assert.match(card.textContent,/原始错误：required field "decision" is missing/);
  await v.click(button('查看原始错误'));
  assert.match(card.textContent,/direct_reply_arguments_unresolved/);
  await tab(v,'模型调用');await v.flush();
  const rounds=[...v.host.querySelectorAll('[data-call-status]')].map(node=>node.getAttribute('data-call-status'));
  assert.deepEqual(rounds,['tool_failure','tool_failure','tool_failure']);
  assert.match(v.host.textContent,/3 次工具未通过/);
  assert.match(v.host.textContent,/已返回 · 工具未通过/);
  assert.doesNotMatch([...v.host.querySelectorAll('.replica-task-round-trigger')].map(node=>node.textContent).join(''),/成功/);
 }finally{await v.dispose();}
});

test('business surface keeps the readable diagnosis without raw codes',async()=>{
 const {default:Diagnosis}=await vite.ssrLoadModule('/src/react-app/shared/TaskFailureDiagnosis.tsx');
 const v=await mountReact(vite,Diagnosis,{props:{task,diagnostic:false}});
 try{
  assert.match(v.host.textContent,/失败步骤发送私聊消息/);
  assert.doesNotMatch(v.host.textContent,/conversation\.reply|invalid_arguments|required field|原始错误/);
  assert.equal(button('查看原始错误'),undefined);
 }finally{await v.dispose();}
});
