import {test,expect,type Page,type Locator} from '@playwright/test';
import {featureRouteInventory} from '../src/approved-ui/feature-routes.mjs';
import {findLayoutDefects} from './support/layout';
const origin='http://127.0.0.1:5196',fid='fluctlight-fixture-one';
const values:Record<string,string>={charId:fid,resId:'studio-world',materialId:'material-missing',mdId:'replica-landscape',governanceKind:'foundation',governanceId:fid+'-foundation-initial',claimId:fid+'-claim-one',memId:fid+'-memory-one',refId:fid+'-reflection-one',goalId:'goal-fixture-one',itemId:fid+'-world-item',entryId:'diary-fixture-one',postId:'feed-fixture-one',worldId:'fixture-world',placeId:fid+'-room',evId:'event-missing',npcId:fid+'-npc-one',relId:'relationship-fixture',taskId:'task-fixture',requestId:'request-missing',workflowId:'workflow-fixture',kind:'model-runs',recordRef:'model-runs-fixture',section:'events',backupId:'backup-completed',packId:'pack-fixture'};
const roots=['/library','/library/create','/worlds','/c/'+fid+'/chat',...['now','schedule','goals','wardrobe','diary'].map(name=>'/c/'+fid+'/life/'+name),...['growth','profile','world','people'].map(name=>'/c/'+fid+'/'+name),'/feed','/media','/studio','/settings','/diag','/inbox'];
const routes=[...new Set([...roots,...featureRouteInventory.map(row=>row.path.replace(/:([a-zA-Z]+)/g,(_:string,key:string)=>encodeURIComponent(key==='itemId'&&row.path.includes('/life/wardrobe/item/')?'clothing-0':key==='resId'&&row.path.startsWith('/studio/npc/')?'studio-npc':values[key])))])];

test.beforeEach(async({page})=>{
  await page.clock.setFixedTime(new Date('2026-11-26T02:30:00Z'));
  await page.route('**/*',route=>new URL(route.request().url()).hostname==='127.0.0.1'?route.continue():route.abort());
});

for(const setup of [false,true])test(`built account: ${setup?'initial setup':'login'} fields, validation and scroll frame`,{tag:'@full-page'},async({page})=>{
  await page.route('**/auth/session',route=>route.fulfill({json:{authenticated:false}}));
  await page.route('**/auth/setup-status',route=>route.fulfill({json:{setupAvailable:setup}}));
  await page.goto(origin+'/#/auth');await page.waitForLoadState('networkidle');
  const root=page.locator('.replica-auth-page');
  await expect(root.getByRole('heading',{name:setup?'开始你的故事':'欢迎回来',exact:true})).toBeVisible();
  await expect(root.locator('input[type=password]')).toHaveCount(setup?3:1);
  await scrollToEnd(page,root);
  expect(await findLayoutDefects(page,root,{minTarget:page.viewportSize()!.width<640?40:0})).toEqual([]);
  await root.getByLabel('所有者密码',{exact:true}).fill('short');
  await root.locator('button[type=submit]').click();
  await expect(root.getByRole('alert').filter({hasText:'密码至少需要 12 个字符。'})).toBeVisible();
  await expect(root.getByLabel('所有者密码',{exact:true})).toBeFocused();
  await scrollToEnd(page,root);
  await expect(root.locator('button[type=submit]')).toBeInViewport();
});

