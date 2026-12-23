import {journey,test,expect,press,choose,fid,owner} from './support/journey';
const base='/api/fluctlights/'+fid;

for(const [label,originator] of [['another member','fluctlight-fixture-two'],['no original member',null]] as const){
 test('current shared world accepts '+label,{tag:['@journeys']},async({page,app})=>{
  if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
  await page.route('**'+base+'/world',async route=>{
   const response=await route.fetch(),value=await response.json();
   value.world.fluctlight_id=originator;
   await route.fulfill({response,json:value});
  });
  await app.open('/c/'+fid+'/world');
  await expect(page.getByText('温和魔法世界',{exact:true}).first()).toBeVisible();
  for(const path of ['people','people/list','people/npcs']){
   await app.open('/c/'+fid+'/'+path);
   await expect(page.getByRole('button',{name:'查看人物 苏禾',exact:true})).toBeVisible();
   await expect(page.getByText('当前世界不属于此角色。',{exact:true})).toHaveCount(0);
   await app.checkpoint('shared-world-'+path.replaceAll('/','-'));
  }
 });
}

test('people rejects records from a different current world',{tag:['@journeys']},async({page,app})=>{
 await page.route('**'+base+'/npcs',async route=>{
  const response=await route.fetch(),value=await response.json();
  value.items[0].world_id='another-world';
  await route.fulfill({response,json:value});
 });
 await app.open('/c/'+fid+'/people');
 await expect(page.getByText('人物、地点与当前世界范围不匹配，请重新读取。',{exact:true})).toBeVisible();
 await expect(page.getByRole('button',{name:'查看人物 苏禾',exact:true})).toHaveCount(0);
 await app.checkpoint('people-world-scope-error');
});

test.describe('people definitions own the canonical runtime',()=>{
 test.use({journeyScenario:{STUDIO:null}});
 journey('people-definition',async({page,app})=>{
  await app.open('/c/'+fid+'/people');await press(page,page.getByRole('button',{name:'新增世界人物',exact:true}));const form=page.getByRole('dialog',{name:'新增世界人物',exact:true});
  await form.getByLabel('名字',{exact:true}).fill('许棠');await form.getByLabel('职业 / 身份',{exact:true}).fill('修书师');await form.getByLabel('背景与性格',{exact:true}).fill('喜欢安静修补旧书，也愿意听人讲书中的故事。');await choose(page,'常在的地点','迟山书店');
  await press(page,form.getByRole('button',{name:'保存人物定义',exact:true}));const saved=page.getByRole('dialog',{name:'许棠',exact:true});
  expect((await(await page.request.get(app.origin+base+'/npcs')).json()).items.some((r:any)=>r.name==='许棠')).toBe(false);
  await press(page,saved.getByRole('button',{name:'发布此保存版本',exact:true}));const publishing=page.getByRole('dialog',{name:'发布人物保存版本',exact:true});await press(page,publishing.getByRole('button',{name:'确认发布人物定义',exact:true}));await expect(publishing).toHaveCount(0);
  expect((await(await page.request.get(app.origin+base+'/npcs')).json()).items.some((r:any)=>r.name==='许棠')).toBe(false);
  await press(page,saved.getByRole('button',{name:'读取实际应用差异',exact:true}));await expect(saved.getByRole('button',{name:'明确应用到世界',exact:true})).toBeEnabled();await press(page,saved.getByRole('button',{name:'明确应用到世界',exact:true}));const apply=page.getByRole('dialog',{name:'明确应用人物到世界',exact:true});await press(page,apply.getByRole('button',{name:'确认应用已发布定义',exact:true}));await expect(apply).toHaveCount(0);await expect(saved).toHaveCount(0);
  await press(page,page.getByRole('button',{name:'查看人物 许棠',exact:true}));await expect(saved).toContainText('尚未读到当前人格的结识记录');await expect(saved).toContainText('修书师');
  const actual=(await(await page.request.get(app.origin+base+'/npcs')).json()).items.find((r:any)=>r.name==='许棠');expect(actual.source_resource_id).toBeTruthy();expect(actual.source_version).toBeTruthy();
 });
});

