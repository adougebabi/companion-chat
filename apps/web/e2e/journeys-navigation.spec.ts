import {journey,test,expect,press,fid} from './support/journey';

journey('shell-navigation',async({page,app})=>{
 await app.open('/library');const mobile=page.viewportSize()!.width<640;
 if(mobile){
  const nav=page.getByRole('navigation',{name:'手机主导航',exact:true});
  for(const [name,path]of [['聊天首页','/chat'],['动态首页','/feed'],['生活首页','/life/now'],['角色首页','/library']]){
   await press(page,nav.getByRole('button',{name,exact:true}));await expect(page).toHaveURL(new RegExp(path+'$'));await expect(page.getByRole('dialog',{name:'探索你的世界',exact:true})).toHaveCount(0);
  }
  for(const [name,path]of [['世界','/world'],['人物关系','/people'],['媒体','/media'],['创作中心','/studio'],['管理中心','/settings']]){
   await press(page,nav.getByRole('button',{name:'打开全部功能',exact:true}));const sheet=page.getByRole('dialog',{name:'探索你的世界',exact:true});await press(page,sheet.getByRole('button',{name,exact:true}));await expect(sheet).toHaveCount(0);await expect(page).toHaveURL(new RegExp(path+'(?:\\?|$)'));
  }
  await press(page,nav.getByRole('button',{name:'打开全部功能',exact:true}));const sheet=page.getByRole('dialog',{name:'探索你的世界',exact:true});await press(page,sheet.getByRole('button',{name:'切换角色',exact:true}));await expect(sheet).toHaveCount(0);await expect(page).toHaveURL(/\/library$/);
  await press(page,page.getByTestId('library-card-fluctlight-fixture-two').getByRole('button',{name:'进入聊天',exact:true}));await expect(page).toHaveURL(/fluctlight-fixture-two\/chat$/);
 }else{
  const desktop=page.viewportSize()!.width>=1024;const collapse=page.getByRole('button',{name:'收起导航',exact:true});if(desktop){if(await collapse.isVisible())await press(page,collapse);await press(page,page.getByRole('button',{name:'打开导航',exact:true}));await expect(collapse).toBeVisible();}
  await press(page,page.getByRole('button',{name:'快速前往',exact:true}));const jump=page.getByRole('dialog',{name:'你想去哪里？',exact:true});await jump.getByLabel('搜索页面或角色名字',{exact:true}).fill('记忆');await press(page,jump.getByRole('button',{name:'记忆',exact:true}));await expect(jump).toHaveCount(0);await expect(page).toHaveURL(/\/growth$/);
  if(desktop){
   await press(page,page.getByRole('button',{name:'切换当前角色',exact:true}));await press(page,page.getByRole('menuitem').nth(1));await expect(page).not.toHaveURL(new RegExp(fid));
   await press(page,page.getByRole('button',{name:'切换当前角色',exact:true}));await press(page,page.getByRole('menuitem').first());await expect(page).toHaveURL(new RegExp(fid));
  }else{
   await press(page,page.getByRole('button',{name:'快速前往',exact:true}));await press(page,jump.getByRole('button').filter({hasText:'进入聊天'}).nth(1));await expect(page).not.toHaveURL(new RegExp(fid));
  }
 }
 const library=page.getByRole('button',{name:mobile?'角色首页':'角色库',exact:true});await press(page,library);const search=page.getByRole('searchbox',{name:'搜索名字、职业或标签',exact:true});await search.fill('验收');for(const actor of [fid,'fluctlight-fixture-two',fid]){await press(page,page.getByTestId('library-card-'+actor).getByRole('button',{name:'进入聊天',exact:true}));await expect(page).toHaveURL(new RegExp(actor+'/chat$'));await press(page,library);await expect(search).toHaveValue('验收');await expect(page.getByTestId('library-card-'+fid)).toBeVisible();}await expect(page.getByRole('dialog')).toHaveCount(0);
});

test.describe('shared heading scroll anchoring',()=>{
 test.use({journeyScenario:{WORLD:'scroll-long'}});
 journey('shell-navigation',async({page,app})=>{
  await app.open('/c/'+fid+'/world');const root=page.locator('.workspace-page'),heading=root.locator('.replica-page-heading');await expect(heading).toBeVisible();const rect=await root.boundingBox();expect(rect).toBeTruthy();
  const touch=!!test.info().project.use.hasTouch,session=touch?await page.context().newCDPSession(page):null;
  async function gesture(distance:number){const x=rect!.x+rect!.width*.7,y=Math.min(page.viewportSize()!.height-90,rect!.y+rect!.height*.6);if(session)await session.send('Input.synthesizeScrollGesture',{x,y,yDistance:-distance,gestureSourceType:'touch',speed:600});else{await page.mouse.move(x,y);await page.mouse.wheel(0,distance);}}
  async function stable(){const frames=await root.evaluate(async el=>{const frames:any[]=[];for(let n=0;n<120;n++){await new Promise(requestAnimationFrame);frames.push({top:el.scrollTop,compact:el.querySelector('.replica-page-heading')?.classList.contains('is-scrolled')});}return frames.slice(60);});await test.info().attach('heading-scroll-frames',{body:JSON.stringify(frames),contentType:'application/json'});expect(Math.max(...frames.map(row=>row.top))-Math.min(...frames.map(row=>row.top)),'header must not keep changing the physical scroll offset').toBeLessThanOrEqual(1);expect(new Set(frames.map(row=>row.compact)).size,'header must settle into one state').toBe(1);}
  try{await gesture(80);await stable();await expect.poll(()=>root.evaluate(el=>el.scrollTop)).toBeGreaterThan(0);await press(page,page.getByRole('button',{name:'进入世界 温和魔法世界',exact:true}));await expect(page.locator('.replica-world')).toContainText('迟山书店');await gesture(-1000);await stable();await expect.poll(()=>root.evaluate(el=>el.scrollTop)).toBe(0);}finally{await session?.detach();}
 });
});

journey('now-destinations',async({page,app})=>{
 await app.open('/c/'+fid+'/life/now');const now=page.locator('.replica-now');
 for(const [name,path]of [['完整日程','/life/schedule'],['打开衣柜','/life/wardrobe'],['看看这个世界','/world']]){
  await press(page,now.getByRole('button',{name,exact:true}));await expect(page).toHaveURL(new RegExp(path+'$'));await page.goBack();await expect(now).toBeVisible();
 }
 await press(page,now.getByRole('button',{name:/^和.*聊聊$/}));await expect(page.getByRole('textbox',{name:'聊天消息',exact:true})).toBeEnabled();await page.goBack();
 await press(page,now.locator('.lp-memory-card'));await expect(page.locator('.replica-diary')).toBeVisible();await page.goBack();
 if(page.viewportSize()!.width<640){
  const entries=now.getByRole('navigation',{name:'生活快捷入口',exact:true});
  for(const [name,path]of [['日程','/life/schedule'],['目标','/life/goals'],['衣柜','/life/wardrobe'],['日记','/life/diary'],['记忆','/growth'],['档案','/profile']]){
   await press(page,entries.getByRole('button',{name,exact:true}));await expect(page).toHaveURL(new RegExp(path+'$'));await page.goBack();await expect(now).toBeVisible();
  }
 }
 await expect(now.getByText('今天的穿着',{exact:true})).toBeVisible();
});