async function scrollToEnd(page:Page,root:Locator){
  const owner=await root.evaluateHandle(element=>{
    const visible=(el:Element)=>el.getBoundingClientRect().height>80&&!el.closest('[hidden],[aria-hidden="true"]');
    const preferred=element.getAttribute('role')==='dialog'
      ?element.querySelector('[data-responsive-sheet-part="body"],.replica-dialog-body')
      :element.querySelector('.companion-message-list,.replica-management-main,.replica-data-main,.mobile-settings-directory');
    if(preferred&&visible(preferred)&&['auto','scroll'].includes(getComputedStyle(preferred).overflowY))return preferred;
    if(element.scrollHeight>element.clientHeight+4)return element;
    return [...element.querySelectorAll<HTMLElement>('*')].find(el=>visible(el)&&el.scrollHeight>el.clientHeight+4&&['auto','scroll'].includes(getComputedStyle(el).overflowY))||element;
  });
  const measure=()=>owner.evaluate((el:any)=>({top:el.scrollTop,max:el.scrollHeight-el.clientHeight,box:el.getBoundingClientRect().toJSON(),name:el.className}));
  const session=page.viewportSize()!.width<640?await page.context().newCDPSession(page):null;
  async function gesture(distance:number){
    const {box}=await measure(),x=box.x+box.width*.65,y=Math.min(page.viewportSize()!.height-110,box.y+box.height*.7);
    if(session)await session.send('Input.synthesizeScrollGesture',{x,y,yDistance:-distance,gestureSourceType:'touch',speed:Math.min(12000,Math.abs(distance)*4)});
    else{await page.mouse.move(x,y);await page.mouse.wheel(0,distance);}
  }
  try{
    const before=await measure();
    if(before.max>4){
      await gesture(before.top>=before.max-2?-350:350);
      await expect.poll(async()=>Math.abs((await measure()).top-before.top),{message:JSON.stringify(before)}).toBeGreaterThan(1);
      for(let attempt=0;attempt<16;attempt++){
        const current=await measure();if(current.max-current.top<=2)break;
        await gesture(Math.min(8000,current.max-current.top+100));
        await page.evaluate(()=>new Promise(requestAnimationFrame));
      }
      await expect.poll(async()=>{const current=await measure();return Math.abs(current.max-current.top);}).toBeLessThanOrEqual(2);
      const last=await owner.evaluate((el:any)=>{
        const leaves=[...el.querySelectorAll('button,a[href],p,li,dd,input,textarea')].filter((node:any)=>node.getBoundingClientRect().height>0&&!node.closest('[hidden],[aria-hidden="true"],[inert]'));
        const node=leaves.at(-1);if(!node)return true;
        const bounds=node.getBoundingClientRect(),frame=el.getBoundingClientRect();
        return bounds.bottom<=Math.min(innerHeight,frame.bottom)+2;
      });
      expect(last,'the final content/action must be in the visible scroll frame').toBe(true);
    }
  }finally{await session?.detach();await owner.dispose();}
}

for(const content of ['normal','long'])for(const path of routes)test('built full page '+content+': '+path,{tag:['@full-page','@mobile']},async({page},info)=>{
  const errors:string[]=[],missing:string[]=[],responses:Promise<void>[]=[];page.on('pageerror',error=>errors.push(error.message));
  page.on('response',response=>{if(response.status()>=400&&response.url().includes('/api/'))responses.push(response.json().then(body=>{if(body.code==='fixture_route_missing')missing.push(body.message);}).catch(()=>{}));});
  if(content==='long')await page.route('**/api/**',async route=>{
    if(route.request().method()!=='GET')return route.continue();
    const response=await route.fetch().catch(cause=>{if(page.isClosed())return null;throw cause;});if(!response)return;let data;try{data=await response.json();}catch{return route.fulfill({response});}
    const expand=(value:any):any=>Array.isArray(value)?value.map(expand):value&&typeof value==='object'?Object.fromEntries(Object.entries(value).map(([key,item])=>[key,typeof item==='string'&&item&&['text','body','content','summary','description','motivation','background_story'].includes(key)?(item+'。').repeat(12):expand(item)])):value;
    await route.fulfill({response,json:expand(data)});
  });
  await page.goto(origin+'/#'+path);
  const root=page.locator('.workspace-page');await expect(root).toBeVisible();
  await expect(root.locator('[data-slot="skeleton"]')).toHaveCount(0,{timeout:15000});
  await page.waitForLoadState('networkidle');
  await page.evaluate(()=>document.fonts.ready);
  await expect(root).not.toContainText('这个页面暂时无法访问');
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1)).toBe(true);
  const dialog=page.getByRole('dialog').last();
  const foreground=await dialog.isVisible()?dialog:root;
  await scrollToEnd(page,foreground);
  const defects=await findLayoutDefects(page,foreground,{minTarget:page.viewportSize()!.width<640?40:0});
  await info.attach('page-state',{body:JSON.stringify({path,viewport:page.viewportSize(),text:(await root.innerText()).slice(0,2000),defects}),contentType:'application/json'});
  await Promise.all(responses);
  expect(missing).toEqual([]);expect(errors).toEqual([]);expect(defects).toEqual([]);
});

