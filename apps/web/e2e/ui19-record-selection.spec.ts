import {openOperationRecords} from './support/operation-records';
import type {Page} from '@playwright/test';
import {test,expect,press,choose,fid} from './support/journey';

const tasks=['context-task-A','context-task-B'];
const source='/inbox?mode=pending';
async function installTasks(page:Page,taskIds=tasks){
 await page.route('**/api/pending**',route=>{
  const items=taskIds.map((id,index)=>({id,fluctlight_id:fid,title:'上下文任务 '+(index?'B':'A'),status:'failed',href:'#/diag/task/'+id}));
  return route.fulfill({json:new URL(route.request().url()).pathname.endsWith('/count')?{count:items.length,partial:false}:{groups:[{kind:'failed_task',status:'ok',count:items.length,items,next_cursor:''}],count:items.length,partial:false}});
 });
 await page.route('**/api/diagnostics/tasks/context-task-*',route=>{
  const id=new URL(route.request().url()).pathname.split('/').at(-1)!;
  return route.fulfill({json:{task_id:id,title:'上下文任务 '+(id.endsWith('A')?'A':'B'),workflow_id:'context-workflow-'+id,correlation_id:'journey-correlation',fluctlight_id:fid,kind:'goal.plan',status:'failed',runs:1,steps:[],future:{flag:false,count:0}}});
 });
 await page.route('**/api/workflow-controls/context-workflow-*',route=>route.fulfill({json:{intent:{intent_id:'context-intent',status:'failed',revision:1},runtime_state:'available',runtime:{run_id:'context-run',status:'failed'},allowed_actions:[],commands:[]}}));
}
async function navigate(page:Page,path:string){await page.evaluate(value=>{location.hash=value;},path);await expect(page).toHaveURL(new RegExp('#'+path.replace(/[.*+?^${}()|[\]\\]/g,'\\$&')+'$'));}
async function openTask(page:Page,index:number){
 await press(page,page.locator('[data-pending-kind="failed_task"]').getByRole('link',{name:'打开来源',exact:true}).nth(index));
 const dialog=page.getByRole('dialog',{name:'任务记录',exact:true});
 await expect(dialog.getByTestId('task-detail')).toHaveAttribute('data-task-surface','business');
 await expect(dialog.getByTestId('task-detail')).toContainText('本次任务未完成');
 await expect(page.locator('[data-technical-entry="global-workspace"]')).toHaveCount(0);
 await press(page,dialog.getByRole('button',{name:'返回通知',exact:true}));await expect(dialog).toHaveCount(0);
}
async function selectedRecord(page:Page){
 const href=await page.getByRole('link',{name:'下载当前记录',exact:true}).getAttribute('href');
 return JSON.parse(decodeURIComponent(href!.slice(href!.indexOf(',')+1)));
}

