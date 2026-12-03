import {test,expect,press,fid,type JourneyApp} from './support/journey';
import type {Page} from '@playwright/test';
import {expectNoLayoutDefects} from './support/layout';

async function checkHistory(page:Page,app:JourneyApp,paragraph=false){
 let reads=0;
 await page.route(/\/api\/conversations\/conversation-fixture\/messages(?:\?|$)/,async route=>{
  const response=await route.fetch(),data=await response.json(),url=new URL(route.request().url());
  const before=Number(url.searchParams.get('beforeSequence')||Infinity),limit=Number(url.searchParams.get('limit')||50),sample=data.messages[0]||{};reads++;
  const all=Array.from({length:120},(_,index)=>{const sequence=index+1,time=new Date(Date.UTC(2026,10,26,0,sequence)).toISOString();return {...sample,id:'ui37-history-'+sequence,conversationId:data.conversation.id,sequence,kind:'assistant',authorActorId:fid,attachmentRefs:[],createdAt:time,senderSentAt:time,text:'日常消息 '+sequence+(paragraph?'：'+'我们沿着河边散步，聊起书店里那些还想慢慢读完的故事。'.repeat(2):'')};});
  const slice=all.filter(row=>row.sequence<before),messages=slice.slice(-limit);
  await route.fulfill({response,json:{...data,messages,nextBeforeSequence:slice.length>messages.length?messages[0].sequence:null}});
 });
 await app.open('/c/'+fid+'/chat');const input=page.getByRole('textbox',{name:'聊天消息',exact:true});await input.fill('阅读历史后仍保留的草稿');
 if(page.viewportSize()!.width<640){await press(page,page.getByRole('button',{name:'会话菜单',exact:true}));await press(page,page.getByRole('dialog',{name:'会话菜单',exact:true}).getByRole('button',{name:'会话历史',exact:true}));}
 else await press(page,page.getByRole('button',{name:'会话历史',exact:true}));
 const history=page.getByRole('dialog',{name:'那些聊过的日常',exact:true}),body=history.locator('[data-responsive-sheet-part="body"]'),footer=history.locator('[data-responsive-sheet-part="footer"]');
 await press(page,history.getByRole('button',{name:'加载更多消息',exact:true}));await expect(history.locator('[data-history-record]')).toHaveCount(100);
 const nav=history.getByRole('navigation',{name:'会话历史阅读导航',exact:true}),top=nav.getByRole('button',{name:'回到顶部',exact:true}),bottom=nav.getByRole('button',{name:'前往底部',exact:true});
 await expect(nav).toContainText('已加载 100 条消息');
 await press(page,bottom);await expect.poll(()=>body.evaluate(el=>Math.abs(el.scrollHeight-el.clientHeight-el.scrollTop))).toBeLessThanOrEqual(2);
 const loadedReads=reads;await press(page,top);await expect.poll(()=>body.evaluate(el=>el.scrollTop)).toBeLessThanOrEqual(1);
 const first=history.locator('[data-history-record]').first();await expect(first).toContainText('日常消息 21');
 const [recordBox,bodyBox,footerBox,topBox,bottomBox]=await Promise.all([first,body,footer,top,bottom].map(node=>node.boundingBox()));
 await test.info().attach('history-reading-geometry',{body:JSON.stringify({viewport:page.viewportSize(),recordBox,bodyBox,footerBox,topBox,bottomBox}),contentType:'application/json'});
 expect(recordBox!.y).toBeGreaterThanOrEqual(bodyBox!.y);
 expect(recordBox!.y+recordBox!.height,'首条记录必须完整位于页脚上方的正文可视区').toBeLessThanOrEqual(Math.min(bodyBox!.y+bodyBox!.height,footerBox!.y));
 expect(Math.abs(topBox!.y-bottomBox!.y),'阅读导航在窄屏仍同行，不逐个堆成全宽按钮').toBeLessThanOrEqual(1);
 await expect(history.getByRole('textbox',{name:'搜索全部会话',exact:true})).toBeInViewport({ratio:1});
 await expect(history.getByRole('list',{name:'会话列表',exact:true})).toBeInViewport({ratio:1});
 await expectNoLayoutDefects(page,history,{minTarget:page.viewportSize()!.width<640?40:0});expect(reads).toBe(loadedReads);
 await app.checkpoint('ui37-history-first-record-readable');
 await press(page,history.getByRole('button',{name:'继续这段对话',exact:true}));await expect(history).toHaveCount(0);await expect(input).toHaveValue('阅读历史后仍保留的草稿');
 expect((await app.traffic()).filter(row=>row.method==='POST'&&row.path.endsWith('/select'))).toHaveLength(1);
 expect((await app.traffic()).filter(row=>row.method==='POST'&&row.path.endsWith('/turn'))).toHaveLength(0);
}

