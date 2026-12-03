import {journey,test,expect,press,choose,fid} from './support/journey';

test.describe('notification and source navigation',()=>{
 test.use({journeyScenario:{OPERATIONS:'normal',DIAGNOSTICS:'normal'}});
 journey('inbox',async({page,app})=>{
  await app.open('/inbox');const state=async()=>(await(await page.request.get(app.origin+'/fixture/operations/status')).json());
  await choose(page,'通知角色范围','林岚 · 验收样本');await expect(page.getByRole('tab',{name:/^未读 2\+$/})).toBeVisible();await press(page,page.getByRole('button',{name:'读取更多通知',exact:true}));await expect(page.getByRole('tab',{name:'未读 3',exact:true})).toBeVisible();
  const first=page.locator('.replica-notice').filter({hasText:'阅读记录需要你核对'});await press(page,first.getByRole('button',{name:'标为已读',exact:true}));expect((await state()).notices.find((row:any)=>row.id==='notice-capability').read_at).toBeTruthy();expect((await state()).pending.capability).toHaveLength(4);
  await press(page,page.getByRole('tab',{name:'未读 2',exact:true}));await expect(first).toHaveCount(0);await press(page,page.getByRole('tab',{name:/^全部通知/}));await press(page,page.locator('.replica-notice-main').filter({hasText:'一项运行准备需要继续'}));const notice=page.getByRole('dialog',{name:'一项运行准备需要继续',exact:true});await press(page,notice.getByRole('button',{name:'查看原始来源',exact:true}));const task=page.getByRole('dialog',{name:'任务记录',exact:true});await press(page,task.getByRole('button',{name:'查看可用恢复操作'}));await expect(task.getByRole('button',{name:'重试任务',exact:true})).toBeVisible();await press(page,task.getByRole('button',{name:'返回通知详情',exact:true}));await expect(notice).toBeVisible();await press(page,notice.getByRole('button',{name:'返回通知',exact:true}));
  await press(page,page.locator('.replica-notice-main').filter({hasText:'阅读记录需要你核对'}));await press(page,page.getByRole('dialog',{name:'阅读记录需要你核对',exact:true}).getByRole('link',{name:'查看原始来源',exact:true}));await expect(page.getByRole('button',{name:'开始评估',exact:true})).toBeVisible();await press(page,page.getByRole('link',{name:'返回收件箱',exact:true}));await expect(page).toHaveURL(app.origin+'/#/inbox?charId='+fid);
  await press(page,page.getByRole('button',{name:'全部标为已读',exact:true}));const after=await state();expect(after.notices.filter((row:any)=>row.id!=='notice-late').every((row:any)=>!!row.read_at)).toBe(true);expect(after.notices.find((row:any)=>row.id==='notice-late').read_at).toBeNull();expect(after.pending.capability).toHaveLength(4);await press(page,page.getByRole('button',{name:'重新读取通知',exact:true}));await expect(page.getByRole('tab',{name:/^未读 /})).toBeVisible();
  await press(page,page.getByRole('button',{name:'重新读取待处理来源',exact:true}));await choose(page,'通知角色范围','季川 · 验收样本');await expect(page.locator('.replica-notice-main').filter({hasText:'另一位角色的能力需求'})).toBeVisible();expect((await app.traffic()).some(row=>row.path==='/api/pending'&&row.query?.fluctlightId==='fluctlight-fixture-two')).toBe(true);
 });
});

