import test from 'node:test';
import assert from 'node:assert/strict';
import {activeChatFixture as fixture} from './support/active-chat.mjs';
import {act} from './helpers/react-dom.mjs';
test('React chat opens the selected conversation and retains drafts while rendering original attachments',async()=>{
 const f=await fixture();try{
  assert.match(f.view.host.querySelector('.companion-composer-bottom > span').textContent,/回车键发送/);
  assert.doesNotMatch(f.view.host.querySelector('.companion-composer-bottom > span').textContent,/Enter|Shift/);
  assert.deepEqual(f.calls[0],['open','role',true]);const field=f.view.host.querySelector('textarea');await f.view.input(field,'未提交的草稿');
  await f.update(()=>{f.store.messages=[{id:'answer',kind:'assistant',text:'原始正文 <tag>',createdAt:'2026-10-26T04:00:00Z',attachmentRefs:['real-asset']}];});
  assert.equal(field.value,'未提交的草稿');assert.match(f.view.host.innerHTML,/原始正文 &lt;tag&gt;/);assert.match(f.view.host.innerHTML,/\/api\/media\/real-asset/);
  assert.equal(f.button('回复设置'),undefined);assert.equal(field.value,'未提交的草稿');
 }finally{await f.dispose();}
});
test('React chat accepts one follow-up during an observed reply without clearing a newer draft',async()=>{
 const f=await fixture();try{
  await f.update(()=>{f.store.sending=true;f.store.messages=[{id:'pending',kind:'user',text:'第一条',turnId:'turn-one',turnStatus:'running',createdAt:new Date().toISOString()}];});
  const field=f.view.host.querySelector('textarea');await f.view.input(field,'再补充一句');
  const send=f.button('追加消息');assert.ok(send);assert.equal(send.disabled,false);
  await f.view.click(send);assert.deepEqual(f.calls.at(-1),['send','再补充一句']);
  await f.update(()=>{f.store.queuedTurn={conversationId:'conversation',fluctlightId:'role',messageId:'queued',text:'再补充一句',turnId:'queued-turn',idempotencyKey:'queued-key',attachmentRefs:[],createdAt:new Date().toISOString()};});
  await f.view.input(field,'下一条草稿');assert.equal(f.button('回应中').disabled,true);assert.equal(field.value,'下一条草稿');
 }finally{await f.dispose();}
});
test('React ignores repeated submission of the same draft revision while preserving later edits',async()=>{
 const f=await fixture();let finishFirst;try{
  let count=0;Object.defineProperty(f.store,'send',{configurable:true,value:async(text,_a,_b,accepted)=>{
   f.calls.push(['send',text]);count++;
   if(count===1){f.store.sending=true;await new Promise(resolve=>finishFirst=()=>{accepted();resolve();});}
   else accepted();
  }});
  const field=f.view.host.querySelector('textarea');await f.view.input(field,'同一草稿');await f.view.click(f.button('发送'));
  await f.view.flush();
  await act(async()=>field.dispatchEvent(new window.KeyboardEvent('keydown',{key:'Enter',bubbles:true})));
  assert.equal(f.calls.filter(call=>call[0]==='send').length,1);
  await f.view.input(field,'新的补充');await f.view.click(f.button('追加消息'));
  assert.deepEqual(f.calls.filter(call=>call[0]==='send').map(call=>call[1]),['同一草稿','新的补充']);
  await f.view.input(field,'同一草稿');await act(async()=>finishFirst());await f.view.flush();
  assert.equal(field.value,'同一草稿','late acceptance must not clear a later edit with identical text');
 }finally{await f.dispose();}
});
test('React stop button follows cancellation authority and delegates to the original controller',async()=>{
 const f=await fixture();let allowed=false;try{
  Object.defineProperty(f.store,'canCancel',{configurable:true,get:()=>allowed});
  await f.update(()=>{f.store.sending=true;f.store.attemptStartedAt=Date.now()-120000;f.store.messages=[{id:'pending',kind:'user',text:'等待',turnId:'turn-real',turnStatus:'running',createdAt:new Date(Date.now()-120000).toISOString()}];});
  assert.equal(f.button('停止本次生成'),undefined);await f.update(()=>{allowed=true;f.store.messages=[...f.store.messages];});
  assert.ok(f.button('停止本次生成'));await f.view.click(f.button('停止本次生成'));assert.deepEqual(f.calls.at(-1),['cancel']);
 }finally{await f.dispose();}
});
test('React failed-message retry and status reading preserve the original record identity',async()=>{
 const f=await fixture();try{
  const message={id:'original-user-message',kind:'user',text:'原消息',turnId:'original-turn',turnStatus:'failed',turnRetryable:true,turnErrorCode:'provider_http_error',createdAt:new Date().toISOString(),attachmentRefs:[]};
  await f.update(()=>{f.store.messages=[message];});await f.view.click(f.button('重试原回应'));assert.deepEqual(f.calls.at(-1),['retry','original-user-message']);
  await f.update(()=>{f.store.messages=[{...message,turnRetryable:false}];});await f.view.click(f.button('查看状态'));assert.deepEqual(f.calls.at(-1),['status',true]);
 }finally{await f.dispose();}
});
test('a failed turn waiting for safe retry has one feedback and never appears to be typing',async()=>{
 const f=await fixture();try{
  await f.update(()=>{
   f.store.attemptStartedAt=Date.now()-31000;
   f.store.messages=[{id:'failed-user',kind:'user',text:'原消息',turnId:'failed-turn',idempotencyKey:'failed-key',turnStatus:'failed',turnRetryable:false,turnErrorCode:'agent_run_failed',createdAt:new Date().toISOString(),attachmentRefs:[]}];
   f.store.syncServerTurnState();
  });
  assert.equal(f.store.hasSettlingTurn,true);
  assert.doesNotMatch(f.view.host.textContent,/正在输入|还在想/);
  assert.equal(f.button('回应中'),undefined);
  assert.ok(f.button('等待结束'));
  assert.equal(f.view.host.querySelectorAll('[data-feedback-kind]').length,1);
  assert.ok(f.button('查看状态'));
  assert.equal(f.button('重试原回应'),undefined);
  assert.equal(f.view.host.querySelector('button[aria-label="停止本次生成"]'),null);
 }finally{await f.dispose();}
});
test('a historical non-retryable failure does not make a later completed turn busy',async()=>{
 const f=await fixture();try{
  await f.update(()=>{f.store.messages=[
   {id:'old',kind:'user',text:'旧消息',turnId:'old-turn',turnStatus:'failed',turnRetryable:false,turnErrorCode:'agent_run_failed',createdAt:new Date().toISOString()},
   {id:'new',kind:'user',text:'新消息',turnId:'new-turn',turnStatus:'completed',createdAt:new Date().toISOString()},
  ];});
  assert.equal(f.store.hasSettlingTurn,false);
  assert.doesNotMatch(f.view.host.textContent,/正在输入|还在想/);
 }finally{await f.dispose();}
});
test('an unconfirmed cancellation stays visible while the original turn is still running',async()=>{
 const f=await fixture();try{
  Object.defineProperty(f.store,'canCancel',{configurable:true,get:()=>true});
  Object.defineProperty(f.store,'cancel',{configurable:true,value:async()=>{f.store.error='取消请求结果尚未确认，请刷新进度核对。原消息已保留。';}});
  await f.update(()=>{f.store.messages=[{id:'original-user',kind:'user',text:'保留的原消息',turnId:'original-turn',turnStatus:'running',createdAt:new Date().toISOString()}];});
  await f.view.click(f.button('停止本次生成'));await f.view.flush();
  const alert=f.view.host.querySelector('[role=alert]');assert.match(alert.textContent,/取消请求结果尚未确认，请刷新进度核对。原消息已保留。/);
  assert.ok(f.button('停止本次生成'));assert.equal(f.view.host.querySelectorAll('.companion-message.is-mine').length,1);assert.equal(f.button('重试原回应'),undefined);
  await f.view.click(f.button('重新读取'));assert.deepEqual(f.calls.at(-1),['status',true]);assert.equal(f.store.messages[0].turnStatus,'running');
 }finally{await f.dispose();}
});
test('React chat renders streaming deltas and replaces them with the committed reply without disturbing the draft',async()=>{
 const f=await fixture();try{const field=f.view.host.querySelector('textarea');await f.view.input(field,'下一句话的草稿');field.focus();field.setSelectionRange(2,4);await f.update(()=>{f.store.messages=[{id:'stream-current',kind:'assistant',text:'正在回应的第一段',createdAt:new Date().toISOString(),attachmentRefs:[]}];});assert.match(f.view.host.textContent,/正在回应的第一段/);await f.update(()=>{f.store.messages=[{...f.store.messages[0],text:'正在回应的第一段，继续增长。'}];});assert.match(f.view.host.textContent,/继续增长/);await f.update(()=>{f.store.messages=[{id:'committed-answer',kind:'assistant',text:'最终保存的回应',createdAt:new Date().toISOString(),attachmentRefs:[]}];});assert.doesNotMatch(f.view.host.textContent,/继续增长/);assert.match(f.view.host.textContent,/最终保存的回应/);assert.equal(f.view.host.querySelector('textarea'),field);assert.equal(field.value,'下一句话的草稿');assert.equal(field.selectionStart,2);assert.equal(field.selectionEnd,4);}finally{await f.dispose();}
});