test('built shared experience: relationship value, mobile links and long records remain reachable',{tag:['@full-page','@mobile']},async({page})=>{
  await page.goto(origin+'/#/c/'+fid+'/life/shared');
  await page.getByRole('button',{name:'共同经历详情',exact:true}).click();
  const metric=page.getByRole('button',{name:/现在的我们/});
  await expect(metric).toContainText('朋友');
  for(const name of ['她记得的事','我们的约定']){
    const link=page.getByRole('link',{name,exact:true});
    if(page.viewportSize()!.width<640)expect((await link.boundingBox())!.height).toBeGreaterThanOrEqual(40);
  }
});

test('built shared experience: empty relationship is omitted and record text aligns',{tag:['@full-page','@mobile']},async({page},info)=>{
  if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
  await page.route('**/api/fluctlights/'+fid+'/shared-experiences/overview',async route=>{
    const response=await route.fetch(),data=await response.json();
    data.metrics.relationship={available:true,complete:true,value:{role:null,summary:null}};
    data.metrics.completed_turns={available:true,complete:true,value:0};
    await route.fulfill({response,json:data});
  });
  await page.goto(origin+'/#/c/'+fid+'/life/shared');
  await page.getByRole('button',{name:'共同经历详情',exact:true}).click();
  await expect(page.getByRole('button',{name:/现在的我们/})).toHaveCount(0);
  await expect(page.getByRole('button',{name:/完成回复轮次/})).toContainText('0 轮');
  expect(await page.locator('.story-metric strong').allTextContents()).not.toContain('');
  await page.screenshot({path:info.outputPath('shared-statistics-no-empty.png')});
  const row=page.locator('.story-footprint').first(),action=row.getByRole('link',{name:'查看记录',exact:true});
  await action.scrollIntoViewIfNeeded();
  const textStart=async(locator:Locator)=>locator.evaluate(el=>{
    const range=document.createRange();range.selectNodeContents(el);return range.getBoundingClientRect().left;
  });
  expect(Math.abs(await textStart(action)-await textStart(row.locator('.story-source-excerpt')))).toBeLessThanOrEqual(1);
  if(page.viewportSize()!.width<640)expect((await action.boundingBox())!.height).toBeGreaterThanOrEqual(40);
  expect(await findLayoutDefects(page,page.locator('.workspace-page'),{minTarget:page.viewportSize()!.width<640?40:0})).toEqual([]);
  await page.screenshot({path:info.outputPath('shared-record-links.png')});
});

