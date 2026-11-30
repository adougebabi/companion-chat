import {journey,test,expect,press,choose,fid,type JourneyApp} from './support/journey';
import type {Page} from '@playwright/test';
const base='/api/fluctlights/'+fid+'/world';
async function world(page:Page,app:JourneyApp){await app.open('/c/'+fid+'/world');const back=page.getByRole('button',{name:'全部世界',exact:true});if(await back.isVisible())await press(page,back);await press(page,page.getByRole('button',{name:'进入世界 温和魔法世界',exact:true}));}
const read=async(page:Page,app:JourneyApp,path:string)=>(await(await page.request.get(app.origin+base+path)).json());

for(const known of [false,true])test('empty place reading keeps '+(known?'known':'unknown')+' location honest',{tag:['@journeys']},async({page,app})=>{
 if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
 await page.route('**'+base,async route=>{
  const response=await route.fetch(),view=await response.json();
  view.places=view.places.map((place:any)=>place.id===fid+'-room'?{...place,alias:'',desc:'',floor:'',atmosphere:'',furniture:[],layout:'',connections:[]}:place);
  if(known)view.current_context={...view.current_context,authority_status:'confirmed'};
  await route.fulfill({response,json:view});
 });
 await page.route('**/api/fluctlights/'+fid+'/nearby',async route=>{
  const response=await route.fetch(),nearby=await response.json();
  await route.fulfill({response,json:{...nearby,location_known:known,place_id:known?fid+'-shop':null}});
 });
 await app.open('/c/'+fid+'/world/place/'+fid+'-room');
 const reading=page.locator('.place-reading');
 await expect(reading.getByRole('heading',{name:'卧室',exact:true})).toBeVisible();
 await expect(reading.locator('.reading-paper')).toHaveCount(0);
 await expect(reading).not.toContainText(/位置是未知|尚未补充/);
 if(known)await expect(reading.locator('header')).toContainText('角色最近确认的位置是迟山书店。');
 else await expect(reading.locator('header')).toContainText(/还不确定.+现在在哪里。/);
 await expect(reading).toContainText('浏览地点不会改变角色的位置。');
 expect((await app.traffic()).filter(row=>row.path.startsWith(base)&&row.method!=='GET')).toEqual([]);
 await app.checkpoint('place-empty-'+(known?'known':'unknown'));
});

for(const readable of [false,true])test('place reading hides raw extension collections '+(readable?'with named items':'from the default fixture'),{tag:['@journeys']},async({page,app})=>{
 if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
 let original:any;
 await page.route('**'+base,async route=>{
  const response=await route.fetch(),view=await response.json();
  if(readable)view.places=view.places.map((place:any)=>place.id===fid+'-room'?{...place,
    furniture:[{name:'旧长椅',description:'靠窗',customKey:{rawValue:'保留未知中文扩展'}},'阅读灯',[{name:'不应递归提升的物品'}]],
    connections:[{label:'通往书店的小路',description:'沿河方向',unusualExtension:[1,2]}],
  }:place);
  original=structuredClone(view.places.find((place:any)=>place.id===fid+'-room'));
  await route.fulfill({response,json:view});
 });
 await app.open('/c/'+fid+'/world/place/'+fid+'-room');
 const reading=page.locator('.place-reading');await expect(reading).toBeVisible();
 await expect(reading).not.toContainText(/customKey|rawValue|unusualExtension|keep-camel|保留未知中文扩展|不应递归提升|\[object Object\]/);
 await expect(reading.locator('pre,code,details')).toHaveCount(0);
 if(readable){
  await expect(reading.locator('.reading-paper')).toContainText('旧长椅（靠窗）、阅读灯');
  await expect(reading.locator('.reading-paper')).toContainText('通往书店的小路（沿河方向）');
 }else{
  const labels=await reading.locator('.reading-paper dt').allTextContents();expect(labels).not.toContain('陈设');expect(labels).not.toContain('连通说明');
 }
 const href=await reading.locator('a[download]').getAttribute('href');
 expect(href).toMatch(/^data:application\/json;charset=utf-8,/);
 expect(JSON.parse(decodeURIComponent(href!.slice('data:application/json;charset=utf-8,'.length)))).toEqual(original);
 expect((await app.traffic()).filter(row=>row.path.startsWith(base)&&row.method!=='GET')).toEqual([]);
 await app.checkpoint('place-values-'+(readable?'named':'opaque'));
});