journey('people-edit',async({page,app})=>{
 await app.open('/c/'+fid+'/people');await page.getByLabel('搜索名字、身份或故事',{exact:true}).fill('不存在的人物');await expect(page.getByText('没有找到这个人',{exact:false})).toBeVisible();await press(page,page.getByRole('button',{name:'清除筛选',exact:true}));
 await press(page,page.getByRole('button',{name:'查看人物 苏禾',exact:true}));const detail=page.getByRole('dialog',{name:'苏禾',exact:true});await press(page,detail.getByRole('button',{name:'编辑人物资料',exact:true}));const form=page.getByRole('dialog',{name:'编辑世界人物',exact:true});
 await form.getByLabel('职业 / 身份',{exact:true}).fill('尚未保存的职业');await press(page,form.getByRole('button',{name:'取消',exact:true}));await expect(detail).not.toContainText('尚未保存的职业');
 await press(page,detail.getByRole('button',{name:'编辑人物资料',exact:true}));await form.getByLabel('职业 / 身份',{exact:true}).fill('整理旧书的店员');await press(page,form.getByRole('button',{name:'生活规律、出现与归档',exact:true}));await choose(page,'位置模式','按生活规律预计');await press(page,form.getByRole('button',{name:'添加生活规律',exact:true}));await choose(page,'规律2适用日','工作日');for(const label of ['规律2开始','规律2结束'])await expect(form.getByLabel(label,{exact:true})).toHaveAttribute('placeholder','例如 09:30');await form.getByLabel('规律2开始',{exact:true}).fill('10:00');await form.getByLabel('规律2结束',{exact:true}).fill('12:00');await form.getByLabel('规律2活动',{exact:true}).fill('修补旧书并整理阅读记录');await choose(page,'规律2地点','迟山书店');await app.checkpoint('people-routine-form');await choose(page,'人物状态','归档并保留历史');await press(page,form.getByRole('button',{name:'保存人物',exact:true}));await expect(form).toHaveCount(0);await expect(detail).toContainText('整理旧书的店员');await press(page,detail.getByRole('button',{name:'关闭',exact:true}));
 await choose(page,'人物范围','已归档人物');await expect(page.getByRole('button',{name:'查看人物 苏禾',exact:true})).toBeVisible();
 await press(page,page.getByRole('button',{name:'查看人物 旧同事',exact:true}));const old=page.getByRole('dialog',{name:'旧同事',exact:true});await press(page,old.getByRole('button',{name:'人物管理',exact:true}));const management=page.getByRole('dialog',{name:'人物管理与治理',exact:true});await press(page,management.getByRole('button',{name:'移除无引用人物',exact:true}));const deletion=page.getByRole('dialog',{name:'移除「旧同事」？',exact:true});await deletion.getByLabel('人物移除说明',{exact:true}).fill('删除无关系无接触引用的隔离旧样本');await press(page,deletion.getByRole('button',{name:'确认移除人物',exact:true}));await expect(deletion).toHaveCount(0);await expect(page.getByRole('button',{name:'查看人物 旧同事',exact:true})).toHaveCount(0);
 await page.reload();await choose(page,'人物范围','已归档人物');await press(page,page.getByRole('button',{name:'查看人物 苏禾',exact:true}));await expect(detail).toContainText('整理旧书的店员');await press(page,detail.getByRole('button',{name:'编辑人物资料',exact:true}));await press(page,form.getByRole('button',{name:'生活规律、出现与归档',exact:true}));await expect(form.getByLabel('规律2活动',{exact:true})).toHaveValue('修补旧书并整理阅读记录');await press(page,form.getByRole('button',{name:'移除规律',exact:true}).last());await press(page,form.getByRole('button',{name:'取消',exact:true}));await press(page,detail.getByRole('button',{name:'编辑人物资料',exact:true}));await press(page,form.getByRole('button',{name:'生活规律、出现与归档',exact:true}));await expect(form.getByLabel('规律2活动',{exact:true})).toHaveValue('修补旧书并整理阅读记录');await press(page,form.getByRole('button',{name:'取消',exact:true}));
});