test.describe('compact long-history footer',{tag:'@history-footer'},()=>{
 test.use({journeyScenario:{CHAT:'normal'}});
 for(const paragraph of [false,true])test('100 records remain readable after returning to the top: '+(paragraph?'paragraph':'short'),async({page,app})=>{await checkHistory(page,app,paragraph);});
 test('desktop 1280 by 800 keeps history navigation and continuation',async({page,app},info)=>{test.skip(info.project.name!=='desktop-1440','additional desktop size');await page.setViewportSize({width:1280,height:800});await checkHistory(page,app,true);});
});

for(const state of ['normal','long','empty','loading','error','disabled'])test('reading footer UI Lab '+state,{tag:'@history-footer'},async({page})=>{
 await page.goto('/ui-lab/?fixture=gallery&component=reading-footer&state='+state);
 const dialog=page.getByRole('dialog',{name:'阅读记录与导航',exact:true});await expect(dialog).toBeVisible();
 await expectNoLayoutDefects(page,dialog,{minTarget:page.viewportSize()!.width<640?40:0});
 const footer=dialog.locator('[data-responsive-sheet-part="footer"]');await expect(footer).toHaveAttribute('data-footer-layout','reading');
 for(const control of await footer.getByRole('button').all())await expect(control).toBeInViewport({ratio:1});
});

test('prefixed character speech and action render in the chat and saved history',{tag:['@history-footer','@chat-turn']},async({page,app})=>{
 const text='speech:唔，在看一些插画素材。\nspeech:今天打算在画室里待上一会儿。\nspeech:你呢？\naction:指尖在手机屏幕上轻轻摩挲着。';
 await page.route(/\/api\/conversations\/conversation-fixture\/messages(?:\?|$)/,async route=>{
  const response=await route.fetch(),data=await response.json(),sample=data.messages[0]||{};
  const messages=['user','assistant'].map((kind,i)=>({...sample,kind,text,id:'prefix-'+kind,conversationId:data.conversation.id,sequence:i+1,authorActorId:kind==='assistant'?fid:'human-fixture-owner',attachmentRefs:[]}));
  await route.fulfill({response,json:{...data,messages,nextBeforeSequence:null}});
 });
 await app.open('/c/'+fid+'/chat');
 for(const surface of [page.locator('.companion-chat-panel'),page.getByRole('dialog',{name:'那些聊过的日常'})]){
  const reply=surface.locator('[data-chat-reply]').filter({hasText:'指尖在手机屏幕上'});
  await expect(reply.locator('.companion-bubble')).toHaveCount(3);
  await expect(reply.locator('.companion-reply-action')).toHaveText('指尖在手机屏幕上轻轻摩挲着。');
  await expect(reply).not.toContainText(/speech:|action:/);
  await expect(surface.getByText(/speech:唔，在看一些插画素材/).first()).toBeVisible();
  if(await surface.getAttribute('role')!=='dialog')await press(page,page.getByRole('button',{name:'会话历史',exact:true}).first());
 }
});