test.describe('UI19 source-bound diagnostic selection',{tag:'@operation-issue-context'},()=>{
 test.use({journeyScenario:{OPERATIONS:'normal',DIAGNOSTICS:'normal'}});
 test('standalone task names the diagnostics fallback for an external or missing returnTo',async({page,app})=>{
  await installTasks(page);
  for(const query of ['?returnTo='+encodeURIComponent('https://example.com/'),'']){
   await app.open('/diag/task/'+tasks[0]+query);
   await expect(page.getByTestId('task-detail')).toContainText('上下文任务 A');
   const back=page.getByRole('link',{name:'返回诊断与任务',exact:true});
   await expect(back).toHaveAttribute('href','#/diag');
   await press(page,back);
   await expect(page).toHaveURL(app.origin+'/#/diag');
  }
 });
 test('pending task recovery returns from associated calls to the original inbox filter',async({page,app})=>{
  const manyTasks=Array.from({length:16},(_,i)=>'context-task-'+i);
  await installTasks(page,manyTasks);
  const pending=source+'&charId='+fid;
  await app.open(pending);
  await openTask(page,manyTasks.length-1);
  const scroller=page.locator('.workspace-page'),mobile=page.viewportSize()!.width<640;
  const departure=await scroller.evaluate(el=>el.scrollTop);
  if(mobile)expect(departure).toBeGreaterThan(0);
  await openOperationRecords(page,/待核对/);
  await press(page,page.getByRole('link',{name:'查看原任务与恢复',exact:true}));
  await press(page,page.getByRole('tab',{name:'任务信息',exact:true}));
  await press(page,page.getByRole('link',{name:'查看关联模型调用',exact:true}));
  const calls=new URLSearchParams(new URL(page.url()).hash.split('?')[1]);
  expect(calls.get('correlationId')).toBe('journey-correlation');
  await press(page,page.getByRole('link',{name:'返回排查来源',exact:true}));
  await expect(page).toHaveURL(app.origin+'/#'+pending);
  await expect(page.locator('[data-pending-kind="failed_task"]')).toBeVisible();
  if(mobile)await expect.poll(()=>scroller.evaluate(el=>el.scrollTop)).toBeCloseTo(departure,0);
 });
 test('central list keeps both tasks after A to B to A and manual selection remains in the URL',async({page,app})=>{
  await installTasks(page);await app.open(source);
  await openTask(page,0);await openTask(page,1);await openTask(page,0);
  await openOperationRecords(page,/^上下文任务 A：待核对/);
  await press(page,page.getByRole('combobox',{name:'操作排查记录'}));
  await expect(page.getByRole('option',{name:/上下文任务/})).toHaveCount(2);
  await page.keyboard.press('Escape');
  const a=new URL(page.url()).hash.split('?')[1],idA=new URLSearchParams(a).get('record');expect(idA).toBeTruthy();
  expect((await selectedRecord(page)).task_id).toBe(tasks[0]);
  await expect(page.getByRole('link',{name:'返回这项操作',exact:true})).toHaveAttribute('href','#'+source);
  await choose(page,'操作排查记录',/^上下文任务 B：待核对/);
  expect(new URLSearchParams(new URL(page.url()).hash.split('?')[1]).get('record')).not.toBe(idA);
  await expect.poll(async()=>(await selectedRecord(page)).task_id).toBe(tasks[1]);
  await page.goBack();await expect.poll(async()=>(await selectedRecord(page)).task_id).toBe(tasks[0]);
  await app.checkpoint('ui19-task-A-reselected');
  expect((await app.traffic()).filter(row=>row.method!=='GET')).toEqual([]);
 });
 test('the same failed task remains reachable from both pending and notifications',async({page,app})=>{
  const id=tasks[0],notifications='/inbox?mode=all';
  await installTasks(page,[id]);
  await page.route(url=>url.pathname==='/api/notifications',route=>route.fulfill({json:{items:[{
   id:'notice-task-A',title:'核对失败任务',body:'查看同一个任务',source_kind:'task.failed',
   link:'#/diag/task/'+id,created_at:'2026-12-01T01:00:00Z',read_at:'2026-12-01T02:00:00Z',
  }],next_cursor:''}}));
  await app.open(source);
  await openTask(page,0);
  await navigate(page,notifications);
  await press(page,page.locator('.replica-notice-main').first());
  await press(page,page.getByRole('button',{name:'查看原始来源',exact:true}));
  await expect(page.getByTestId('task-detail')).toContainText('本次任务未完成');
  await press(page,page.getByRole('button',{name:'返回通知详情',exact:true}));
  await press(page,page.getByRole('button',{name:'返回通知',exact:true}));
  for(const origin of [source,notifications]){
   await navigate(page,'/diag/recovery?'+new URLSearchParams({returnTo:'#'+origin}));
   await expect(page.getByRole('combobox',{name:'操作排查记录'})).toContainText('上下文任务 A');
   expect((await selectedRecord(page)).task_id).toBe(id);
   const back=page.getByRole('link',{name:'返回这项操作',exact:true});
   await expect(back).toHaveAttribute('href','#'+origin);
   const taskLink=await page.getByRole('link',{name:'查看原任务与恢复',exact:true}).getAttribute('href');
   expect(new URLSearchParams(taskLink!.split('?')[1]).get('returnTo')).toBe('#'+origin);
   await press(page,back);
   await expect(page).toHaveURL(app.origin+'/#'+origin);
  }
 });
 test('profile to inbox to profile targets the profile failure and retains its draft and pending identity',async({page,app})=>{
  await installTasks(page);let failures=0;
  await page.route(/\/foundation-revisions$/,route=>{if(route.request().method()!=='POST')return route.continue();failures++;return route.fulfill({status:503,json:{code:'selection_profile_failure',message:'保存结果尚未确认'}});});
  const profile='/c/'+fid+'/profile';await app.open(profile);await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));
  const editor=page.getByRole('dialog',{name:/^编辑.*的资料$/});await editor.getByLabel('名字',{exact:true}).fill('定位排查后还要保留的草稿');await press(page,editor.getByRole('button',{name:'保存资料',exact:true}));await expect.poll(()=>failures).toBe(1);
  await press(page,editor.getByRole('button',{name:'取消',exact:true}));await press(page,page.getByRole('alertdialog').getByRole('button',{name:'保留草稿并关闭',exact:true}));
  const pending=await page.evaluate(()=>Object.fromEntries(Object.entries(sessionStorage).filter(([key])=>key.includes('approved-command:')&&key.includes('profile:'))));
  await navigate(page,source);await openTask(page,0);await navigate(page,profile);
  await openOperationRecords(page,/^角色详情：待核对/);
  const record=await selectedRecord(page);expect(record.failure.code).toBe('selection_profile_failure');expect(record.task_id).toBeUndefined();
  await expect(page.getByRole('link',{name:'返回这项操作',exact:true})).toHaveAttribute('href','#'+profile);
  await press(page,page.getByRole('link',{name:'返回这项操作',exact:true}));await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));
  await expect(editor.getByLabel('名字',{exact:true})).toHaveValue('定位排查后还要保留的草稿');
  expect(await page.evaluate(()=>Object.fromEntries(Object.entries(sessionStorage).filter(([key])=>key.includes('approved-command:')&&key.includes('profile:'))))).toEqual(pending);expect(failures).toBe(1);
  await app.checkpoint('ui19-profile-context-kept');
 });
 test('missing context or identity never substitutes another record and supports explicit selection',async({page,app})=>{
  await installTasks(page);await app.open(source);await openTask(page,0);await openTask(page,1);
  await navigate(page,'/feed');await openOperationRecords(page);
  await expect(page.getByRole('status')).toContainText('请选择需要核对的操作记录');
  await expect(page.getByRole('link',{name:'下载当前记录',exact:true})).toHaveCount(0);
  await choose(page,'操作排查记录',/^上下文任务 A：待核对/);expect((await selectedRecord(page)).task_id).toBe(tasks[0]);
  const query=new URLSearchParams(new URL(page.url()).hash.split('?')[1]);query.set('record','missing-context-record');
  await navigate(page,'/diag/recovery?'+query.toString());await expect(page.getByRole('status')).toContainText('这份排查记录暂不可用');await expect(page.getByRole('link',{name:'下载当前记录',exact:true})).toHaveCount(0);
  await page.reload();await expect(page.getByRole('status')).toContainText('当前没有临时排查记录');await expect(page.getByRole('link',{name:'下载当前记录',exact:true})).toHaveCount(0);
  await app.checkpoint('ui19-missing-context-empty');
 });
});

test.describe('unread notification source',()=>{
 test.use({journeyScenario:{OPERATIONS:'normal'}});
 test('preserves the unread filter on the actual source link',{tag:'@operation-issue-context'},async({page,app})=>{
  await page.route(url=>url.pathname==='/api/notifications',route=>route.fulfill({json:{items:[{id:'unread-source',title:'核对未读来源',body:'前往核对',source_kind:'capability.requested',fluctlight_id:fid,link:'#/c/'+fid+'/governance/capability/'+fid+'-capability-one',created_at:'2026-12-01T01:00:00Z'}],next_cursor:''}}));
  await app.open('/inbox?mode=unread');
  await press(page,page.locator('.replica-notice-main').first());
  const link=page.getByRole('link',{name:'查看原始来源'});
  await expect(link).toHaveAttribute('href',/returnTo=/);
  const hash=await link.getAttribute('href');
  expect(new URLSearchParams(hash!.split('?')[1]).get('returnTo')).toBe('#/inbox?mode=unread');
  await press(page,link);
  await press(page,page.getByRole('link',{name:'返回收件箱',exact:true}));
  await expect(page).toHaveURL(app.origin+'/#/inbox?mode=unread');
 });
});