test('built tabs: vertical touch reaches the page and horizontal touch still reaches more tabs',{tag:['@full-page','@mobile']},async({page})=>{
  test.skip(page.viewportSize()!.width>=640,'Phone touch gesture');
  await page.goto(origin+'/#/c/'+fid+'/profile');await page.waitForLoadState('networkidle');
  const root=page.locator('.workspace-page'),list=page.locator('.profile-main-tabs [data-responsive-tabs]');
  await list.scrollIntoViewIfNeeded();
  const before=await root.evaluate(el=>el.scrollTop),selected=await list.locator('[aria-selected="true"]').innerText(),box=(await list.boundingBox())!;
  const session=await page.context().newCDPSession(page);
  await session.send('Input.synthesizeScrollGesture',{x:box.x+box.width*.5,y:box.y+box.height*.5,yDistance:-300,gestureSourceType:'touch',speed:1200});
  await expect.poll(()=>root.evaluate(el=>el.scrollTop)).toBeGreaterThan(before);
  await expect(list.locator('[aria-selected="true"]')).toHaveText(selected);
  expect(await list.evaluate(el=>el.scrollTop)).toBe(0);
  await list.scrollIntoViewIfNeeded();
  const horizontal=(await list.boundingBox())!,left=await list.evaluate(el=>el.scrollLeft);
  await session.send('Input.synthesizeScrollGesture',{x:horizontal.x+horizontal.width*.7,y:horizontal.y+horizontal.height*.5,xDistance:-220,gestureSourceType:'touch',speed:880});
  await expect.poll(()=>list.evaluate(el=>el.scrollLeft)).toBeGreaterThan(left);
  await session.detach();
});

for(const size of [{width:360,height:740},{width:430,height:932}])test(`built narrow pages: touch scrolling and closing navigation at ${size.width}`,{tag:['@full-page','@mobile']},async({page})=>{
  test.skip(page.viewportSize()!.width>=640,'Runs from the phone project');test.setTimeout(90_000);
  await page.setViewportSize(size);
  await page.route('**/api/fluctlights/*/detail',async route=>{
    const response=await route.fetch(),data=await response.json();
    data.identity={...data.identity,background_story:'这段真实形状的长背景用于检查窄屏阅读时，正文和末尾入口始终可以通过手指滚动到达。'.repeat(80)};
    await route.fulfill({response,json:data});
  });
  for(const path of roots.filter(path=>!path.endsWith('/chat'))){
    await test.step(path,async()=>{
      await page.goto(origin+'/#'+path);
      const root=page.locator('.workspace-page');await expect(root).toBeVisible();
      await expect(root.locator('[data-slot="skeleton"]')).toHaveCount(0);
      await page.waitForLoadState('networkidle');
      if(path.endsWith('/profile')){
        await page.getByRole('button',{name:'打开全部功能',exact:true}).first().click();
        await expect(page.getByRole('dialog',{name:'探索你的世界',exact:true})).toBeVisible();
        await page.keyboard.press('Escape');
        await expect(page.getByRole('dialog')).toHaveCount(0);
        await expect(page.locator('[data-slot="sheet-overlay"],[data-slot="dialog-overlay"]')).toHaveCount(0);
        await expect.poll(()=>page.evaluate(()=>document.body.hasAttribute('data-scroll-locked'))).toBe(false);
      }
      await scrollToEnd(page,root);
      expect(await findLayoutDefects(page,root,{minTarget:40})).toEqual([]);
    });
  }
});

test('built managed pages: resizing restores the reading position to the current scroll owner',{tag:['@full-page','@mobile']},async({page},info)=>{
  test.skip(info.project.name!=='phone-390','Exercise the phone/wide boundary once.');
  await page.goto(origin+'/#/settings?section='+encodeURIComponent('服务地址'));await page.waitForLoadState('networkidle');
  const root=page.locator('.workspace-page'),pane=page.locator('.replica-management-main');
  await expect(pane).toBeVisible();
  await expect.poll(()=>root.evaluate(el=>el.scrollHeight-el.clientHeight)).toBeGreaterThan(180);
  await root.evaluate(el=>el.scrollTop=180);
  await expect.poll(()=>root.evaluate(el=>el.scrollTop)).toBe(180);
  await page.setViewportSize({width:1280,height:800});
  await expect.poll(()=>pane.evaluate(el=>el.scrollTop)).toBe(180);
  expect(await root.evaluate(el=>el.scrollTop)).toBe(0);
  await page.setViewportSize({width:390,height:844});
  await expect.poll(()=>root.evaluate(el=>el.scrollTop)).toBe(180);
  expect(await pane.evaluate(el=>el.scrollTop)).toBe(0);
  await expect(page.locator('.replica-management > .replica-page-heading')).not.toHaveClass(/is-scrolled/);
});

