import {journey,test,expect,press,choose,fid} from './support/journey';
import type {Page,Locator} from '@playwright/test';

async function visibleHistorySessions(page:Page,history:Locator){
  const list=history.getByRole('list',{name:'会话列表',exact:true}),choices=list.getByRole('button');
  await expect(choices).toHaveCount(2);
  for(const choice of await choices.all()){
    await expect(choice).toBeInViewport({ratio:1});
    expect(await choice.evaluate(el=>{const box=el.getBoundingClientRect(),hit=document.elementFromPoint(box.x+box.width/2,box.y+box.height/2);return !!hit&&el.contains(hit);})).toBe(true);
  }
  // The sheet slides horizontally while opening. All four boxes must
  // describe the same rendered frame to compare their edges.
  const {first,second,directory,reading}=await list.evaluate(el=>{
    const buttons=el.querySelectorAll('button');
    return {first:buttons[0].getBoundingClientRect().toJSON(),second:buttons[1].getBoundingClientRect().toJSON(),
      directory:el.getBoundingClientRect().toJSON(),reading:el.closest('[role="dialog"]')!.querySelector('.companion-history-reading')!.getBoundingClientRect().toJSON()};
  });
  expect(second.y).toBeGreaterThanOrEqual(first.y+first.height);
  expect(Math.abs(first.x-second.x)).toBeLessThanOrEqual(1);
  expect(await list.evaluate(el=>el.scrollWidth-el.clientWidth)).toBeLessThanOrEqual(1);
  expect(await list.evaluate(el=>el.scrollLeft)).toBe(0);
  if(page.viewportSize()!.width>=768)expect(reading.x).toBeGreaterThanOrEqual(directory.x+directory.width);
}

test.describe('chat streaming and queued followup',()=>{
 test.use({journeyScenario:{CHAT:'journey-slow'}});
 journey('chat-send-queue',async({page,app})=>{
  await app.open('/c/'+fid+'/chat');const input=page.getByRole('textbox',{name:'聊天消息',exact:true});
  await expect(page.locator('.companion-composer-bottom > span')).toHaveText(page.viewportSize()!.width<640?'回车键换行，点按按钮发送':'回车键发送 换行：同时按住上档键和回车键');
  await expect(page.locator('.companion-composer-bottom > span')).not.toContainText(/Enter|Shift/);
  const first='第一回合：窗边的日常',second='第二回合：再聊聊书店',draft='暂时不发送的第三条草稿';
  await input.fill(first);await press(page,page.getByRole('button',{name:'发送消息',exact:true}));
  await expect(page.locator('.companion-typing')).toHaveCount(1);
  await expect(page.locator('[data-candidate-preview]')).toHaveCount(0);
  await input.fill(second);await press(page,page.getByRole('button',{name:'追加消息',exact:true}));await input.fill(draft);
  await expect(page.getByText('已收到：'+second,{exact:true})).toHaveCount(1,{timeout:15000});await expect(page.getByText('已收到：'+first,{exact:true})).toHaveCount(0);
  await expect(input).toHaveValue(draft);await expect(page.getByRole('button',{name:'发送消息',exact:true})).toBeEnabled();
  const writes=(await app.traffic()).filter(r=>r.method==='POST'&&r.path.endsWith('/turn'));
  expect(writes.map(r=>r.body.text)).toEqual([first,second]);expect(new Set(writes.map(r=>r.body.turnId)).size).toBe(2);expect(new Set(writes.map(r=>r.body.idempotencyKey)).size).toBe(2);
  const state=await(await page.request.get(app.origin+'/api/fluctlights/'+fid+'/conversation')).json();
  for(const text of [first,second])expect(state.messages.filter((row:any)=>row.kind==='user'&&row.text===text)).toHaveLength(1);
  expect(state.messages.filter((row:any)=>row.kind==='assistant'&&row.text==='已收到：'+first)).toHaveLength(0);expect(state.messages.filter((row:any)=>row.kind==='assistant'&&row.text==='已收到：'+second&&row.authorActorId===fid)).toHaveLength(1);expect(state.messages.find((row:any)=>row.kind==='user'&&row.text===first).turnStatus).toBe('completed');
  await page.reload();await expect(input).toHaveValue(draft);await expect(page.getByText('已收到：'+second,{exact:true})).toHaveCount(1);await expect(page.locator('[data-candidate-preview],.companion-typing')).toHaveCount(0);
 });
});