journey('people-contact',async({page,app})=>{
 await app.open('/c/'+fid+'/people');await press(page,page.getByRole('button',{name:'查看人物 陈渡',exact:true}));const detail=page.getByRole('dialog',{name:'陈渡',exact:true});await expect(detail).toContainText('尚未读到当前人格的结识记录');await press(page,detail.getByRole('button',{name:'记录实际接触',exact:true}));const form=page.getByRole('dialog',{name:'记录已实际发生的接触',exact:true});
 await choose(page,'接触地点','迟山书店');await press(page,form.getByRole('checkbox',{name:'使用含时区偏移的时间',exact:true}));
 await form.getByLabel('开始时间',{exact:true}).fill('2026-11-27T10:00:00+08:00');await form.getByLabel('结束时间',{exact:true}).fill('2026-11-27T10:30:00+08:00');await form.getByLabel('实际经过',{exact:true}).fill('在书店归还借阅的画册，并交流了扉页上的速写。');
 await press(page,form.getByRole('button',{name:'确认记录实际接触',exact:true}));await expect(form.getByRole('alert').first()).toBeVisible();await press(page,form.getByRole('checkbox',{name:'确认接触实际发生',exact:true}));
 const posted=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname.endsWith('/encounters'));await press(page,form.getByRole('button',{name:'确认记录实际接触',exact:true}));const receipt=await(await posted).json();await expect(form).toHaveCount(0);await expect(detail).toContainText('已经结识');
 await press(page,detail.getByRole('button',{name:'接触、在场与相遇记录',exact:true}));await press(page,detail.getByRole('tab',{name:'接触记录',exact:true}));const row=detail.locator('.companion-timeline > div').filter({hasText:'在书店归还借阅的画册'});await press(page,row.getByRole('button',{name:'详情',exact:true}));const record=page.getByRole('dialog',{name:'接触记录',exact:true});await expect(record).toContainText('已关联关系记录');await expect(record).toContainText('已关联记忆记录');
 await press(page,record.getByRole('link',{name:'查看实际生活事件',exact:true}));await expect(page).toHaveURL(/world\/event/);await expect(page.getByTestId('domain-workspace')).toContainText('在书店归还借阅的画册');expect(receipt).toHaveProperty('event_id');
});

journey('people-opportunity',async({page,app})=>{
 await app.open('/c/'+fid+'/people');await press(page,page.getByRole('button',{name:'查看人物 陈渡',exact:true}));const detail=page.getByRole('dialog',{name:'陈渡',exact:true});await press(page,detail.getByRole('button',{name:'接触、在场与相遇记录',exact:true}));await press(page,detail.getByRole('tab',{name:'相遇机会',exact:true}));const row=detail.locator('.companion-timeline').filter({hasText:'判断失败'});await press(page,row.getByRole('button',{name:'详情',exact:true}));const record=page.getByRole('dialog',{name:'相遇机会',exact:true});await press(page,record.getByRole('button',{name:'请求重新判断',exact:true}));const form=page.getByRole('dialog',{name:'请求重新判断这次相遇',exact:true});await form.getByLabel('重新判断说明',{exact:true}).fill('在原机会的真实条件下重新核对');
 const retried=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname.includes('/opportunities/'));await press(page,form.getByRole('button',{name:'请求重新判断',exact:true}));const result=await(await retried).json();await expect(form).toHaveCount(0);await expect(record).toContainText('等待判断');expect(result.acquaintance_created).toBe(false);await press(page,record.getByRole('button',{name:'关闭',exact:true}));await expect(detail).toContainText('尚未读到当前人格的结识记录');
});