for(const mode of ['normal','partial-once'])test.describe('pending source '+mode,()=>{
 test.use({journeyScenario:{OPERATIONS:mode,DIAGNOSTICS:'normal'}});
 journey('pending',async({page,app})=>{
  await app.open('/diag/pending');await expect(page).toHaveURL(/#\/inbox\?mode=pending/);
  await expect(page.locator('[data-pending-page]')).toHaveCount(0);await expect(page.locator('.replica-inbox-layout')).toHaveAttribute('data-mode','pending');
  if(mode==='partial-once'){
   await expect(page.getByText('需要你决定的事项暂未完整读到',{exact:true})).toBeVisible();
   const before=(await app.traffic()).filter(row=>row.path==='/api/notifications').length;
   await press(page,page.locator('[data-pending-kind="persona_proposal"]').getByRole('button',{name:'重新读取通知来源',exact:true}));
   await expect(page.getByText('需要你决定的事项暂未完整读到',{exact:true})).toHaveCount(0);
   expect((await app.traffic()).filter(row=>row.path==='/api/notifications')).toHaveLength(before);
  }
  await choose(page,'通知角色范围','林岚 · 验收样本');
  expect(new URL(page.url().split('#')[1],app.origin).searchParams.get('charId')).toBe(fid);
  const caps=page.locator('[data-pending-kind="capability"]');await expect(caps.locator('[data-ui-record-item]')).toHaveCount(2);
  const firstPage=await caps.locator('.ui-record-item__title').allTextContents();
  await press(page,caps.getByRole('button',{name:'读取更多能力请求',exact:true}));
  await expect(caps).toContainText('查阅已保存的画作来源');await expect(caps.locator('[data-ui-record-item]')).toHaveCount(3);
  // The shared reader retains preceding pages, so their actions stay directly
  // reachable instead of requiring a second pagination implementation.
  expect((await caps.locator('.ui-record-item__title').allTextContents()).slice(0,2)).toEqual(firstPage);
  const source=caps.locator('[data-ui-record-item]').first().getByRole('link',{name:'打开来源',exact:true});
  expect(new URL((await source.getAttribute('href'))!.slice(1),app.origin).searchParams.get('returnTo')).toBe('#/inbox?mode=pending&charId='+fid);
  await press(page,source);await expect(page).toHaveURL(/\/governance\/capability\//);
  for(const [title,status]of [['开始评估','reviewing'],['接受需求','accepted']]){await press(page,page.getByRole('button',{name:title,exact:true}));const form=page.getByRole('dialog',{name:title,exact:true});await form.getByRole('textbox',{name:'操作理由',exact:true}).fill('从待处理来源核对 '+status);await press(page,form.getByRole('button',{name:'确认提交',exact:true}));await expect(form).toHaveCount(0);if(status==='reviewing'){await press(page,page.getByRole('link',{name:'返回待处理事项',exact:true}));await expect(caps).toContainText('查阅自己的阅读记录');await expect(page.getByRole('combobox',{name:'通知角色范围',exact:true})).toHaveText('林岚 · 验收样本');await press(page,caps.locator('[data-ui-record-item]').first().getByRole('link',{name:'打开来源',exact:true}));}}
  await press(page,page.getByRole('link',{name:'返回待处理事项',exact:true}));await expect(caps).not.toContainText('查阅自己的阅读记录');await expect(caps.locator('[data-ui-record-item]')).toHaveCount(2);
  const proposals=page.locator('[data-pending-kind="persona_proposal"]');await press(page,proposals.getByRole('link',{name:'打开来源',exact:true}));await press(page,page.getByRole('button',{name:'拒绝提议',exact:true}));const reject=page.getByRole('dialog',{name:'拒绝提议',exact:true});await reject.getByRole('textbox',{name:'操作理由',exact:true}).fill('保留目前身份，拒绝这次提议');await press(page,reject.getByRole('button',{name:'确认提交',exact:true}));await expect(reject).toHaveCount(0);await press(page,page.getByRole('link',{name:'返回待处理事项',exact:true}));await expect(page.locator('.replica-inbox-section-heading [data-slot="badge"]')).toHaveText('2');
  await expect(page.getByRole('heading',{name:'服务状态',exact:true})).toBeVisible();await expect(page.locator('[data-pending-kind="failed_task"]')).toContainText('运行准备检查');await choose(page,'通知角色范围','所有角色');await expect(page.locator('.replica-inbox-section-heading [data-slot="badge"]')).toHaveText('4');await press(page,page.getByRole('tab',{name:/^全部通知/}));await expect(page).toHaveURL(/\/inbox$/);
 });
});