test.describe('chat failure retry then stop',()=>{
 test.use({journeyScenario:{CHAT:'journey-failure'}});
 journey('chat-stop-retry',async({page,app})=>{
  await app.open('/c/'+fid+'/chat');const input=page.getByRole('textbox',{name:'聊天消息',exact:true}),first='保留原身份的失败回应';
  await input.fill(first);await press(page,page.getByRole('button',{name:'发送消息',exact:true}));
  await press(page,page.getByRole('button',{name:'重试原回应',exact:true}));
  await expect(page.getByText('已收到：'+first,{exact:true})).toHaveCount(1,{timeout:15000});
  const requests=(await app.traffic()).filter(r=>r.method==='POST'&&r.path.endsWith('/turn'));expect(requests).toHaveLength(2);expect(requests[1].body).toEqual(requests[0].body);
  await input.fill('这次准备停止');await press(page,page.getByRole('button',{name:'发送消息',exact:true}));await press(page,page.getByRole('button',{name:'停止本次生成',exact:true}));
  await expect(page.getByRole('button',{name:'停止本次生成',exact:true})).toHaveCount(0);await press(page,page.getByRole('button',{name:'关闭本次提示',exact:true}));
  await input.fill('停止后仍然可以继续');await press(page,page.getByRole('button',{name:'发送消息',exact:true}));await expect(page.getByText('已收到：停止后仍然可以继续',{exact:true})).toHaveCount(1,{timeout:15000});
  const rows=(await(await page.request.get(app.origin+'/api/fluctlights/'+fid+'/conversation')).json()).messages;
  expect(rows.find((row:any)=>row.text==='这次准备停止').turnStatus).toBe('cancelled');expect(rows.filter((row:any)=>row.kind==='assistant'&&row.text==='已收到：这次准备停止')).toHaveLength(0);
  await expect(page.locator('[data-candidate-preview],.companion-typing')).toHaveCount(0);
 });
});

test.describe('dismiss failed response then continue',()=>{
 test.use({journeyScenario:{CHAT:'journey-failure'}});
 journey('chat-stop-retry',async({page,app})=>{
  await app.open('/c/'+fid+'/chat');const input=page.getByRole('textbox',{name:'聊天消息',exact:true});await input.fill('这次失败提示需要能关闭');await press(page,page.getByRole('button',{name:'发送消息',exact:true}));
  await press(page,page.getByRole('button',{name:'关闭本次提示',exact:true}));await expect(page.getByRole('button',{name:'重试原回应',exact:true})).toHaveCount(0);
  await expect(input).toBeEnabled();await expect(page.getByRole('button',{name:'关闭本次提示',exact:true})).toHaveCount(0);
  await input.fill('关闭提示后继续聊天');await press(page,page.getByRole('button',{name:'发送消息',exact:true}));await expect(page.getByText('已收到：关闭提示后继续聊天',{exact:true})).toHaveCount(1,{timeout:15000});
 });
});