journey('world-lifecycle',async({page,app})=>{
 await app.open('/c/'+fid+'/world');await press(page,page.getByRole('button',{name:'新建世界',exact:true}));
 const create=page.getByRole('dialog',{name:'创建一个新世界',exact:true});await app.checkpoint('world-create-form');await press(page,create.getByRole('button',{name:'取消',exact:true}));
 expect((await app.traffic()).filter(r=>r.path===base+'/catalog'&&r.method==='POST')).toHaveLength(0);
 await press(page,page.getByRole('button',{name:'新建世界',exact:true}));await create.getByLabel('世界名称',{exact:true}).fill('旅程中的河畔小镇');await create.getByLabel('世界背景',{exact:true}).fill('书店与河边小路构成安静的小镇。');await create.getByLabel('基础规则',{exact:true}).fill('尊重彼此的日常生活');
 const created=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname===base+'/catalog');await press(page,create.getByRole('button',{name:'保存世界',exact:true}));const id=(await(await created).json()).id;await expect(create).toHaveCount(0);
 await press(page,page.getByRole('button',{name:'添加分类',exact:true}).first());const category=page.getByRole('dialog',{name:'添加场地分类',exact:true});await category.getByLabel('分类名称',{exact:true}).fill('沿河街区');await press(page,category.getByRole('button',{name:'添加分类',exact:true}));await expect(category).toHaveCount(0);
 expect((await read(page,app,'/catalog/'+id)).world.venue_categories.some((row:any)=>row.name==='沿河街区')).toBe(true);
 await press(page,page.getByRole('tab',{name:'世界设定',exact:true}));await press(page,page.getByRole('button',{name:'编辑世界',exact:true}));const edit=page.getByRole('dialog',{name:'编辑世界资料',exact:true});await edit.getByLabel('世界背景',{exact:true}).fill('河畔书店和新住处，保留各自生活。');await press(page,edit.getByRole('button',{name:'保存世界',exact:true}));await expect(edit).toHaveCount(0);
 expect((await read(page,app,'/catalog/'+id)).world.background).toBe('河畔书店和新住处，保留各自生活。');
 await press(page,page.getByRole('button',{name:'切换到此世界',exact:true}));const change=page.getByRole('dialog',{name:'切换到「旅程中的河畔小镇」？',exact:true});await press(page,change.getByRole('button',{name:'切换世界',exact:true}));await expect(change).toHaveCount(0);expect((await read(page,app,'/catalog')).active_binding.world_id).toBe(id);
 await expect(page.getByRole('button',{name:'移除无引用世界',exact:true})).toBeDisabled();
 await world(page,app);await press(page,page.getByRole('tab',{name:'世界设定',exact:true}));await press(page,page.getByRole('button',{name:'移除无引用世界',exact:true}));const remove=page.getByRole('dialog',{name:'移除「温和魔法世界」？',exact:true});await remove.getByLabel('移除说明',{exact:true}).fill('验证仍有地点引用的世界受到保护');await press(page,remove.getByRole('button',{name:'确认移除',exact:true}));await expect(remove.getByText('这条记录已有资料或历史引用，暂不能移除。请保留原记录并核对引用来源。',{exact:true})).toBeVisible();expect((await read(page,app,'/catalog')).items.some((row:any)=>row.id==='fixture-world')).toBe(true);await press(page,remove.getByRole('button',{name:'取消',exact:true}));
 await app.open('/c/'+fid+'/world');await press(page,page.getByRole('button',{name:'新建世界',exact:true}));await create.getByLabel('世界名称',{exact:true}).fill('待移除的临时世界');await press(page,create.getByRole('button',{name:'保存世界',exact:true}));await expect(create).toHaveCount(0);
 await press(page,page.getByRole('tab',{name:'世界设定',exact:true}));await press(page,page.getByRole('button',{name:'移除无引用世界',exact:true}));const unused=page.getByRole('dialog',{name:'移除「待移除的临时世界」？',exact:true});await unused.getByLabel('移除说明',{exact:true}).fill('没有绑定或地点引用，移除本次样本');await press(page,unused.getByRole('button',{name:'确认移除',exact:true}));await expect(unused).toHaveCount(0);
 expect((await read(page,app,'/catalog')).items.some((row:any)=>row.name==='待移除的临时世界')).toBe(false);await page.reload();await expect(page.getByRole('button',{name:'进入世界 旅程中的河畔小镇',exact:true})).toBeVisible();
});

