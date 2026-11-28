import {test,expect} from '@playwright/test';
import {expectNoLayoutDefects} from './support/layout';
const origin='http://127.0.0.1:5196',fid='fluctlight-fixture-one';

test.beforeEach(async({page})=>{
  await page.route('**/*',route=>new URL(route.request().url()).hostname==='127.0.0.1'?route.continue():route.abort());
});

test('built chat: original retry has one progress display and streaming preserves a later draft',{tag:['@chat-turn','@mobile']},async({page})=>{
  await page.addInitScript(()=>{
    const native=window.fetch.bind(window),conversationId='conversation-fixture',authorActorId='human-fixture-owner';
    const failed=(id:string,sequence:number)=>({id,sequence,conversationId,authorActorId,kind:'user',text:'原消息 '+id,attachmentRefs:[],createdAt:'2026-11-26T02:00:00Z',turnId:'turn-'+id,idempotencyKey:'key-'+id,turnStatus:'failed',turnRetryable:true,turnErrorCode:'unmapped_failure'});
    let messages:any[]=[failed('older',1),failed('current',2)];
    (window as any).__lifecycleRequests=[];
    window.fetch=async(input,init)=>{
      const url=new URL(typeof input==='string'?input:input instanceof URL?input.href:input.url,location.href);
      if(url.pathname.endsWith('/turn')&&init?.method==='POST'){
        const request=JSON.parse(String(init.body));(window as any).__lifecycleRequests.push(request);
        const user={...messages[1],turnStatus:'running',turnRetryable:false};messages=[messages[0],user];
        const reply={id:'reply-current',sequence:3,conversationId,authorActorId:'fluctlight-fixture-one',kind:'assistant',text:'流式回应正在逐步到达。',turnId:request.turnId,attachmentRefs:[],createdAt:'2026-11-26T02:01:00Z'};
        const encoder=new TextEncoder();
        return new Response(new ReadableStream({start(controller){
          let sequence=0;
          const emit=(type:string,payload:any)=>controller.enqueue(encoder.encode(JSON.stringify({turnId:request.turnId,sequence:sequence++,type,payload})+'\n'));
          setTimeout(()=>emit('message',{message:user}),20);
          setTimeout(()=>emit('token',{text:'流式回应正在'}),300);
          setTimeout(()=>emit('token',{text:'逐步到达。'}),1000);
          setTimeout(()=>{messages=[messages[0],{...user,turnStatus:'completed'},reply];emit('message',{message:reply});emit('completed',{});controller.close();},2400);
        }}),{headers:{'Content-Type':'application/x-ndjson'}});
      }
      if(url.pathname.endsWith('/conversation')||/\/conversations\/[^/]+\/messages$/.test(url.pathname)){
        const response=await native(input,init),data=await response.json();
        return new Response(JSON.stringify({...data,messages}),{headers:{'Content-Type':'application/json'}});
      }
      return native(input,init);
    };
  });
  await page.goto(origin+'/#/c/'+fid+'/chat');
  const current=page.locator('.companion-message.is-mine').filter({hasText:'原消息 current'});
  await current.getByRole('button',{name:'重试原回应',exact:true}).click();
  await expect(page.getByText('流式回应正在',{exact:true})).toBeVisible();
  await expect(page.locator('.companion-typing')).toHaveCount(0);
  const input=page.getByRole('textbox',{name:'聊天消息',exact:true});await input.fill('流式回复期间的新草稿');
  await expect(page.getByRole('button',{name:'停止本次生成',exact:true})).toBeVisible();
  await expect(page.getByText('流式回应正在逐步到达。',{exact:true})).toBeVisible();
  await expect.poll(()=>page.locator('.companion-message:not(.is-mine)').count()).toBe(1);
  await expect(input).toHaveValue('流式回复期间的新草稿');
  await expect(current.getByText('重试中…',{exact:true})).toHaveCount(0);
  expect(await page.evaluate(()=>(window as any).__lifecycleRequests.map((request:any)=>[request.turnId,request.idempotencyKey,request.text]))).toEqual([['turn-current','key-current','原消息 current']]);
});