test('React candidate preview is explicitly unverified plain text without fabricated attachments',async()=>{
 const f=await fixture();try{
  await f.update(()=>{f.store.activeTurnId='preview-turn';f.store.candidatePreview={candidateId:'candidate',text:'<img src="forged">候选正文',turnId:'preview-turn',conversationId:'conversation',fluctlightId:'role',reasoning:'hidden reasoning',attachmentRefs:['forged']};});
  const preview=f.view.host.querySelector('[data-candidate-preview]');
  assert.ok(preview);assert.match(preview.textContent,/生成预览 · 尚未核验/);assert.match(preview.textContent,/<img src="forged">候选正文/);
  assert.equal(preview.querySelector('img'),null);assert.doesNotMatch(preview.textContent,/hidden reasoning/);assert.equal(f.store.messages.length,0);
  await f.update(()=>{f.store.candidatePreview=null;f.store.messages=[{id:'committed',kind:'assistant',text:'正式结果',attachmentRefs:[]}];});
  assert.equal(f.view.host.querySelector('[data-candidate-preview]'),null);assert.match(f.view.host.textContent,/正式结果/);
  await f.update(()=>{f.store.candidatePreview={candidateId:'old',text:'别的回合',turnId:'old-turn',conversationId:'conversation',fluctlightId:'role'};});
  assert.equal(f.view.host.querySelector('[data-candidate-preview]'),null);
 }finally{await f.dispose();}
});