test.describe('history range failure isolation',()=>{
 test.use({journeyScenario:{CHAT:'journey-paging'}});
 journey('chat-history-media',async({page,app})=>{
  let failSession=true,failSearch=true;const sessionReads:(string|null)[]=[];
  await page.route(/\/api\/conversations\/conversation-history\/messages(?:\?|$)/,async route=>{
   sessionReads.push(new URL(route.request().url()).searchParams.get('beforeSequence'));
   if(failSession){failSession=false;await route.fulfill({status:503,json:{code:'history_temporarily_unavailable',message:'历史暂时无法读取'}});return;}
   await route.continue();
  });
  await page.route(/\/api\/fluctlights\/[^/]+\/messages\/search(?:\?|$)/,async route=>{
   if(new URL(route.request().url()).searchParams.get('q')==='新搜索'&&failSearch){failSearch=false;await route.fulfill({status:503,json:{code:'history_temporarily_unavailable',message:'搜索暂时无法读取'}});return;}
   await route.continue();
  });
  await app.open('/c/'+fid+'/chat');await press(page,page.getByRole('button',{name:'会话历史',exact:true}));
  const history=page.getByRole('dialog',{name:'那些聊过的日常',exact:true});
  await visibleHistorySessions(page,history);
  await expect(history).toContainText('分批读取的日常 63');
  const earlier=history.getByRole('button',{name:'加载更多消息',exact:true}),firstRecord=history.locator('[data-history-record]').first();
  await expect(earlier).toBeInViewport({ratio:1});
  const [control,record]=await Promise.all([earlier.boundingBox(),firstRecord.boundingBox()]);
  expect(control!.y+control!.height).toBeLessThanOrEqual(record!.y);
  expect(await earlier.evaluate(el=>{const first=el.parentElement!.querySelector('[data-history-record]');return !!first&&!!(el.compareDocumentPosition(first)&Node.DOCUMENT_POSITION_FOLLOWING);})).toBe(true);
  await press(page,earlier);
  const failure=history.locator('[data-history-read-error]'),retry=history.getByRole('button',{name:'重新读取历史',exact:true}),body=history.locator('[data-responsive-sheet-part=body]'),footer=history.locator('[data-responsive-sheet-part=footer]');
  await expect(failure.getByRole('alert')).toContainText('更早的对话记录暂时无法读取，请重试。');
  await expect(failure).not.toContainText(/服务暂时无法连接|history_temporarily_unavailable/);
  await expect(history.getByText('分批读取的日常 63',{exact:true})).toHaveCount(1);
  await expect(failure).toBeFocused();
  const assertFailureVisible=async()=>{
    await expect(failure).toBeInViewport({ratio:1});await expect(retry).toBeInViewport({ratio:1});
    const [errorBox,retryBox,bodyBox,footerBox]=await Promise.all([failure.boundingBox(),retry.boundingBox(),body.boundingBox(),footer.boundingBox()]);
    expect(errorBox!.y).toBeGreaterThanOrEqual(bodyBox!.y);
    expect(errorBox!.y+errorBox!.height).toBeLessThanOrEqual(bodyBox!.y+bodyBox!.height+1);
    expect(retryBox!.y+retryBox!.height).toBeLessThanOrEqual(footerBox!.y);
    expect(await retry.evaluate(el=>{const box=el.getBoundingClientRect(),hit=document.elementFromPoint(box.x+box.width/2,box.y+box.height/2);return !!hit&&el.contains(hit);}),'history retry must be fully reachable above resume').toBe(true);
    expect(await history.locator('.companion-history-reading').evaluate(el=>getComputedStyle(el).overflowY)).toBe('visible');
  };
  await assertFailureVisible();
  const viewport=page.viewportSize()!;
  if(viewport.width>=1024){await page.setViewportSize({width:1280,height:800});await assertFailureVisible();await page.setViewportSize(viewport);}
  await page.keyboard.press('Tab');await expect(retry).toBeFocused();await press(page,retry);
  await expect(failure).toHaveCount(0);
  await expect(history.getByText('分批读取的日常 3',{exact:true})).toBeVisible();await expect(history.getByRole('button',{name:'加载更多消息',exact:true})).toHaveCount(0);
  const ordered=await history.locator('[data-history-record] > p, [data-history-record] > [data-chat-reply]').allTextContents();
  expect(ordered.filter(text=>text.startsWith('分批读取的日常 '))).toEqual(Array.from({length:61},(_,i)=>'分批读取的日常 '+(i+3)));
  expect(ordered).toHaveLength(63);expect(new Set(ordered).size).toBe(63);
  await press(page,history.getByRole('button',{name:/过去的阅读时光/}));await expect(history.getByRole('alert')).toBeVisible();
  await expect(history).not.toContainText('分批读取的日常');await expect(history.getByRole('button',{name:'加载更多消息',exact:true})).toHaveCount(0);
  await press(page,history.getByRole('button',{name:'重新读取历史',exact:true}));await expect(history).toContainText('那段阅读时光值得记住。');expect(sessionReads).toEqual([null,null]);
  const search=history.getByLabel('搜索全部会话',{exact:true});await search.fill('河岸书店');await press(page,history.getByRole('button',{name:'搜索',exact:true}));await expect(history).toContainText('历史检索：河岸书店');
  await search.fill('新搜索');await press(page,history.getByRole('button',{name:'搜索',exact:true}));await expect(history.getByRole('alert')).toBeVisible();await expect(history).not.toContainText('历史检索：河岸书店');
  await press(page,history.getByRole('button',{name:'重新读取历史',exact:true}));await expect(history).toContainText('当前范围没有匹配消息。');
 });
});
test.describe('history directory long titles stay discoverable',()=>{
 test.use({journeyScenario:{CHAT:'journey-paging'}});
 journey('chat-history-media',async({page,app})=>{
  if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
  await page.route(/\/api\/fluctlights\/[^/]+\/conversations(?:\?|$)/,async route=>{
    const response=await route.fetch(),data=await response.json();
    for(const [index,row] of data.items.entries())row.conversation.title=(index?'过去的阅读时光':'今天的日常')+' · 书店河畔散步时想慢慢继续的话题'.repeat(3)+'unbroken0123456789abcdef';
    await route.fulfill({response,json:data});
  });
  await app.open('/c/'+fid+'/chat');await press(page,page.getByRole('button',{name:'会话历史',exact:true}));
  const history=page.getByRole('dialog',{name:'那些聊过的日常',exact:true});await visibleHistorySessions(page,history);
  const past=history.getByRole('list',{name:'会话列表',exact:true}).getByRole('button',{name:/过去的阅读时光/});
  await press(page,past);await expect(past).toHaveAttribute('aria-pressed','true');await expect(history).toContainText('那段阅读时光值得记住。');
  expect((await app.traffic()).filter(row=>row.method==='POST'&&row.path.endsWith('/select'))).toHaveLength(0);
 });
});
test.describe('long history reading navigation',()=>{
 test.use({journeyScenario:{CHAT:'normal'}});
 journey('chat-history-media',async({page,app})=>{
  if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
  const response=await page.request.get(app.origin+'/api/conversations/conversation-fixture/messages?limit=50');
  expect(response.ok()).toBe(true);
  const data=await response.json(),sample=data.messages[0]||{};
  const all=Array.from({length:120},(_,index)=>{
   const sequence=index+1,time=new Date(Date.UTC(2026,10,26,0,sequence)).toISOString();
   return {...sample,id:'long-history-'+sequence,conversationId:data.conversation.id,sequence,kind:'assistant',authorActorId:fid,attachmentRefs:[],createdAt:time,senderSentAt:time,text:'长会话记录 '+sequence+'：'+'我们沿着河边散步，聊起书店里那些还想慢慢读完的故事，也记下今天值得回看的片刻。'.repeat(4)};
  });
  let reads=0;
  await page.route(/\/api\/conversations\/conversation-fixture\/messages(?:\?|$)/,async route=>{
   const url=new URL(route.request().url()),before=Number(url.searchParams.get('beforeSequence')||Infinity),limit=Number(url.searchParams.get('limit')||50);
   reads++;
   const slice=all.filter(row=>row.sequence<before),messages=slice.slice(-limit);
   await route.fulfill({json:{...data,messages,nextBeforeSequence:slice.length>messages.length?messages[0].sequence:null}});
  });
  await app.open('/c/'+fid+'/chat');
  // An unsent draft suspends the chat's idle poll. The request count below
  // then measures the history reader, even when a slower run spans a poll tick.
  const chatDraft='阅读历史后继续写的草稿';
  await page.getByRole('textbox',{name:'聊天消息',exact:true}).fill(chatDraft);
  await press(page,page.getByRole('button',{name:'会话历史',exact:true}));
  const history=page.getByRole('dialog',{name:'那些聊过的日常',exact:true}),body=history.locator('[data-responsive-sheet-part="body"]'),footer=history.locator('[data-responsive-sheet-part="footer"]');
  await press(page,history.getByRole('button',{name:'加载更多消息',exact:true}));await expect(history.locator('[data-history-record]')).toHaveCount(100);
  await expect.poll(()=>body.evaluate(el=>el.scrollHeight)).toBeGreaterThan(6000);
  const search=history.getByRole('textbox',{name:'搜索全部会话',exact:true});await search.fill('保留未提交的长历史搜索');
  const navigation=history.getByRole('navigation',{name:'会话历史阅读导航',exact:true}),top=navigation.getByRole('button',{name:'回到顶部',exact:true}),bottom=navigation.getByRole('button',{name:'前往底部',exact:true});
  for(const button of [top,bottom,history.getByRole('button',{name:'继续这段对话',exact:true})])await expect(button).toBeInViewport({ratio:1});
  const frame=(await body.boundingBox())!,pageScroll=await page.locator('.workspace-page').evaluate(el=>el.scrollTop),loadedReads=reads;
  if(page.viewportSize()!.width<640){
   const session=await page.context().newCDPSession(page);
   try{await session.send('Input.synthesizeScrollGesture',{x:frame.x+frame.width*.7,y:frame.y+frame.height*.65,yDistance:-240,gestureSourceType:'touch',speed:900});}finally{await session.detach();}
  }else{await page.mouse.move(frame.x+frame.width*.7,frame.y+frame.height*.65);await page.mouse.wheel(0,240);}
  await expect.poll(()=>body.evaluate(el=>el.scrollTop)).toBeGreaterThan(0);
  await expect(top).toBeEnabled();await expect(bottom).toBeEnabled();await press(page,bottom);
  await expect.poll(()=>body.evaluate(el=>Math.abs(el.scrollHeight-el.clientHeight-el.scrollTop))).toBeLessThanOrEqual(2);
  await expect(history.locator('[data-history-end]')).toBeFocused();await expect(bottom).toBeDisabled();
  const last=history.locator('[data-history-record]').last();await expect(last).toContainText('长会话记录 120：');await expect(last).toBeInViewport({ratio:1});
  const lastBox=(await last.boundingBox())!,footerBox=(await footer.boundingBox())!;expect(lastBox.y+lastBox.height).toBeLessThanOrEqual(footerBox.y);
  await press(page,top);await expect.poll(()=>body.evaluate(el=>el.scrollTop)).toBeLessThanOrEqual(1);
  await expect(history.getByRole('region',{name:'会话历史内容',exact:true})).toBeFocused();await expect(search).toBeInViewport({ratio:1});await expect(history.getByRole('list',{name:'会话列表',exact:true})).toBeInViewport({ratio:1});
  await expect(search).toHaveValue('保留未提交的长历史搜索');expect(reads).toBe(loadedReads);
  expect(await history.locator('.companion-history-reading').evaluate(el=>getComputedStyle(el).overflowY)).toBe('visible');
  expect(await page.locator('.workspace-page').evaluate(el=>el.scrollTop)).toBe(pageScroll);expect(await history.evaluate(el=>el.scrollTop)).toBe(0);
  expect((await app.traffic()).filter(row=>row.method==='POST'&&row.path.endsWith('/select'))).toHaveLength(0);
  const sceneViewport=page.viewportSize()!;
  if(sceneViewport.width<640){for(const width of [360,430]){await page.setViewportSize({width,height:844});for(const button of [top,bottom])await expect(button).toBeInViewport({ratio:1});}await page.setViewportSize(sceneViewport);}
  await app.checkpoint('history-long-navigation');
  await page.keyboard.press('Escape');
  await expect(page.getByRole('textbox',{name:'聊天消息',exact:true})).toHaveValue(chatDraft);
 });
});

