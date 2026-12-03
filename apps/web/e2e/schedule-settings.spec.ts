import {test,expect,press,selectDate,fid,type JourneyApp} from './support/journey';
import {expectNoLayoutDefects,expectTabsReachable} from './support/layout';
import type {Page} from '@playwright/test';
const base='/api/fluctlights/'+fid,minTarget=(page:Page)=>page.viewportSize()!.width<640?40:0;
async function clock(page:Page,app:JourneyApp){const calendar=await(await page.request.get(app.origin+base+'/schedules')).json();await page.clock.setFixedTime(new Date(calendar.today+'T10:30:00+08:00'));return calendar;}
async function seed(page:Page,app:JourneyApp,title='周六一起分享一本书'){
 const calendar=await clock(page,app),day=new Date(Date.parse(calendar.today+'T12:00:00Z')+86400000).toISOString().slice(0,10);
 const response=await page.request.post(app.origin+base+'/promises',{data:{title,startsAt:day+'T09:00:00+08:00',dueAt:day+'T12:00:00+08:00',reason:'先邀请，履行等待真实证据',idempotencyKey:'native-promise-seed'}}),receipt=await response.json();expect(response.status()).toBe(202);
 const id=receipt.request.id;await page.request.get(app.origin+'/api/owner-requests/'+id);await page.request.get(app.origin+'/api/owner-requests/'+id);return {calendar,id,day,title};
}
test.describe('native schedule promises',{tag:'@schedule'},()=>{
 test.use({journeyScenario:{PROMISES:'normal',PEOPLE:null,PROFILE:null}});
 test('the fourth native tab replaces the source link and keeps all retained tabs reachable',async({page,app})=>{
  await clock(page,app);await app.open('/c/'+fid+'/life/schedule');
  const list=page.locator('.lp-toolbar [role=tablist]');await expect(list.getByRole('tab')).toHaveCount(4);await expect(list.getByRole('tab',{name:'接下来几天',exact:true})).toHaveCount(0);
  await expect(page.getByRole('link',{name:'查看约定与意向',exact:true})).toHaveCount(0);
  for(const label of ['生活倾向','约定与意向','调整建议','日程时间线']){await press(page,list.getByRole('tab',{name:label,exact:label!=='调整建议'}));await expect(list.getByRole('tab',{name:label,exact:label!=='调整建议'})).toHaveAttribute('aria-selected','true');}
  await press(page,list.getByRole('tab',{name:'约定与意向',exact:true}));await expect(page).toHaveURL(/tab=promises/);await expect(page.getByTestId('promise-workspace')).toBeVisible();await expect(page.getByTestId('domain-workspace')).toHaveCount(0);await expect(page.getByRole('dialog')).toHaveCount(0);
  await expectTabsReachable(list);await expectNoLayoutDefects(page,page.locator('.replica-schedule'),{minTarget:minTarget(page)});
 });
 test('old planning and notification links redirect with date and source, then native date controls still work',async({page,app})=>{
  const calendar=await clock(page,app),next=new Date(Date.parse(calendar.today+'T12:00:00Z')+86400000).toISOString().slice(0,10);
  for(const suffix of ['/planning?section=promises','?section=promises']){await app.open('/c/'+fid+'/life/schedule'+suffix+'&date='+next+'&returnTo=%23%2Finbox');await expect(page).toHaveURL(/tab=promises/);await expect(page).not.toHaveURL(/\/planning|section=/);await expect(page).toHaveURL(new RegExp('date='+next));await expect(page.getByRole('link',{name:'返回来源页',exact:true})).toHaveAttribute('href','#/inbox');}
  await press(page,page.getByRole('tab',{name:'日程时间线',exact:true}));const [year,month,day]=calendar.today.split('-').map(Number);await selectDate(page,page.getByRole('combobox',{name:'查看日程日期',exact:true}),calendar.today,`${year}年${month}月${day}日`);await expect(page).toHaveURL(new RegExp('date='+calendar.today));await expect(page.getByRole('tab',{name:'日程时间线',exact:true})).toHaveAttribute('aria-selected','true');
 });
 test('real promise metadata and shared sheets keep source navigation, focus and cancellation without a write',async({page,app})=>{
  const p=await seed(page,app);
  await page.route(new RegExp('/api/fluctlights/'+fid+'/promises(?:/[^/?]+)?(?:\\?|$)'),async route=>{if(route.request().method()!=='GET')return route.continue();const response=await route.fetch(),data=await response.json();const decorate=(row:any)=>row.request_id===p.id?{...row,request:{...row.request,activity:'分享读书摘记',place:{id:'fixture-place',name:'河岸书店',text:'靠窗的阅读角'}}}:row;await route.fulfill({response,json:Array.isArray(data.items)?{...data,items:data.items.map(decorate)}:decorate(data)});});
  await app.open('/c/'+fid+'/life/schedule?tab=promises');const workspace=page.getByTestId('promise-workspace');await expect(workspace).toContainText('分享读书摘记');await expect(workspace).toContainText('河岸书店');
  const trigger=workspace.getByRole('button',{name:'查看约定',exact:true}).first();await press(page,trigger);const detail=page.getByRole('dialog',{name:'约定与履行证据',exact:true});
  await expect(detail).toContainText(p.title);await expect(detail).toContainText('靠窗的阅读角');await expect(detail.getByRole('link',{name:'原请求与任务',exact:true})).toHaveAttribute('href',new RegExp('/diag/request/'+p.id));await expectNoLayoutDefects(page,detail,{minTarget:minTarget(page)});
  await press(page,detail.locator('[data-responsive-sheet-part=footer]').getByRole('button',{name:'关闭',exact:true}));await expect(detail).toHaveCount(0);await expect(trigger).toBeFocused();
  const propose=workspace.getByRole('button',{name:'和她约定',exact:true});await press(page,propose);const form=page.getByRole('dialog',{name:'和她约定',exact:true});await form.getByRole('textbox',{name:'约定内容',exact:true}).fill('只保留草稿，还没有提出');await expect(form.getByRole('button',{name:'提出约定',exact:true})).toBeInViewport({ratio:1});await expectNoLayoutDefects(page,form,{minTarget:minTarget(page)});await press(page,form.locator('[data-responsive-sheet-part=footer]').getByRole('button',{name:'取消',exact:true}));await expect(propose).toBeFocused();
  expect((await app.traffic()).filter(row=>row.method==='POST'&&row.path===base+'/promises')).toHaveLength(1);
 });
 test('promise failures retain independent intentions and a real list retry',async({page,app})=>{
  const p=await seed(page,app);let fail=true;
  await page.route(new RegExp('/api/fluctlights/'+fid+'/promises(?:\\?|$)'),route=>{if(route.request().method()==='GET'&&fail){fail=false;return route.fulfill({status:503,json:{code:'read_failed',message:'约定暂时无法读取'}});}return route.continue();});
  await app.open('/c/'+fid+'/life/schedule?tab=promises');await expect(page.getByRole('list',{name:'她的意向',exact:true})).toContainText(p.title);await expect(page.getByRole('button',{name:'重新读取约定',exact:true})).toBeVisible();await press(page,page.getByRole('button',{name:'重新读取约定',exact:true}));await expect(page.getByRole('list',{name:'我们的约定',exact:true})).toContainText(p.title);
 });
 test('an empty promise source does not erase already read intentions',async({page,app})=>{
  const p=await seed(page,app);await page.route(new RegExp('/api/fluctlights/'+fid+'/promises(?:\\?|$)'),route=>route.fulfill({json:{items:[],next_cursor:''}}));await app.open('/c/'+fid+'/life/schedule?tab=promises');await expect(page.getByText('还没有约定',{exact:true})).toBeVisible();await expect(page.getByRole('list',{name:'她的意向',exact:true})).toContainText(p.title);await expectNoLayoutDefects(page,page.getByTestId('promise-workspace'),{minTarget:minTarget(page)});
 });
});
test('long promise list and detail fixtures use the retained page and sheet scroll owners',{tag:'@schedule'},async({page})=>{
 await page.goto('/ui-lab/?fixture=gallery&component=promises&state=long');const root=page.locator('[data-gallery-target]');await expectNoLayoutDefects(page,root,{minTarget:minTarget(page)});await root.getByRole('button',{name:'查看约定',exact:true}).click();const detail=page.getByRole('dialog',{name:'约定与履行证据',exact:true});await expectNoLayoutDefects(page,detail,{minTarget:minTarget(page)});await expect(detail.locator('[data-responsive-sheet-part=footer]')).toBeInViewport({ratio:1});
});
