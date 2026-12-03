import test from 'node:test';
import assert from 'node:assert/strict';
import {activeChatFixture} from './support/active-chat.mjs';

const failed = (id) => ({id,kind:'user',text:'保留的原消息 '+id,turnId:'turn-'+id,idempotencyKey:'key-'+id,turnStatus:'failed',turnRetryable:true,turnErrorCode:'unmapped_failure',createdAt:'2026-11-26T02:00:00Z',attachmentRefs:[]});

test('closing a failed-turn notice preserves messages and stays closed after server refresh',async()=>{
  const f=await activeChatFixture();
  try{
    await f.update(()=>{f.store.messages=[failed('first'),failed('last')];f.store.syncServerTurnState();});
    const close=f.view.host.querySelector('button[aria-label="关闭本次提示"]');
    assert.ok(close,'failed-turn feedback must have a real dismiss action');
    await f.view.click(close);
    assert.equal(f.view.host.querySelectorAll('[data-feedback-kind="error"]').length,1);
    await f.update(()=>{f.store.messages=f.store.messages.map(row=>({...row}));f.store.syncServerTurnState();});
    assert.equal(f.view.host.querySelectorAll('[data-feedback-kind="error"]').length,1,'polling must not restore a dismissed historical error');
    assert.equal(f.store.messages.length,2);
    assert.equal(f.store.retryTurn.turnId,'turn-last','dismissing history must preserve another turn recovery');
  }finally{await f.dispose();}
});

test('streaming reply replaces the typing indicator and leaves the composer draft intact',async()=>{
  const f=await activeChatFixture();
  try{
    const field=f.view.host.querySelector('textarea');await f.view.input(field,'之后再发的草稿');
    await f.update(()=>{
      f.store.sending=true;f.store.activeTurnId='turn-current';
      f.store.messages=[{...failed('current'),turnStatus:'running'}, {id:'stream-current',kind:'assistant',text:'已经开始出现的回应',turnId:'turn-current',attachmentRefs:[]}];
    });
    assert.equal(f.view.host.querySelectorAll('.companion-typing').length,0,'a visible streaming reply must not keep a second typing bubble');
    assert.match(f.view.host.textContent,/已经开始出现的回应/);
    assert.equal(field.value,'之后再发的草稿');
  }finally{await f.dispose();}
});

test('retry progress belongs only to its original turn',async()=>{
  const f=await activeChatFixture();
  try{
    await f.update(()=>{f.store.messages=[failed('old'),failed('current')];f.store.syncServerTurnState();f.store.retrying=true;f.store.activeTurnId='turn-current';});
    const progress=[...f.view.host.querySelectorAll('[role="status"]')].filter(node=>node.textContent==='正在提交重试请求并等待回复');
    assert.equal(progress.length,1,'unrelated historical failures must not all announce a retry');
  }finally{await f.dispose();}
});

test('a generic chat error can be dismissed without changing the original controller state',async()=>{
  const f=await activeChatFixture();
  try{
    await f.update(()=>{f.store.error='unmapped_failure';});
    await f.view.click(f.view.host.querySelector('button[aria-label="关闭本次提示"]'));
    assert.equal(f.view.host.querySelector('[role="alert"]'),null);
    assert.equal(f.store.error,'unmapped_failure');
    await f.update(()=>{f.store.messages=[...f.store.messages];});
    assert.equal(f.view.host.querySelector('[role="alert"]'),null);
    await f.update(()=>{f.store.error='provider_unavailable';});
    assert.ok(f.view.host.querySelector('[role="alert"]'),'a distinct new failure must still be announced');
  }finally{await f.dispose();}
});

test('a dismissed settling failure returns when its original retry becomes available',async()=>{
  const f=await activeChatFixture();
  try{
    await f.update(()=>{f.store.messages=[{...failed('current'),turnRetryable:false}];f.store.syncServerTurnState();});
    await f.view.click(f.view.host.querySelector('button[aria-label="关闭本次提示"]'));
    assert.equal(f.view.host.querySelector('[data-feedback-kind="warning"]'),null);
    await f.update(()=>{f.store.messages=[{...f.store.messages[0],turnRetryable:true}];f.store.syncServerTurnState();});
    assert.ok(f.button('重试原回应'),'new recovery capability must be reachable');
    await f.view.click(f.view.host.querySelector('button[aria-label="关闭本次提示"]'));
    await f.update(()=>{f.store.messages=[{...f.store.messages[0],turnStatus:'running'}];f.store.syncServerTurnState();});
    await f.update(()=>{f.store.messages=[{...f.store.messages[0],turnStatus:'failed'}];f.store.syncServerTurnState();});
    assert.ok(f.button('重试原回应'),'a new observed attempt must not inherit the old dismissal');
  }finally{await f.dispose();}
});

test('stream tokens replace a diagnostic candidate instead of showing two competing replies',async()=>{
  const f=await activeChatFixture();
  try{
    await f.update(()=>{f.store.activeTurnId='current';f.store.sending=true;f.store.candidatePreview={candidateId:'candidate',text:'尚未发布的草稿',turnId:'current',conversationId:'conversation',fluctlightId:'role'};f.store.messages=[{id:'stream-current',turnId:'current',kind:'assistant',text:'当前流式回应',attachmentRefs:[]}];});
    assert.equal(f.view.host.querySelector('[data-candidate-preview]'),null);
    assert.match(f.view.host.textContent,/当前流式回应/);
  }finally{await f.dispose();}
});
