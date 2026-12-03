import {test,expect} from '@playwright/test';
import {expectNoLayoutDefects} from './support/layout';
import {readManifest,verifyBaselines} from './support/baselines.mjs';
import {test as productTest,press} from './support/journey';
const origin='http://127.0.0.1:'+Number(process.env.UI_SCENARIO_PORT||5198);
async function settle(page:any){
 await page.evaluate(()=>document.fonts.ready);
 await expect.poll(()=>page.evaluate(()=>document.getAnimations().filter(a=>a.playState==='running'&&a.effect?.getTiming().iterations!==Infinity).length)).toBe(0);
}
function approved(name:string){
 if(process.env.UI_BASELINE_APPROVAL_REASON)return;
 const store=verifyBaselines(),file=test.info().project.name+'/'+name;
 if(store.status!=='ok'||!readManifest()?.files?.[file])throw Error('UI_BASELINE_UNVERIFIED: '+file);
}
productTest.describe('model call detail tabs',()=>{
 productTest.use({journeyScenario:{DIAGNOSTICS:'normal'}});
 productTest('wake-up details use one row of underline tabs between the source action and content',{tag:'@task-diagnostics'},async({page,app})=>{
  await app.open('/diag?view=calls');
  const reference=await page.getByRole('tablist',{name:'诊断分区'}).getByRole('tab').first().evaluate(el=>{
   const style=getComputedStyle(el);return [style.fontSize,style.lineHeight,style.paddingInlineStart,style.flexGrow];
  });
  await expect(page.locator('[data-model-call-group]').first()).toContainText('调用 2 · 已完成');
  await press(page,page.getByRole('button',{name:'查看主动唤醒详情',exact:true}).first());
  const dialog=page.getByRole('dialog',{name:'主动唤醒',exact:true});
  const previous=dialog.getByRole('button',{name:'上一条调用'});
  if(await previous.isEnabled())await press(page,previous);
  const list=dialog.getByRole('tablist',{name:'调用详情分区'});
  await expect(list).toHaveAttribute('data-variant','line');
  const tabs=list.getByRole('tab');
  await expect(tabs).toHaveText(['请求与返回','只读回放此运行','调用信息']);
  await settle(page);
  for(const tab of await tabs.all())expect(await tab.evaluate(el=>{
   const style=getComputedStyle(el);return [style.fontSize,style.lineHeight,style.paddingInlineStart,style.flexGrow];
  })).toEqual(reference);
  expect(reference[3]).toBe('0');
  await expect(dialog.getByText('记录中的值为空。',{exact:true})).toBeVisible();
  await expect(dialog.locator('pre').filter({hasText:/^null$/})).toHaveCount(0);
  await expect(dialog).not.toContainText(/未记录 (Request|Response)/);
  const strip=(await list.boundingBox())!;
  const frame=(await dialog.boundingBox())!;
  expect(strip.x).toBeGreaterThanOrEqual(frame.x);
  expect(strip.x+strip.width).toBeLessThanOrEqual(frame.x+frame.width);
  const action=(await dialog.getByTestId('diag-drawer-retry').boundingBox())!;
  expect(action.y+action.height).toBeLessThan(strip.y);
  const boxes=await tabs.evaluateAll(nodes=>nodes.map(node=>node.getBoundingClientRect().toJSON()));
  for(const box of boxes){
   expect(Math.abs(box.top-boxes[0].top)).toBeLessThanOrEqual(1);
   expect(box.left).toBeGreaterThanOrEqual(strip.x-1);
   expect(box.right).toBeLessThanOrEqual(strip.x+strip.width+1);
  }
  const panel=dialog.getByRole('tabpanel');
  expect(strip.y+strip.height).toBeLessThan((await panel.boundingBox())!.y);
  await dialog.screenshot({path:productTest.info().outputPath('model-call-detail-tabs.png')});
  for(const tab of await tabs.all()){
   await press(page,tab);
   await expect(tab).toHaveAttribute('aria-selected','true');
   await expect.poll(()=>tab.evaluate(el=>getComputedStyle(el,'::after').opacity)).toBe('1');
   await expect.poll(()=>list.getByRole('tab',{selected:false}).evaluateAll(nodes=>nodes.every(el=>getComputedStyle(el,'::after').opacity==='0'))).toBe(true);
   const indicator=await tab.evaluate(el=>{
    const style=getComputedStyle(el,'::after'),box=el.getBoundingClientRect();
    return {height:parseFloat(style.height),bottom:box.bottom-el.clientTop-parseFloat(style.bottom),clipBottom:el.closest('[role="tablist"]')!.getBoundingClientRect().bottom};
   });
   expect(indicator.height).toBeGreaterThan(0);
   expect(indicator.bottom).toBeLessThanOrEqual(indicator.clipBottom+0.5);
   await expect(panel).toBeVisible();
   if(await tab.textContent()==='只读回放此运行'){
    const replay=dialog.getByTestId('replay-record');
    await expect(replay).toContainText('北京时间');
    await expect(replay).not.toContainText(/T\d\d:\d\d:\d\d.*Z/);
    await press(page,replay.getByRole('button',{name:/^完整回放记录/}));
    await expect(replay.locator('pre')).toContainText(/T\d\d:\d\d:\d\d/);
   }
  }
 });
});
test('diagnostic tabs stay visible and system events keeps its independent action role',{tag:'@task-diagnostics'},async({page})=>{
 if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
 await page.goto(origin+'/?scenario=calls-loop');await settle(page);
 const list=page.getByRole('tablist',{name:'诊断分区',exact:true}),event=page.getByRole('link',{name:'系统事件',exact:true});
 await expect(list.getByRole('tab')).toHaveCount(3);await expect(event).toHaveAttribute('data-variant','outline');
 expect(await event.evaluate(el=>!!el.closest('[role="tablist"]'))).toBe(false);
 const metrics=await Promise.all([list.getByRole('tab').first(),event].map(node=>node.evaluate(el=>{
  const walker=document.createTreeWalker(el,NodeFilter.SHOW_TEXT);let text:Node|null=null;
  while(walker.nextNode())if(walker.currentNode.textContent?.trim()){text=walker.currentNode;break;}
  if(!text)throw Error('Expected a readable control label');
  const range=document.createRange();range.selectNodeContents(text);const style=getComputedStyle(text.parentElement!);
  return {textBottom:range.getBoundingClientRect().bottom,font:style.fontSize,line:style.lineHeight,box:el.getBoundingClientRect().toJSON()};
 })));
 expect(metrics[0].font).toBe(metrics[1].font);expect(metrics[0].line).toBe(metrics[1].line);
 for(const row of metrics)expect(row.box.height).toBeGreaterThanOrEqual(40);
 const strip=(await list.boundingBox())!;
 for(const tab of await list.getByRole('tab').all()){
  await expect(tab).toBeInViewport({ratio:1});const box=(await tab.boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(strip.x-1);expect(box.x+box.width).toBeLessThanOrEqual(strip.x+strip.width+1);
 }
 expect(await list.evaluate(el=>el.scrollLeft)).toBe(0);
 await expect(list).toHaveAttribute('data-overflow-end','false');
 if(page.viewportSize()!.width<640){
  expect(metrics[1].box.top).toBeGreaterThanOrEqual(strip.y+strip.height);
  expect(metrics[1].box.right).toBeLessThanOrEqual(strip.x+strip.width+1);
 }else{
  expect(Math.abs(metrics[0].textBottom-metrics[1].textBottom)).toBeLessThanOrEqual(1);
  expect(metrics[0].box.right).toBeLessThanOrEqual(metrics[1].box.left);
 }
 await page.screenshot({path:test.info().outputPath('diagnostic-tabs-system-events.png')});
 await event.click();await expect(page).toHaveURL(/#\/diag\/events/);
});
test.describe('diagnostic business content',{tag:['@task-diagnostics','@visual']},()=>{
 test('call content, immediate technical navigation, read-only replay and original record',async({page})=>{
  await page.clock.setFixedTime(new Date('2026-11-16T10:30:00+08:00'));
  await page.goto(origin+'/?scenario=calls-long');
  await page.locator('[data-testid^=diag-open-]').first().click();
  const dialog=page.getByRole('dialog').last();
  await expect(dialog.getByRole('tab',{name:'请求与返回'})).toHaveAttribute('data-state','active');
  await settle(page);
  await expectNoLayoutDefects(page,dialog,{minTarget:page.viewportSize()!.width<640?40:0});
  approved('diagnostic-call-content.png');
  await expect(dialog).toHaveScreenshot('diagnostic-call-content.png');
  await dialog.getByRole('button',{name:'技术详情与关联标识',exact:true}).click();
  await expect(dialog.getByRole('tab',{name:'调用信息'})).toHaveAttribute('data-state','active');
  await expect(dialog.locator('[data-ui-detail-fields]')).toBeVisible();
  await dialog.getByRole('tab',{name:'只读回放此运行'}).click();
  await expect(dialog.getByTestId('diagnostic-replay')).toContainText('已读取');
  await expect(dialog.getByTestId('diagnostic-replay')).not.toContainText('读取失败');
  await expect(dialog.getByRole('list',{name:'已读取的运行过程'})).toBeVisible();
  await expect(dialog.getByRole('link',{name:'查看此条完整记录与来源'})).toBeVisible();
  await dialog.getByRole('button',{name:/^完整回放记录/}).click();
  await expect(dialog.getByTestId('replay-record').locator('pre')).toContainText('corr-long');
  await expectNoLayoutDefects(page,dialog,{minTarget:page.viewportSize()!.width<640?40:0});
 });
 test('event list: applied filters stay independent, paging and source remain reachable',async({page})=>{
  await page.clock.setFixedTime(new Date('2026-11-16T10:30:00+08:00'));
  await page.goto(origin+'/?scenario=calls-long#/diag/events');
  const records=page.locator('[data-records]');
  await expect(records.locator('.diagnostic-card')).toHaveCount(3);
  await expect(page.locator('[data-applied]')).toHaveText('已应用：全部记录');
  await expect(records).not.toContainText('本次执行未完成');
  const firstHref=await records.getByRole('link',{name:'完整记录与来源'}).first().getAttribute('href');
  await records.getByRole('button',{name:'下一页系统诊断事件'}).click();
  await expect(records.getByRole('link',{name:'完整记录与来源'}).first()).not.toHaveAttribute('href',firstHref!);
  await records.getByRole('button',{name:'上一页',exact:true}).click();
  await expect(records.getByRole('link',{name:'完整记录与来源'}).first()).toHaveAttribute('href',firstHref!);
  await settle(page);
  await expectNoLayoutDefects(page,page.locator('.diagnostic-page'),{minTarget:page.viewportSize()!.width<640?40:0});
  approved('diagnostic-events.png');
  await expect(page).toHaveScreenshot('diagnostic-events.png');
  await page.getByRole('textbox',{name:'记录内容搜索'}).fill('workflow.failed');
  await page.getByRole('button',{name:'刷新',exact:true}).click();
  await expect(records.locator('.diagnostic-card')).toHaveCount(3);
  await expect(page.locator('[data-applied]')).toHaveText('已应用：全部记录');
  await page.getByRole('button',{name:'查询',exact:true}).click();
  await expect(page.locator('[data-applied]')).toContainText('workflow.failed');
  await expect(records).toContainText('未完成');
  await records.getByRole('link',{name:'完整记录与来源'}).first().click();
  await expect(page).toHaveURL(/diag\/record\/events/);
  await expect(page.getByRole('button',{name:'重新读取实际状态'})).toBeVisible();
 });
 test('Loop groups keep each physical call and allow reading all rounds in one dialog',async({page})=>{
  await page.clock.setFixedTime(new Date('2026-11-16T10:30:00+08:00'));
  await page.goto(origin+'/?scenario=calls-loop');
  const groups=page.locator('[data-model-call-group]');
  await expect(groups).toHaveCount(2);
  const group=groups.first();
  await expect(group.locator('[data-testid^=diag-open-]')).toHaveCount(3);
  const rows=group.locator('[data-testid^=diag-open-]');
  await expect(rows.nth(0)).toContainText('调用 1 · 工具请求');
  await expect(rows.nth(1)).toContainText('调用 2 · 失败');
  await expect(rows.nth(2)).toContainText('调用 3 · 最终响应');
  await expect(page.getByTestId('diagnostic-feed')).toContainText('已读取 3 次调用 · 1 次失败');
  await settle(page);
  await expectNoLayoutDefects(page,page.getByTestId('diagnostic-feed'),{minTarget:page.viewportSize()!.width<640?40:0});
  approved('diagnostic-loop-groups.png');
  await expect(page).toHaveScreenshot('diagnostic-loop-groups.png');
  await rows.nth(0).click();
  const dialog=page.getByRole('dialog').last();
  await expect(dialog.getByRole('status',{name:'同组已读取 3 次，当前查看第 1 条'})).toBeVisible();
  await dialog.getByRole('button',{name:'下一条调用'}).click();
  await expect(page.getByRole('dialog')).toHaveCount(1);
  await expect(dialog.getByRole('region',{name:'调用错误'})).toContainText('provider_unavailable');
  await dialog.getByRole('button',{name:'下一条调用'}).click();
  await expect(dialog).toContainText('second-recorded-model');
  await expect(dialog.getByRole('button',{name:'下一条调用'})).toBeDisabled();
  await dialog.getByRole('button',{name:/^返回内容/}).click();
  await expect(dialog).toContainText('已核对工具结果，给出最终回答。');
  await page.keyboard.press('Escape');
  await expect(rows.nth(0)).toBeFocused();
 });
 test('paged Loop keeps the opened call and its original focus when more rounds arrive',async({page})=>{
  await page.goto(origin+'/?scenario=calls-loop-paged');
  const source=page.getByTestId('diag-open-corr-loop-call-1');
  await expect(source).toBeVisible();
  const original=await source.elementHandle();
  await page.getByRole('button',{name:'加载更多调用'}).click();
  await source.click();
  await expect(page.getByRole('dialog')).toHaveCount(1);
  await expect(page.locator('[data-model-call-group]').first().locator('[data-testid^=diag-open-]')).toHaveCount(3);
  expect(await original!.evaluate(node=>node.isConnected)).toBe(true);
  await expect(page.getByRole('status',{name:'同组已读取 3 次，当前查看第 3 条'})).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(source).toBeFocused();
 });
 test('small phones use the page scroller and keep Loop navigation and diagnostic tabs reachable',async({page})=>{
  test.skip(test.info().project.name!=='phone-390','Small-phone widths are exercised once; main Loop cases cover every project.');
  for(const viewport of [{width:360,height:740},{width:390,height:844},{width:430,height:932}]){
   await page.setViewportSize(viewport);
   await page.goto(origin+'/?scenario=calls-loop');
   await expect(page.locator('[data-model-call-group]').first()).toBeVisible();
   const strip=page.getByRole('tablist',{name:'诊断分区',exact:true}),stripBox=(await strip.boundingBox())!;
   expect(await strip.evaluate(el=>el.scrollLeft)).toBe(0);
   await expect(strip).toHaveAttribute('data-overflow-end','false');
   for(const tab of await strip.getByRole('tab').all()){
    await expect(tab).toBeInViewport({ratio:1});const box=(await tab.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(stripBox.x-1);expect(box.x+box.width).toBeLessThanOrEqual(stripBox.x+stripBox.width+1);
   }
   const independent=(await page.getByRole('link',{name:'系统事件',exact:true}).boundingBox())!;
   expect(independent.y).toBeGreaterThanOrEqual(stripBox.y+stripBox.height);
   const root=page.locator('.workspace-page'),pane=page.locator('.replica-management-main');
   await root.evaluate(el=>el.scrollTop=el.scrollHeight);
   await expect(page.locator('.replica-management > .replica-page-heading')).not.toHaveClass(/is-scrolled/);
   expect(await pane.evaluate(el=>el.scrollTop)).toBe(0);
   expect(await pane.evaluate(el=>getComputedStyle(el).overflowY)).toBe('visible');
   expect(await page.locator('.replica-management-section-header').evaluate(el=>getComputedStyle(el).position)).toBe('static');
   const heights=await page.locator('.replica-management-section-header [role=tab]').evaluateAll(nodes=>nodes.map(node=>node.getBoundingClientRect().height));
   expect(heights).toHaveLength(3);
   expect(heights.every(height=>height>=40)).toBe(true);
   await page.locator('[data-model-call-group]').first().locator('[data-testid^=diag-open-]').first().click();
   const dialog=page.getByRole('dialog').last();
   await dialog.getByRole('button',{name:'下一条调用'}).click();
   await expectNoLayoutDefects(page,dialog,{minTarget:40});
   const action=dialog.getByRole('button',{name:'技术详情与关联标识',exact:true}),close=dialog.locator('[data-slot=dialog-close]');
   const first=(await action.boundingBox())!,second=(await close.boundingBox())!;
   expect(first.x+first.width).toBeLessThanOrEqual(second.x);
   await action.click();
   await expect(dialog.getByRole('tab',{name:'调用信息'})).toHaveAttribute('data-state','active');
   await expect(dialog.locator('.ui-detail-fields__row').first()).toBeInViewport({ratio:1});
   await expect(dialog.getByRole('button',{name:'下一条调用'})).toBeInViewport({ratio:1});
   await page.keyboard.press('Escape');
  }
 });
 test('advanced filter uses shared sheet on phone and retains draft after closing',async({page})=>{
  await page.goto(origin+'/?scenario=calls-long#/diag/events');
  await page.getByRole('button',{name:/更多筛选条件/}).click();
  const mobile=page.viewportSize()!.width<640;
  const scope=mobile?page.getByRole('dialog',{name:'高级筛选'}):page;
  await scope.getByRole('textbox',{name:'关联 ID',exact:true}).fill('corr-failed');
  if(mobile)await scope.getByRole('button',{name:'关闭',exact:true}).click();
  await page.getByRole('button',{name:'查询',exact:true}).click();
  await expect(page.locator('[data-applied]')).toContainText('corr-failed');
  await expect(page.locator('[data-records]')).toContainText('任务详情');
 });
});