journey('world-places',async({page,app})=>{
 await world(page,app);await press(page,page.getByRole('button',{name:'添加地点',exact:true}));const create=page.getByRole('dialog',{name:'添加具体地点',exact:true});await app.checkpoint('place-create-form');await create.getByLabel('正式名称',{exact:true}).fill('河畔阅读室');await create.getByLabel('场景描述',{exact:true}).fill('靠河的安静阅读桌');
 const response=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname===base+'/places');await press(page,create.getByRole('button',{name:'保存地点',exact:true}));const id=(await(await response).json()).id;await expect(create).toHaveCount(0);
 const card=page.locator('.r-place-card').filter({hasText:'河畔阅读室'});await press(page,card.getByRole('button',{name:'修订记录',exact:true}));
 const history=page.getByRole('dialog',{name:'地点修订记录与默认字段',exact:true});await press(page,history.getByRole('button',{name:'预览当前已保存字段',exact:true}));await press(page,history.getByRole('button',{name:'明确保存此恢复基准',exact:true}));
 const capture=page.getByRole('dialog',{name:'明确保存恢复基准',exact:true});await capture.getByLabel('地点基准操作说明',{exact:true}).fill('保存本次已核对的阅读室状态');await press(page,capture.getByRole('button',{name:'确认保存恢复基准',exact:true}));await expect(capture).toHaveCount(0);await press(page,history.getByRole('button',{name:'关闭',exact:true}));
 await app.open('/c/'+fid+'/worlds/fixture-world/place/'+id+'/edit');await expect(page.getByLabel('正式名称（创建后固定）',{exact:true})).toHaveValue('河畔阅读室');await expect(page.getByLabel('正式名称（创建后固定）',{exact:true})).toHaveAttribute('readonly','');await page.getByLabel('别名',{exact:true}).fill('新的阅读角');await page.getByLabel('场景描述',{exact:true}).fill('已经重新安排桌椅');await press(page,page.getByRole('button',{name:'保存修改',exact:true}));await expect(page.getByText('已保存并读取最新资料',{exact:true})).toBeVisible();
 await world(page,app);const renamed=page.locator('.r-place-card').filter({hasText:'新的阅读角'});await press(page,renamed.getByRole('button',{name:'修订记录',exact:true}));await press(page,history.getByRole('button',{name:'恢复默认字段',exact:true}));const restore=page.getByRole('dialog',{name:'恢复已核对的默认字段',exact:true});await restore.getByLabel('地点基准操作说明',{exact:true}).fill('恢复刚刚明确保存的基准');await press(page,restore.getByRole('button',{name:'确认恢复默认字段',exact:true}));await expect(restore).toHaveCount(0);await press(page,history.getByRole('button',{name:'关闭',exact:true}));
 const latest=(await read(page,app,'/catalog/fixture-world')).places.find((row:any)=>row.id===id);expect(latest.desc).toBe('靠河的安静阅读桌');expect(latest.name).toBe('河畔阅读室');expect(latest.alias).toBe('');await expect(card).toBeVisible();
});

journey('world-items',async({page,app})=>{
 await app.open('/c/'+fid+'/chat');await page.getByRole('textbox',{name:'聊天消息',exact:true}).fill('我原本正在写的草稿');await world(page,app);await press(page,page.getByRole('tab',{name:'物品目录',exact:true}));
 const card=page.locator('.r-item-card').filter({hasText:'旅行手记'});await press(page,card.getByRole('button',{name:'详情',exact:true}));const detail=page.getByRole('dialog',{name:'旅行手记',exact:true});await press(page,detail.getByRole('button',{name:'配置取得范围',exact:true}));const edit=page.getByRole('dialog',{name:'配置取得范围',exact:true});await app.checkpoint('world-item-range-form');await choose(page,'取得地点','迟山书店');await press(page,edit.getByRole('switch',{name:'允许提出取得请求',exact:true}));await press(page,edit.getByRole('button',{name:'保存取得范围',exact:true}));await expect(edit).toHaveCount(0);await expect(detail.getByRole('button',{name:'向角色提出请求',exact:true})).toBeDisabled();
 await press(page,detail.getByRole('button',{name:'配置取得范围',exact:true}));await press(page,edit.getByRole('switch',{name:'允许提出取得请求',exact:true}));await press(page,edit.getByRole('button',{name:'保存取得范围',exact:true}));await expect(edit).toHaveCount(0);await press(page,detail.getByRole('button',{name:'向角色提出请求',exact:true}));
 const input=page.getByRole('textbox',{name:'聊天消息',exact:true});await expect(input).toHaveValue(/我原本正在写的草稿[\s\S]*旅行手记/);await press(page,page.getByRole('button',{name:'发送消息',exact:true}));await expect(page.locator('.companion-message:not(.is-mine)').filter({hasText:'已收到：我原本正在写的草稿'})).toBeVisible();
 const write=(await app.traffic()).filter(r=>r.method==='PUT'&&r.path.startsWith(base+'/items/')).at(-1)!;const saved=await read(page,app,write.path.slice(base.length));expect(saved.available).toBe(true);expect(saved.place_id).toBe(fid+'-shop');
});

