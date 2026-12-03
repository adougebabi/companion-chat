import {readFile} from 'node:fs/promises';
import {test,expect,press,fid,owner} from './support/journey';
import {expectNoLayoutDefects} from './support/layout';

test.describe('UI19 reported paths',{tag:['@technical-entry-policy']},()=>{
 test.use({journeyScenario:{OPERATIONS:'normal',DIAGNOSTICS:'normal'}});
 test('developer preference cannot restore raw task controls through Inbox source',async({page,app})=>{
  await page.addInitScript(actor=>sessionStorage.setItem('fluctlight:developer-details:'+actor,'true'),owner);
  let selectedTask='',modelReads=0,workflowReads=0;
  const steps=[{id:'original-step-private',event_type:'lifecycle.workflow.failed',status:'failed',at:'2026-12-01T00:00:00Z',details:{original:'PRIVATE_LIFECYCLE_ORIGINAL',flag:false,count:0}}];
  await page.route('**/api/diagnostics/tasks/*',route=>{selectedTask=decodeURIComponent(new URL(route.request().url()).pathname.split('/').at(-1)!);return route.fulfill({json:{task_id:selectedTask,workflow_id:'ui19-source-workflow',fluctlight_id:fid,kind:'goal.plan',status:'failed',correlation_id:'ui19-model-correlation',steps,has_more_steps:true}});});
  await page.route('**/api/workflow-controls/ui19-source-workflow',route=>{workflowReads++;return route.fulfill({json:{intent:{intent_id:selectedTask,intent_type:'goal.plan',status:'failed',revision:1},runtime_state:'available',runtime:{run_id:'original-run',status:'failed'},allowed_actions:['restart','reset'],commands:[]}});});
  await page.route('**/api/diagnostic-records/model-runs?*',route=>{modelReads++;return route.fulfill({json:{items:[],next_cursor:''}});});
  await app.open('/inbox?mode=pending');
  await press(page,page.locator('[data-pending-kind="failed_task"]').getByRole('link',{name:'打开来源',exact:true}).first());
  const dialog=page.getByRole('dialog',{name:'任务记录',exact:true}),detail=dialog.getByTestId('task-detail');
  await expect(detail).toHaveAttribute('data-task-surface','business');await expect(dialog.getByRole('tab',{name:'模型调用',exact:true})).toHaveCount(0);
  for(const tab of await dialog.getByRole('tab').all()){
   await press(page,tab);
   await expect(dialog.locator('pre,a[download],[aria-label^="复制"]')).toHaveCount(0);
   await expect(dialog.getByRole('button',{name:/原始记录|完整任务记录|下载|执行历史与检查点|管理命令与技术详情/,includeHidden:true})).toHaveCount(0);
   await expectNoLayoutDefects(page,dialog,{minTarget:page.viewportSize()!.width<640?40:0});
  }
  expect(workflowReads).toBe(0);
  await press(page,dialog.getByRole('button',{name:'查看可用恢复操作'}));
  await expect(dialog.getByRole('button',{name:'重试任务',exact:true})).toBeEnabled();await expect(dialog.getByRole('button',{name:'从检查点重新执行',exact:true})).toHaveCount(0);expect(modelReads).toBe(0);
  await press(page,dialog.getByRole('button',{name:'返回通知',exact:true}));
  await app.open('/diag?view=tasks&taskId='+encodeURIComponent(selectedTask));
  const diagnostic=page.getByTestId('task-detail');await expect(diagnostic).toHaveAttribute('data-task-surface','diagnostic');
  await press(page,diagnostic.getByRole('button',{name:'生命周期原始记录',exact:true}));
  const downloading=page.waitForEvent('download');await press(page,diagnostic.getByRole('button',{name:'下载原始记录',exact:true}));
  const file=await downloading;expect(JSON.parse(await readFile((await file.path())!,'utf8'))).toEqual(steps);
  expect((await app.traffic()).filter(row=>row.method==='POST'&&row.path.startsWith('/api/workflow-controls/'))).toHaveLength(0);
 });

 for(const stage of ['proposal','accept','no-tracking'] as const)test('profile failure keeps received diagnostic metadata: '+stage,async({page,app})=>{
  const code='ui19_profile_save_failed',tracking={request_id:'server-request-ui19',correlation_id:'server-correlation-ui19',trace_id:'server-trace-ui19'},headers:Record<string,string>=stage==='no-tracking'?{}:{'x-request-id':'header-request-ui19','traceparent':'00-original-trace-parent'};
  let failures=0;
  const failing=stage==='accept'?/\/foundation-revisions\/[^/]+\/accept$/:/\/foundation-revisions$/;
  await page.route(failing,route=>{if(route.request().method()!=='POST')return route.continue();failures++;return route.fulfill({status:stage==='accept'?422:503,json:{code,message:'PRIVATE_PROFILE_PROVIDER_FAILURE',...(stage==='no-tracking'?{}:{request_id:'body-request-ui19',details:{...tracking,future:{flag:false,count:0,missing:null}}})},headers});});
  await app.open('/c/'+fid+'/profile');await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));
  const editor=page.getByRole('dialog',{name:/^编辑.*的资料$/});await editor.getByLabel('名字',{exact:true}).fill('失败后保留的档案编辑');
  await press(page,editor.getByRole('button',{name:'保存资料',exact:true}));await expect.poll(()=>failures).toBe(1);
  await expect(editor).not.toContainText(/PRIVATE_PROFILE_PROVIDER_FAILURE|ui19_profile_save_failed|server-trace-ui19/);
  await press(page,editor.getByRole('button',{name:'取消',exact:true}));
  const discard=page.getByRole('alertdialog',{name:'放下这次修改？',exact:true});if(await discard.isVisible())await press(page,discard.getByRole('button',{name:'放弃修改',exact:true}));
  await expect(editor).toHaveCount(0);await press(page,page.locator('[data-technical-entry="global-workspace"]'));
  await expect(page).toHaveURL(/#\/diag\/recovery/);await expect(page.getByText(code,{exact:true}).first()).toBeVisible();
  if(stage==='no-tracking')await expect(page.getByRole('note').filter({hasText:'服务端响应未包含追踪标识'})).toBeVisible();
  else{await expect(page.getByText(tracking.trace_id,{exact:true}).first()).toBeVisible();await expect(page.getByText('header-request-ui19',{exact:true}).first()).toBeVisible();}
  const downloading=page.waitForEvent('download');await press(page,page.getByRole('link',{name:'下载当前记录',exact:true}));const file=await downloading,data=JSON.parse(await readFile((await file.path())!,'utf8'));
  let failure=data.failure;while(failure.cause)failure=failure.cause;
  expect(failure.code).toBe(code);expect(failure.status).toBe(stage==='accept'?422:503);expect(data.request_id).toBeUndefined();expect(data.original_input).toContain('失败后保留的档案编辑');
  if(stage==='no-tracking'){expect(failure.transport.identifiers).toEqual({});expect(failure.transport.headers).toEqual({});}
  else{expect(failure.details).toMatchObject(tracking);expect(failure.transport.headers['x-request-id']).toBe('header-request-ui19');expect(failure.transport.identifiers.request_id).toBe('body-request-ui19');}
  await expectNoLayoutDefects(page,page.locator('.workspace-page'),{minTarget:page.viewportSize()!.width<640?40:0});expect(failures).toBe(1);
 });
});