journey('about-you',async({page,app})=>{
 await app.open('/c/'+fid+'/people/owner');await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));const form=page.getByRole('region',{name:'编辑关于你的资料',exact:true});await form.getByLabel('姓名',{exact:true}).fill('未保存的名字');await press(page,form.getByRole('button',{name:'取消编辑',exact:true}));const discard=page.getByRole('alertdialog',{name:'放弃这次资料修改？',exact:true});await press(page,discard.getByRole('button',{name:'继续编辑',exact:true}));await expect(form.getByLabel('姓名',{exact:true})).toHaveValue('未保存的名字');await press(page,form.getByRole('button',{name:'取消编辑',exact:true}));await press(page,discard.getByRole('button',{name:'放弃修改',exact:true}));
 await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));await form.getByLabel('姓名',{exact:true}).fill('旅程中的读者');await form.getByLabel('职业 / 身份',{exact:true}).fill('插画师');await choose(page,'修改含义','现在情况变了');await form.getByLabel('修改说明',{exact:true}).fill('补充目前的自填资料，保留交流事实');await press(page,form.getByRole('button',{name:'保存资料',exact:true}));await expect(form).toHaveCount(0);
 await expect(page.getByText('旅程中的读者',{exact:true})).toBeVisible();const saved=await(await page.request.get(app.origin+base+'/actor-context/'+owner)).json();expect(saved.background.full_name).toBe('旅程中的读者');
 await press(page,page.getByRole('button',{name:'查看修订记录',exact:true}));const history=page.getByRole('dialog',{name:'你的资料修订历史',exact:true});await expect(history).toContainText('旅程中的读者');await expect(history.getByRole('link',{name:'原始了解记录（诊断）',exact:true})).toHaveCount(0);await press(page,history.getByRole('button',{name:'关闭',exact:true}));
 await press(page,page.getByRole('button',{name:'查看了解记录',exact:true}));const knowledge=page.getByRole('dialog');await expect(knowledge).toContainText('记忆');await press(page,knowledge.getByRole('button',{name:'查看记忆与来源',exact:true}).first());await expect(page.getByRole('dialog',{name:'记忆详情',exact:true})).toContainText('记忆');await press(page,page.getByRole('dialog',{name:'记忆详情',exact:true}).getByRole('button',{name:'返回关于你',exact:true}));await expect(page).toHaveURL(new RegExp('/c/'+fid+'/people/owner$'));await page.reload();await expect(page.getByText('旅程中的读者',{exact:true})).toBeVisible();
});

journey('relation-revision',async({page,app})=>{
 const path='/c/'+fid+'/people/relation/'+fid+'-owner-relation',read=async()=>(await(await page.request.get(app.origin+base+'/actor-context/'+owner)).json());
 await app.open(path);const before=await read(),original=before.relationships.find((row:any)=>row.id===fid+'-owner-relation');
 await page.getByLabel('关系描述',{exact:true}).fill('可以轻松交流，也认真尊重彼此边界。');await page.getByLabel('修正原因',{exact:true}).fill('根据真实交流修正目前的关系描述');await page.getByLabel('证据引用（逗号分隔）',{exact:true}).fill('message:shared-fixture-message');await press(page,page.getByRole('button',{name:'关系语义与指标',exact:true}));await page.getByLabel('关系语义',{exact:true}).fill('互相尊重的朋友');await page.getByLabel('亲密度（推测，0—100；留空表示未知）',{exact:true}).fill('65');
 await press(page,page.getByRole('button',{name:'保存修正',exact:true}));await expect(page).toHaveURL(/\/people$/);
 const changed=(await read()).relationships.find((row:any)=>row.id===original.id);expect(changed.revision).toBe(original.revision+1);expect(changed.metrics.intimacy).toBe(.65);expect(changed.metrics.trust).toBe(original.metrics.trust);
 await press(page,page.getByRole('tab',{name:'你们的关系',exact:true}));await press(page,page.getByRole('link',{name:'关系修订与历史恢复',exact:true}));await expect(page.getByLabel('关系描述',{exact:true})).toHaveValue(changed.summary);await page.getByLabel('证据引用（逗号分隔）',{exact:true}).fill('message:shared-fixture-message');await press(page,page.getByRole('button',{name:'对象历史与恢复',exact:true}));await press(page,page.getByRole('button',{name:'恢复此修订字段',exact:true}).last());const confirm=page.getByRole('alertdialog',{name:'恢复关系修订字段',exact:true});await press(page,confirm.getByRole('button',{name:'确认',exact:true}));await expect(confirm).toHaveCount(0);await expect(page.getByLabel('关系描述',{exact:true})).toHaveValue(original.summary);
 const restored=(await read()).relationships.find((row:any)=>row.id===original.id);expect(restored.revision).toBe(changed.revision+1);expect(restored.metrics).toEqual(original.metrics);expect(restored.role).toEqual(original.role);expect((await read()).relationship_history.filter((row:any)=>row.relationship_id===original.id)).toHaveLength(3);
});