test('built app: ordinary pages hide developer records and one diagnostic preference restores them',{tag:['@chat-turn','@full-page']},async({page})=>{
  await page.goto(origin+'/#/c/'+fid+'/profile');
  await expect(page.locator('.replica-profile')).toBeVisible();
  await expect(page.getByRole('button',{name:/（诊断）/})).toHaveCount(0);
  await page.goto(origin+'/#/diag');
  const toggle=page.getByRole('button',{name:/业务页面的开发者详情/});
  await expect(toggle).toHaveAttribute('aria-pressed','false');await toggle.click();
  await expect(toggle).toHaveAttribute('aria-pressed','true');
  await page.goto(origin+'/#/c/'+fid+'/profile');
  await page.getByRole('tab',{name:/修订与来源/}).click();
  await page.getByRole('button',{name:'查看完整设定与来源',exact:true}).click();
  await expect(page.getByRole('button',{name:'原始角色档案（诊断）',exact:true})).toBeVisible();
  await page.goto(origin+'/#/c/'+fid+'/world/items/'+fid+'-world-item');
  await expect(page.getByRole('link',{name:'原始世界物品记录（诊断）',exact:true})).toBeVisible();
  await page.goto(origin+'/#/diag');await toggle.click();
  await page.goto(origin+'/#/c/'+fid+'/world/items/'+fid+'-world-item');
  await expect(page.getByRole('link',{name:'原始世界物品记录（诊断）',exact:true})).toBeHidden();
});

test('built chat: dismiss unknown failure without losing its message or reviving on refresh',{tag:['@chat-turn','@mobile']},async({page})=>{
  const rewrite=async(route:any)=>{
    const response=await route.fetch(),data=await response.json();
    data.messages=data.messages.filter((row:any)=>row.id!=='shared-fixture-message').map((row:any)=>row.kind==='user'?{...row,turnStatus:'failed',turnRetryable:true,turnErrorCode:'unmapped_failure'}:row);
    await route.fulfill({response,json:data});
  };
  await page.route('**/api/fluctlights/*/conversation',rewrite);
  await page.route('**/api/conversations/*/messages?*',rewrite);
  await page.goto(origin+'/#/c/'+fid+'/chat');
  const feedback=page.locator('[data-feedback-kind="error"]').filter({hasText:'暂时没能回应。可以稍后再试一次。'});
  await expect(feedback).toHaveCount(1);
  await feedback.getByRole('button',{name:'关闭本次提示',exact:true}).click({timeout:1500});
  await expect(feedback).toHaveCount(0);
  await expect(page.getByText('请查看回复失败时的反馈。',{exact:true})).toBeVisible();
  await page.clock.fastForward(12_000);
  await expect(feedback).toHaveCount(0);
  await expect(page.getByRole('textbox',{name:'聊天消息',exact:true})).toBeEnabled();
  await expectNoLayoutDefects(page,page.locator('.companion-chat-panel'),{minTarget:page.viewportSize()!.width<640?40:0});
});

test('built chat: portrait attachment preserves its full aspect ratio and opens the original',{tag:['@chat-turn','@mobile']},async({page})=>{
  const rewrite=async(route:any)=>{
    const response=await route.fetch(),data=await response.json();
    data.messages=[{...data.messages[0],text:'图片已生成。',kind:'media_reference',attachmentRefs:['portrait-regression']}];
    await route.fulfill({response,json:data});
  };
  await page.route('**/api/fluctlights/*/conversation',rewrite);
  await page.route('**/api/conversations/*/messages?*',rewrite);
  await page.route('**/api/media/portrait-regression',route=>route.fulfill({contentType:'image/svg+xml',body:'<svg xmlns="http://www.w3.org/2000/svg" width="300" height="600"><rect width="300" height="600" fill="#edf2ec"/></svg>'}));
  await page.goto(origin+'/#/c/'+fid+'/chat');
  const image=page.locator('.companion-message-image-preview img');
  await expect(image).toBeVisible();
  await expect.poll(()=>image.evaluate((el:HTMLImageElement)=>el.naturalHeight)).toBe(600);
  const box=(await image.boundingBox())!;
  expect(box.width/box.height).toBeCloseTo(.5,2);
  await expect(page.getByText('图片已生成。',{exact:true})).toHaveCount(0);
  await page.getByRole('button',{name:'查看对话附件',exact:true}).click();
  await expect(page.getByRole('dialog',{name:'对话附件',exact:true}).locator('img')).toHaveAttribute('src',/portrait-regression/);
});