for(const path of ['/data','/diag',...['服务地址','模型用途','聊天回复','高级'].map(section=>'/settings?section='+encodeURIComponent(section))])test('built managed pages: one reading frame and reachable content '+path,{tag:['@full-page','@mobile']},async({page},info)=>{
  await page.goto(origin+'/#'+path);await page.waitForLoadState('networkidle');await page.evaluate(()=>document.fonts.ready);
  const root=page.locator('.replica-page--managed'),heading=root.locator('.replica-page-heading').first();
  const pane=root.locator('.replica-management-main,.replica-data-main').first();
  const sticky=root.locator('.replica-management-section-header,.replica-data-main>.replica-settings-head').first();
  await expect(pane).toBeVisible();await expect(sticky).toBeVisible();
  const before={heading:(await heading.boundingBox())!,pane:(await pane.boundingBox())!,range:await pane.evaluate(el=>el.scrollHeight-el.clientHeight)};
  expect(before.heading.y+before.heading.height).toBeLessThanOrEqual(before.pane.y+1);
  if(page.viewportSize()!.width<640){
    const bar=page.locator('.mobile-app-bar'),frame=(await root.boundingBox())!,barBox=(await bar.boundingBox())!;
    // The page begins immediately below the global app bar. Extra headings,
    // directories, the settings back button and section tabs cannot reserve a
    // second permanent stack above its reading frame (reported y164/137/225).
    expect(frame.y).toBeGreaterThanOrEqual(barBox.y+barBox.height-1);
    expect(frame.y).toBeLessThanOrEqual(barBox.y+barBox.height+1);
    expect(frame.height).toBeGreaterThan(page.viewportSize()!.height*.65);
    expect(await root.evaluate(el=>getComputedStyle(el).overflowY)).toBe('auto');
    expect(await pane.evaluate(el=>getComputedStyle(el).overflowY)).toBe('visible');
    expect(await sticky.evaluate(el=>getComputedStyle(el).position)).toBe('static');
    const range=await root.evaluate(el=>el.scrollHeight-el.clientHeight);
    const inspect=async()=>{
      const obscured=await root.evaluate(el=>{
        const frame=el.getBoundingClientRect(),footer=el.querySelector('.settings-save-bar'),footerBox=footer?.getBoundingClientRect();
        const bottom=footer&&getComputedStyle(footer).position==='fixed'&&footerBox!.height>0?Math.min(frame.bottom,footerBox!.top):frame.bottom;
        return [...el.querySelectorAll('h2,h3,p,[role=tab]')].flatMap(node=>{
          const box=node.getBoundingClientRect();
          if(!box.width||!box.height||node.closest('[hidden],[aria-hidden="true"]')||box.top<frame.top+1||box.bottom>bottom-1)return [];
          const hit=document.elementFromPoint(box.left+box.width/2,box.top+box.height/2);
          return hit&&node.contains(hit)?[]:[{text:node.textContent?.slice(0,90),box:box.toJSON(),hit:hit?.className}];
        });
      });
      expect(obscured,'fully visible reading content must own its hit point').toEqual([]);
      expect(await pane.evaluate(el=>el.scrollTop)).toBe(0);
      expect((await root.boundingBox())!.y).toBeCloseTo(frame.y,0);
    };
    await inspect();
    if(range>4){
      const session=await page.context().newCDPSession(page);
      try{
        const start=await root.evaluate(el=>el.scrollTop);
        await session.send('Input.synthesizeScrollGesture',{x:frame.x+frame.width*.65,y:frame.y+Math.min(frame.height*.6,320),yDistance:-180,gestureSourceType:'touch',speed:900});
        await expect.poll(()=>root.evaluate(el=>el.scrollTop)).toBeGreaterThan(start);
        await inspect();
        const offset=await root.evaluate(el=>el.scrollTop),afterHeading=(await heading.boundingBox())!;
        expect(afterHeading.y).toBeCloseTo(before.heading.y-offset,0);
        await expect(heading).not.toHaveClass(/is-scrolled/);
        await scrollToEnd(page,root);await inspect();
      }finally{await session.detach();}
    }
    const last=pane.locator('button:visible,a[href]:visible,input:visible,textarea:visible').last();
    if(await last.count()){
      await last.scrollIntoViewIfNeeded();const target=(await last.boundingBox())!;
      expect(target.y).toBeGreaterThanOrEqual(frame.y-1);expect(target.y+target.height).toBeLessThanOrEqual(frame.y+frame.height+1);
      expect(await last.evaluate(el=>{const box=el.getBoundingClientRect(),hit=document.elementFromPoint(box.x+box.width/2,box.y+box.height/2);return !!hit&&el.contains(hit);}),'the final control remains unobscured').toBe(true);
    }
    await info.attach('managed-page-geometry',{body:JSON.stringify({path,viewport:page.viewportSize(),frame,bar:barBox,before,scrollTop:await root.evaluate(el=>el.scrollTop)}),contentType:'application/json'});
    await page.screenshot({path:info.outputPath('managed-page.png')});
    return;
  }
  await scrollToEnd(page,root);
  if(before.range>before.heading.height+32)await expect(heading).toHaveClass(/is-scrolled/);
  const after={heading:(await heading.boundingBox())!,pane:(await pane.boundingBox())!,sticky:(await sticky.boundingBox())!};
  expect(after.heading.height).toBeLessThanOrEqual(before.heading.height);
  if(before.range>before.heading.height+32)expect(after.heading.height).toBeLessThan(before.heading.height);
  expect(after.heading.y+after.heading.height).toBeLessThanOrEqual(after.pane.y+1);
  expect(Math.abs(after.sticky.y-after.pane.y)).toBeLessThanOrEqual(1);
  expect(after.sticky.y+after.sticky.height).toBeLessThan(after.pane.y+after.pane.height);
  expect(await root.evaluate(el=>el.scrollTop)).toBe(0);
  const surface=await sticky.evaluate(el=>{
    const color=getComputedStyle(el).backgroundColor,alpha=color==='transparent'?0:color.startsWith('rgba(')?Number(color.slice(5,-1).split(',').at(-1)):1;
    const box=el.getBoundingClientRect(),hit=document.elementFromPoint(box.x+box.width/2,box.y+box.height/2);
    return {color,alpha,ownsPoint:!!hit&&el.contains(hit)};
  });
  expect(surface.alpha,surface.color).toBe(1);expect(surface.ownsPoint,'body content must remain behind the opaque sticky surface').toBe(true);
  const last=pane.locator('button:visible,a[href]:visible,input:visible,textarea:visible').last();
  await expect(last).toBeVisible();const target=(await last.boundingBox())!;
  expect(target.y).toBeGreaterThanOrEqual(after.sticky.y+after.sticky.height-1);
  expect(target.y+target.height).toBeLessThanOrEqual(after.pane.y+after.pane.height+1);
  expect(await last.evaluate(el=>{const box=el.getBoundingClientRect(),hit=document.elementFromPoint(box.x+box.width/2,box.y+box.height/2);return !!hit&&el.contains(hit);}), 'the final control must have an unobscured hit point').toBe(true);
  await info.attach('managed-stack-geometry',{body:JSON.stringify({path,before,after,surface,target}),contentType:'application/json'});
  await page.screenshot({path:info.outputPath('managed-stack-390x844.png')});
});
