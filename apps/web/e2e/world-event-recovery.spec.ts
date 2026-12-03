import type {Page} from '@playwright/test';
import {test,expect,press,choose,fid,type JourneyApp} from './support/journey';

const templateId='event-copy-template',runId='event-copy-run';
const template={id:templateId,world_id:'fixture-world',name:'阵雨检查与恢复',enabled:true,revision:2,definition:{description:'用于核对失败后的阅读和排查路径。',trigger:{mode:'automatic',interval_minutes:60,cooldown_minutes:120,probability:0},condition:{day:'daily',require_presence:false,place_ids:[]},effects:[]}};
const run={id:runId,world_id:'fixture-world',template_id:templateId,revision:3,template_revision:2,status:'failed',recovery_status:'failed',due_at:'2026-12-01T01:00:00Z',expires_at:'2026-12-01T02:00:00Z',result:{reason:'检查尚未完成',extra:{unknown_value:false,count:0}},recovery_result:{status:'failed'}};

async function checkRecovery(page:Page,app:JourneyApp){
 let healthy=false;
 const failedTemplate=()=>({...template,...(healthy?{}:{error_code:'fixture_template_check_failure'})});
 const failedRun=()=>({...run,...(healthy?{status:'applied',recovery_status:'completed'}:{error_code:'fixture_execution_failure'}),recovery_result:{status:healthy?'already_resolved':'failed',...(healthy?{}:{error_code:'fixture_recovery_failure'})}});
 await page.route('**/api/fluctlights/'+fid+'/world/templates**',route=>{
  if(route.request().method()!=='GET')return route.continue();
  const path=new URL(route.request().url()).pathname;
  if(path.endsWith('/templates'))return route.fulfill({json:{items:[failedTemplate()]}});
  if(path.endsWith('/runs/'+runId))return route.fulfill({json:failedRun()});
  if(path.endsWith('/runs'))return route.fulfill({json:{items:[failedRun()],next_cursor:''}});
  if(path.endsWith('/'+templateId))return route.fulfill({json:failedTemplate()});
  return route.continue();
 });
 const source='/c/'+fid+'/world/settings?template='+templateId+'&run='+runId;
 await app.open(source);
 const main=page.locator('main'),entry=page.locator('[data-technical-entry="global-workspace"]');
 await expect(main).toContainText('模板检查未完成。');
 await expect(main).toContainText('事件执行未完成。');
 await expect(main).toContainText('上次恢复尝试失败。');
 await expect(main).not.toContainText('可下载原始记录');
 await expect(page.getByRole('button',{name:'下载原始记录',exact:true})).toHaveCount(0);
 await expect(entry).toContainText('（3）');
 await app.checkpoint('world-event-failures');
 await expect(entry).toBeInViewport();
 await press(page,main.getByRole('link',{name:'事件执行未完成',exact:true}));
 await expect(page).toHaveURL(/#\/diag\/recovery/);
 await expect(page.getByRole('combobox',{name:'操作排查记录',exact:true})).toContainText('事件执行未完成');
 await expect(main).toContainText('该业务记录未包含追踪标识');
 await expect(main).not.toContainText('此前打开的快照');
 for(const [title,code,record] of [
  ['模板检查未完成','fixture_template_check_failure',failedTemplate()],
  ['事件执行未完成','fixture_execution_failure',failedRun()],
  ['事件恢复尝试失败','fixture_recovery_failure',failedRun()],
 ] as const){
  await choose(page,'操作排查记录',new RegExp('^'+title));
  await expect(page.getByRole('combobox',{name:'操作排查记录',exact:true})).toContainText(title);
  await expect(main).toContainText(code);
  const href=await page.getByRole('link',{name:'下载当前记录',exact:true}).getAttribute('href');
  const snapshot=JSON.parse(decodeURIComponent(href!.slice(href!.indexOf(',')+1)));
  expect(snapshot.record).toEqual(record);
  expect(snapshot.failure.code).toBe(code);
  expect(snapshot.fluctlight_id).toBe(fid);
  await expect(page.getByRole('link',{name:'返回这项操作',exact:true})).toHaveAttribute('href',new RegExp('template='+templateId));
 }
 await press(page,page.getByRole('link',{name:'返回来源页面',exact:true}));
 await expect(page).toHaveURL(app.origin+'/#'+source);
 healthy=true;
 await press(page,page.getByRole('button',{name:'重读模板与执行',exact:true}));
 await expect(entry).toHaveCount(0);
 await expect(main).not.toContainText('查看操作排查记录');
 expect((await app.traffic()).filter(row=>row.method!=='GET')).toEqual([]);
 await app.checkpoint('world-event-reread-recovered');
}

test('world event failures use the global diagnostic entry and recover by rereading',{tag:'@world-event-recovery'},async({page,app})=>{await checkRecovery(page,app);});
test('world event recovery at the requested 1280 by 800 viewport',{tag:'@world-event-recovery'},async({page,app},info)=>{
 test.skip(info.project.name!=='desktop-1440','1280×800 is an additional desktop check');
 await page.setViewportSize({width:1280,height:800});await checkRecovery(page,app);
});

for(const operation of ['trigger','retry'] as const)test('failed world command retains response details: '+operation,{tag:'@world-event-recovery'},async({page,app})=>{
 await page.clock.setFixedTime(new Date('2026-12-01T01:30:00Z'));
 let writes=0;
 await page.route('**/api/fluctlights/'+fid+'/world/templates**',route=>{
  const path=new URL(route.request().url()).pathname;
  if(route.request().method()==='POST'){
   writes++;
   return route.fulfill({status:500,json:{code:'fixture_command_error',message:'命令失败',correlation_id:'world-command-500'}});
  }
  if(path.endsWith('/templates'))return route.fulfill({json:{items:[template]}});
  if(path.endsWith('/runs/'+runId))return route.fulfill({json:run});
  if(path.endsWith('/runs'))return route.fulfill({json:{items:[run],next_cursor:''}});
  return route.fulfill({json:template});
 });
 await app.open('/c/'+fid+'/world/settings?template='+templateId+'&run='+runId);
 if(operation==='trigger')await page.getByRole('textbox',{name:'本次触发原因'}).fill('检查失败回执');
 await press(page,page.getByRole('button',{name:operation==='retry'?'重试原窗口失败执行':'提交受控触发',exact:true}));
 await expect.poll(()=>writes).toBe(1);
 await expect(page.locator('[data-command-error]')).toBeVisible();
 await press(page,page.locator('[data-technical-entry="global-workspace"]'));
 await expect(page.locator('main')).toContainText('fixture_command_error');
 await expect(page.locator('main')).toContainText('world-command-500');
});

for(const single of ['template','recovery'] as const)test('first screen identifies an isolated '+single+' failure',{tag:'@world-event-recovery'},async({page,app})=>{
 const title=single==='template'?'模板检查未完成':'事件恢复尝试失败';
 const selectedTemplate={...template,error_code:single==='template'?'template_check_failed':''};
 const selectedRun={...run,status:'applied',recovery_result:single==='recovery'?{error_code:'recovery_failed',trace_id:'fixture-recovery-trace'}:{}};
 await page.route('**/api/fluctlights/'+fid+'/world/templates**',route=>{
  const path=new URL(route.request().url()).pathname;
  return route.fulfill({json:path.endsWith('/templates')?{items:[selectedTemplate]}:path.endsWith('/runs')?{items:[selectedRun],next_cursor:''}:path.endsWith('/runs/'+runId)?selectedRun:selectedTemplate});
 });
 await app.open('/c/'+fid+'/world/settings?template='+templateId+'&run='+runId);
 const entry=page.locator('[data-technical-entry="global-workspace"]');
 await expect(entry).toContainText(title);
 await expect(entry).toBeInViewport();
 if(page.viewportSize()!.width<640){
  await expect(page.locator('.mobile-app-bar').getByRole('button',{name:/操作排查记录/})).toBeVisible();
 }else{
  const content=await page.locator('.workspace-page > .page-content').last().boundingBox();
  const button=await entry.boundingBox();
  expect(Math.abs(button!.x-content!.x)).toBeLessThanOrEqual(1);
 }
 await press(page,entry);
 await expect(page.getByRole('combobox',{name:'操作排查记录'})).toContainText(title);
 if(single==='recovery')await expect(page.getByText('fixture-recovery-trace',{exact:true}).first()).toBeVisible();
});
