import {test,expect} from '@playwright/test';
import {press} from './support/journey';
import {expectNoLayoutDefects} from './support/layout';
const origin='http://127.0.0.1:5196',fid='fluctlight-fixture-one';

test.beforeEach(async({page})=>{
  await page.route('**/*',route=>new URL(route.request().url()).hostname==='127.0.0.1'?route.continue():route.abort());
});

test('phone conversation menu keeps its title above the role list',{tag:'@chat-turn'},async({page},info)=>{
  test.skip(info.project.name!=='phone-390','Phone conversation menu');
  await page.route(/\/api\/fluctlights(?:\?.*)?$/,async route=>{
    const response=await route.fetch(),rows=await response.json();
    const clones=Array.from({length:14},(_,i)=>({...rows[0],id:'menu-fixture-'+i,identity:{...rows[0].identity,name:'列表样本 '+i}}));
    await route.fulfill({response,json:[rows[0],...clones,...rows.slice(1)]});
  });
  await page.goto(origin+'/#/c/'+fid+'/chat');
  await page.getByRole('button',{name:'会话菜单',exact:true}).click();
  const menu=page.getByRole('dialog',{name:'会话菜单'}),title=menu.getByRole('heading',{name:'会话菜单'});
  const trigger=menu.getByRole('combobox',{name:'切换聊天角色'});
  await trigger.click();
  const list=page.getByRole('listbox');
  await expect(list.getByRole('option').last()).toBeAttached();
  await expect.poll(async()=>{
    const header=await page.locator('[data-responsive-sheet-part="header"]').last().boundingBox(),box=await list.boundingBox();
    return header&&box?box.y-header.y-header.height:-Infinity;
  }).toBeGreaterThanOrEqual(0);
  await page.screenshot({path:info.outputPath('phone-role-menu.png')});
  await page.keyboard.press('Escape');await expect(title).toBeInViewport({ratio:1});await expect(trigger).toBeFocused();
  await trigger.click();await press(page,list.getByRole('option',{name:/季川/}));
  await expect(page).toHaveURL(/#\/c\/fluctlight-fixture-two\/chat$/);
  await expect(menu).toHaveCount(0);
});

test('desktop chat role list aligns to both conversation panel edges',{tag:'@chat-turn'},async({page},info)=>{
  test.skip(info.project.name!=='desktop-1440','Desktop chat header');
  await page.goto(origin+'/#/c/'+fid+'/chat');
  const panel=page.locator('.companion-chat-panel');
  const trigger=panel.getByRole('combobox',{name:'切换聊天角色'});
  const list=page.getByRole('listbox');
  async function checkEdges(){
    await trigger.click();
    await expect(list.getByRole('option').first()).toBeVisible();
    await expect.poll(async()=>{
      const [chat,menu]=await Promise.all([panel.boundingBox(),list.boundingBox()]);
      if(!chat||!menu)return Infinity;
      return Math.max(Math.abs(chat.x-menu.x),Math.abs(chat.x+chat.width-menu.x-menu.width));
    }).toBeLessThanOrEqual(1);
    await page.keyboard.press('Escape');
    await expect(trigger).toBeFocused();
  }
  for(const width of [1440,1280]){
    await page.setViewportSize({width,height:900});
    await checkEdges();
    await page.getByTestId('chat-preview-toggle').click();
    await checkEdges();
  }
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
  const stop=page.getByRole('button',{name:'停止本次生成',exact:true});
  await expect(stop).toBeInViewport();
  if(page.viewportSize()!.width<640){
    const rect=await stop.boundingBox(),composer=await input.boundingBox(),send=await stop.locator('..').getByRole('button').last().boundingBox();
    expect(rect!.x).toBeGreaterThanOrEqual(composer!.x+composer!.width-1);
    expect(rect!.x+rect!.width).toBeLessThanOrEqual(send!.x+1);
    expect(rect!.width).toBeGreaterThanOrEqual(40);
  }
  await expect(page.getByText('流式回应正在逐步到达。',{exact:true})).toBeVisible();
  await expect.poll(()=>page.locator('.companion-message:not(.is-mine)').count()).toBe(1);
  await expect(input).toHaveValue('流式回复期间的新草稿');
  await expect(current.getByText('重试中…',{exact:true})).toHaveCount(0);
  expect(await page.evaluate(()=>(window as any).__lifecycleRequests.map((request:any)=>[request.turnId,request.idempotencyKey,request.text]))).toEqual([['turn-current','key-current','原消息 current']]);
});

test('built app: ordinary pages hide developer records and one advanced preference restores them',{tag:['@chat-turn','@full-page']},async({page})=>{
  await page.goto(origin+'/#/c/'+fid+'/profile');
  await expect(page.locator('.replica-profile')).toBeVisible();
  await expect(page.getByRole('button',{name:/（诊断）/})).toHaveCount(0);
  await page.goto(origin+'/#/diag');
  await expect(page.getByRole('button',{name:'查看完整待处理事项与来源',exact:true})).toHaveCount(0);
  await expect(page.getByRole('button',{name:/业务页面的开发者详情/})).toHaveCount(0);
  await page.goto(origin+'/#/settings?section='+encodeURIComponent('高级'));
  const toggle=page.getByRole('switch',{name:'在业务页面显示开发者详情',exact:true});
  await expect(toggle).toHaveAttribute('aria-checked','false');await toggle.click();
  await expect(toggle).toHaveAttribute('aria-checked','true');await expect(page.getByTestId('config-save')).toBeDisabled();
  await page.goto(origin+'/#/c/'+fid+'/profile');
  await page.getByRole('tab',{name:/修订与来源/}).click();
  await expect(page.getByRole('button',{name:'原始角色档案（诊断）',exact:true})).toHaveCount(0);
  await page.goto(origin+'/#/c/'+fid+'/world/items/'+fid+'-world-item');
  await expect(page.getByRole('link',{name:'原始世界物品记录（诊断）',exact:true})).toHaveCount(0);
  await page.goto(origin+'/#/settings?section='+encodeURIComponent('高级'));await expect(toggle).toHaveAttribute('aria-checked','true');await toggle.click();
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

test('built chat: readable phone previews preserve wide square and portrait images',{tag:['@chat-turn','@mobile']},async({page},info)=>{
  if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
  const shapes=[{name:'wide',width:1600,height:600},{name:'square',width:600,height:600},{name:'portrait',width:300,height:600}];
  let shape=shapes[0];
  const rewrite=async(route:any)=>{
    const response=await route.fetch(),data=await response.json();
    data.messages=[{...data.messages[0],id:'preview-message-'+shape.name,text:'图片已生成。',kind:'media_reference',attachmentRefs:['preview-regression-'+shape.name]}];
    await route.fulfill({response,json:data});
  };
  await page.route('**/api/fluctlights/*/conversation',rewrite);await page.route('**/api/conversations/*/messages?*',rewrite);
  await page.route('**/api/media/preview-regression-*',route=>{
    const path=new URL(route.request().url()).pathname,source=shapes.find(item=>path.endsWith('-'+item.name))!;
    return route.fulfill({contentType:'image/svg+xml',body:`<svg xmlns="http://www.w3.org/2000/svg" width="${source.width}" height="${source.height}"><rect width="100%" height="100%" fill="#edf2ec"/><rect x="8" y="8" width="${source.width-16}" height="${source.height-16}" fill="none" stroke="#295442" stroke-width="4"/></svg>`});
  });
  for(const current of shapes){
    shape=current;await page.goto(origin+'/?preview-shape='+shape.name+'#/c/'+fid+'/chat');
    const image=page.locator('.companion-message-image-preview img'),trigger=page.getByRole('button',{name:'查看对话附件',exact:true});
    await expect(image).toHaveAttribute('src',new RegExp('preview-regression-'+shape.name));
    await expect.poll(()=>image.evaluate((el:HTMLImageElement)=>el.naturalWidth)).toBe(shape.width);
    const box=(await image.boundingBox())!,bubble=(await page.locator('.companion-bubble').first().boundingBox())!;
    expect(box.width/box.height).toBeCloseTo(shape.width/shape.height,2);expect(await image.evaluate(el=>getComputedStyle(el).objectFit)).toBe('contain');
    expect(box.x).toBeGreaterThanOrEqual(bubble.x);expect(box.x+box.width).toBeLessThanOrEqual(bubble.x+bubble.width+1);
    expect(box.x+box.width).toBeLessThanOrEqual(page.viewportSize()!.width);
    if(shape.name==='wide'&&page.viewportSize()!.width<640){expect(box.width).toBeGreaterThan(225);expect(box.height).toBeGreaterThanOrEqual(100);}
    await page.screenshot({path:info.outputPath('chat-preview-'+shape.name+'.png')});
    await trigger.click();const original=page.getByRole('dialog',{name:'对话附件',exact:true});
    await expect(original.locator('img')).toHaveAttribute('src',new RegExp('preview-regression-'+shape.name));
    await original.getByRole('button',{name:'关闭',exact:true}).click();await expect(trigger).toBeFocused();
  }
});

test('built archived chat: its name remains visible outside the active directory',{tag:['@chat-turn','@mobile']},async({page},info)=>{
  if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
  await page.route(/\/api\/fluctlights(?:\?.*)?$/,async route=>{
    const response=await route.fetch(),rows=await response.json();
    await route.fulfill({response,json:rows.filter((row:any)=>row.id!==fid)});
  });
  await page.route('**/api/fluctlights/'+fid+'/detail',async route=>{
    const response=await route.fetch(),detail=await response.json();
    await route.fulfill({response,json:{...detail,status:'retired',identity:{...detail.identity,name:'归档的林岚'}}});
  });
  await page.goto(origin+'/#/c/'+fid+'/chat');
  const panel=page.locator('.companion-chat-panel'),notice=page.getByTestId('chat-archived');
  await expect(notice).toContainText('角色已归档');
  if(page.viewportSize()!.width>=1024){
    const summary=page.locator('.replica-character-copy');
    if(!await summary.isVisible())await page.getByRole('button',{name:'打开导航',exact:true}).click();
    await expect(summary).toContainText('归档的林岚');
    await expect(summary.locator('small')).toHaveText('已归档 · 仅供查看');
    await expect(summary).not.toContainText('正在相处');
    await expect(summary).toBeInViewport({ratio:1});
  }
  await expect(page.getByRole('textbox',{name:'聊天消息',exact:true})).toBeDisabled();
  await expect(panel.getByRole('button',{name:'发送消息',exact:true})).toBeDisabled();
  const card=(await panel.boundingBox())!,box=(await notice.boundingBox())!;
  expect(box.x-card.x).toBeGreaterThanOrEqual(16);
  expect(card.x+card.width-box.x-box.width).toBeGreaterThanOrEqual(16);
  if(page.viewportSize()!.width<640)await page.getByRole('button',{name:'会话菜单',exact:true}).click();
  const selector=page.getByRole('combobox',{name:'切换聊天角色',exact:true});
  await expect(selector).toContainText('归档的林岚');
  await selector.click();
  await expect(page.getByRole('option',{name:'归档的林岚',exact:true})).toHaveCount(0);
  await page.keyboard.press('Escape');
  if(page.viewportSize()!.width<640)await page.getByRole('dialog',{name:'会话菜单',exact:true}).getByRole('button',{name:'关闭',exact:true}).click();
  await expectNoLayoutDefects(page,panel,{minTarget:page.viewportSize()!.width<640?40:0});
  await page.screenshot({path:info.outputPath('archived-chat.png')});
});