test.describe('world event failed run recovery',()=>{
 test.use({journeyScenario:{WORLD:'expansion-effective'}});
 journey('world-events',async({page,app})=>{
  await world(page,app);await press(page,page.getByRole('tab',{name:'世界事件',exact:true}));const card=page.locator('.r-event-row').filter({hasText:'迟山夜读'});await press(page,card.getByRole('button',{name:'详情',exact:true}));const detail=page.getByRole('dialog',{name:'迟山夜读',exact:true});
  await press(page,detail.getByRole('button',{name:'恢复这次失败执行',exact:true}));const retry=page.getByRole('dialog',{name:'恢复这次失败执行',exact:true});await retry.getByLabel('世界事件操作说明',{exact:true}).fill('恢复原来未执行成功的夜读事件');await press(page,retry.getByRole('button',{name:'恢复这次失败执行',exact:true}));await expect(retry).toHaveCount(0);
  for(let index=0;index<3;index++)await press(page,detail.getByRole('button',{name:'刷新事件与执行',exact:true}));await press(page,detail.getByRole('button',{name:'查看实际生活事件',exact:true}).first());const actual=page.getByRole('dialog',{name:'迟山夜读',exact:true});await expect(actual).toContainText('关联依据以已保存的直接记录为准。');await press(page,actual.getByRole('button',{name:'关闭',exact:true}));await press(page,card.getByRole('button',{name:'详情',exact:true}));
  await press(page,detail.getByRole('button',{name:'请求触发一次',exact:true}));const trigger=page.getByRole('dialog',{name:'请求触发一次',exact:true});await trigger.getByLabel('世界事件操作说明',{exact:true}).fill('明确触发一次新的夜读事件');await press(page,trigger.getByRole('button',{name:'请求触发一次',exact:true}));await expect(trigger).toHaveCount(0);for(let index=0;index<3;index++)await press(page,detail.getByRole('button',{name:'刷新事件与执行',exact:true}));await press(page,detail.getByRole('button',{name:'关闭',exact:true}));
  for(const label of ['暂停事件','启用事件']){await press(page,card.getByRole('switch',{name:'启用迟山夜读',exact:true}));const action=page.getByRole('dialog',{name:label,exact:true});await action.getByLabel('世界事件操作说明',{exact:true}).fill('核对世界事件开关');await press(page,action.getByRole('button',{name:label,exact:true}));await expect(action).toHaveCount(0);await expect(card.getByRole('switch',{name:'启用迟山夜读',exact:true})).toHaveAttribute('data-state',label==='暂停事件'?'unchecked':'checked');}
  const requests=(await app.traffic()).filter(r=>r.method==='POST'&&r.path.includes('/runs'));expect(requests.some(r=>r.path.endsWith('/retry'))).toBe(true);expect(requests.some(r=>r.path.endsWith('/runs'))).toBe(true);const runs=(await(await page.request.get(app.origin+base+'/templates/'+fid+'-template/runs')).json()).items;expect(runs.find((row:any)=>row.id===fid+'-failed-run')).toMatchObject({status:'applied',life_event_id:'event-'+fid+'-failed-run'});expect(runs.filter((row:any)=>row.id!==fid+'-failed-run')).toHaveLength(1);expect(runs.every((row:any)=>row.status==='applied')).toBe(true);
 });
});

test.describe('world event filtered execution',()=>{
 test.use({journeyScenario:{WORLD:'expansion-filtered'}});
 journey('world-events',async({page,app})=>{
  await world(page,app);await press(page,page.getByRole('tab',{name:'世界事件',exact:true}));await press(page,page.locator('.r-event-row').filter({hasText:'迟山夜读'}).getByRole('button',{name:'详情',exact:true}));const detail=page.getByRole('dialog',{name:'迟山夜读',exact:true});await press(page,detail.getByRole('button',{name:'请求触发一次',exact:true}));const form=page.getByRole('dialog',{name:'请求触发一次',exact:true});await form.getByLabel('世界事件操作说明',{exact:true}).fill('核对被条件过滤的执行，不确认生活变化');await press(page,form.getByRole('button',{name:'请求触发一次',exact:true}));await expect(form).toHaveCount(0);for(let n=0;n<3;n++)await press(page,detail.getByRole('button',{name:'刷新事件与执行',exact:true}));await expect(detail).toContainText('这次执行被条件过滤，没有据此确认生活变化。');await expect(detail.getByRole('button',{name:'查看实际生活事件',exact:true})).toHaveCount(0);const runs=(await(await page.request.get(app.origin+base+'/templates/'+fid+'-template/runs')).json()).items;expect(runs.filter((row:any)=>row.status==='filtered')).toHaveLength(1);expect(runs.every((row:any)=>row.life_event_id===null)).toBe(true);
 });
});