test.describe('business task read errors',()=>{
 test.use({journeyScenario:{OPERATIONS:'normal',DIAGNOSTICS:'normal'}});
 test('disconnected task read keeps a browser-sourced failure with no HTTP status',{tag:'@technical-entry-policy'},async({page,app})=>{
  await page.route('**/api/diagnostics/tasks/*',route=>route.abort('internetdisconnected'));
  await app.open('/inbox?mode=pending');
  await press(page,page.locator('[data-pending-kind="failed_task"]').getByRole('link',{name:'打开来源'}).first());
  const dialog=page.getByRole('dialog',{name:'任务记录'});
  await expect(dialog).toContainText('任务暂时无法读取');
  await press(page,dialog.getByRole('button',{name:'返回通知'}));
  await press(page,page.locator('[data-technical-entry="global-workspace"]'));
  const facts=page.locator('section').filter({has:page.getByRole('heading',{name:'失败诊断',exact:true})}).last();
  await expect(facts).toContainText('browser_network_error');
  await expect(facts).toContainText('浏览器生成');
  await expect(facts).toContainText('未收到 HTTP 响应');
  await expect(facts.getByText('HTTP 状态',{exact:true})).toHaveCount(0);
 });
test('a failed business task read remains available after closing the dialog',{tag:'@technical-entry-policy'},async({page,app})=>{
 await page.route('**/api/diagnostics/tasks/*',route=>route.fulfill({status:403,json:{code:'business_task_forbidden',message:'该任务不可读取'}}));
 await app.open('/inbox?mode=pending');
 await press(page,page.locator('[data-pending-kind="failed_task"]').getByRole('link',{name:'打开来源'}).first());
 const dialog=page.getByRole('dialog',{name:'任务记录'});
 await expect(dialog).toContainText('任务暂时无法读取');
 await press(page,dialog.getByRole('button',{name:'返回通知'}));
 await press(page,page.locator('[data-technical-entry="global-workspace"]'));
 await expect(page.getByText('business_task_forbidden',{exact:true}).first()).toBeVisible();
 await expect(page.getByText('403',{exact:true}).first()).toBeVisible();
});
});

for(const [label,path,endpoint] of [
 ['配置','/settings?section=服务地址','/api/configuration-catalog'],
 ['衣柜','/c/'+fid+'/life/wardrobe','/api/fluctlights/'+fid+'/wardrobe'],
 ['约定','/c/'+fid+'/life/schedule?tab=promises','/api/fluctlights/'+fid+'/promises'],
])test(label+'整页读取失败可从全局定位',{tag:'@technical-entry-policy'},async({page,app})=>{
 await page.route(url=>url.pathname===endpoint,route=>route.fulfill({status:503,json:{code:'fixture_page_failure',message:'暂不可读取'}}));
 await app.open(path);
 await press(page,page.locator('[data-technical-entry="global-workspace"]'));
 await expect(page.getByRole('combobox',{name:'操作排查记录'})).toContainText(label);
 await expect(page.getByText('fixture_page_failure',{exact:true}).first()).toBeVisible();
});