test.describe('history paging selection media and role drafts',()=>{
 test.use({journeyScenario:{CHAT:'journey-paging'}});
 journey('chat-history-media',async({page,app})=>{
  await app.open('/c/'+fid+'/chat');const input=page.getByRole('textbox',{name:'聊天消息',exact:true});await input.fill('保留正在写的草稿');
  await press(page,page.getByRole('button',{name:'加载更早消息',exact:true}));await press(page,page.getByRole('button',{name:'重试加载更早消息',exact:true}));await expect(page.getByText('分批读取的日常 3',{exact:true})).toBeVisible();
  await press(page,page.getByRole('button',{name:'会话历史',exact:true}));const history=page.getByRole('dialog',{name:'那些聊过的日常',exact:true});
  await history.getByLabel('搜索全部会话',{exact:true}).fill('河岸书店');await press(page,history.getByRole('button',{name:'搜索',exact:true}));await expect(history).toContainText('历史检索：河岸书店');
  await press(page,history.getByRole('button',{name:/过去的阅读时光/}));await press(page,history.getByRole('button',{name:'继续这段对话',exact:true}));await expect(history).toHaveCount(0);
  await expect(input).toHaveValue('保留正在写的草稿');await expect(page.locator('.companion-message:not(.is-mine)').filter({hasText:'那段阅读时光值得记住。'})).toBeVisible();await press(page,page.getByRole('button',{name:'查看对话附件',exact:true}));
  const attachment=page.getByRole('dialog',{name:'对话附件',exact:true});await expect(attachment.getByRole('img')).toBeVisible();await press(page,attachment.getByRole('button',{name:'关闭',exact:true}));
  const mobile=page.viewportSize()!.width<640;if(mobile)await press(page,page.getByRole('button',{name:'会话菜单',exact:true}));await choose(page,'切换聊天角色','季川 · 验收样本');await expect(input).toHaveValue('');await input.fill('另一位角色的草稿');
  if(mobile)await press(page,page.getByRole('button',{name:'会话菜单',exact:true}));await choose(page,'切换聊天角色','林岚 · 验收样本');await expect(input).toHaveValue('保留正在写的草稿');await expect(page.locator('.companion-message:not(.is-mine)').filter({hasText:'那段阅读时光值得记住。'})).toBeVisible();
  if(mobile){await press(page,page.getByRole('button',{name:/ 此刻$/}));await press(page,page.getByRole('dialog').getByRole('button',{name:'关闭',exact:true}));}
  else{await press(page,page.getByTestId('chat-preview-toggle'));await press(page,page.getByTestId('chat-preview-toggle'));}
  await expect(input).toHaveValue('保留正在写的草稿');
 });
});
