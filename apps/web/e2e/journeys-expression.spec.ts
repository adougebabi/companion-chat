import {journey,test,expect,press,fid} from './support/journey';
const base='/api/fluctlights/'+fid+'/expression-learning';
for(const scenario of ['normal','lost-extraction','source-invalid'])test.describe('expression '+scenario,()=>{
 test.use({journeyScenario:{EXPRESSION:scenario}});
 journey('expression-learning',async({page,app})=>{
  await app.open('/c/'+fid+'/growth/self');const panel=page.getByRole('region',{name:'表达习惯',exact:true});
  await press(page,panel.getByText('选择真实消息提取候选',{exact:true}));await expect(panel.getByRole('button',{name:'从这条提取',exact:true})).toBeDisabled();
  for(const [button,title]of [['学习：已关闭','开启表达学习'],['参考：已关闭','开启表达参考']]){
   await press(page,panel.getByRole('button',{name:button,exact:true}));const form=page.getByRole('dialog',{name:title,exact:true});await press(page,form.getByRole('button',{name:'确认提交',exact:true}));await expect(form).toHaveCount(0);
  }
  let lost=false;if(scenario==='lost-extraction')await page.route('**/expression-learning/extractions',async route=>{if(lost)return route.continue();lost=true;await route.fetch();await route.fulfill({status:503,json:{code:'fixture_response_lost',message:'已提取，回执未送达'}});});
  await press(page,panel.getByRole('button',{name:'从这条提取',exact:true}));const extraction=page.getByRole('dialog',{name:'从这条消息提取候选',exact:true});await expect(extraction.getByRole('button',{name:'操作打开时的原始记录（诊断）',exact:true})).toHaveCount(0);await press(page,extraction.getByRole('button',{name:'确认提交',exact:true}));
  if(scenario==='lost-extraction'){
   await press(page,extraction.getByRole('button',{name:'查询原提交状态',exact:true}));await press(page,extraction.getByRole('button',{name:'核对或重试原提交',exact:true}));
  }
  await expect(extraction).toHaveCount(0);await expect(panel.getByText('待审核',{exact:true})).toBeVisible();
  if(scenario==='source-invalid'){
   await expect(panel.getByRole('button',{name:'审核并启用',exact:true})).toBeDisabled();await expect(panel.getByText('来源已变化，不能用于新回复。',{exact:true})).toBeVisible();
  }else{
   for(const [button,title,reason]of [['审核并启用','审核并启用表达','只在分享阅读时参考这句话'],['停用','停用表达','暂时停用，保留审核记录'],['审核并启用','审核并启用表达','重新确认适用的分享情境'],['撤销','撤销表达候选','不再参考这条候选，保留来源']]){
    await press(page,panel.getByRole('button',{name:button,exact:true}));const form=page.getByRole('dialog',{name:title,exact:true});
    if(button==='审核并启用'){await press(page,form.getByRole('button',{name:'确认提交',exact:true}));await expect(form.getByRole('alert').first()).toBeVisible();await form.getByLabel('适用触发词',{exact:true}).fill('分享');}
    await form.getByLabel('审核理由',{exact:true}).fill(reason);await press(page,form.getByRole('button',{name:'确认提交',exact:true}));await expect(form).toHaveCount(0);
   }
   await press(page,panel.getByText('查看来源与审核记录',{exact:true}));await expect(panel.getByText('版本 5 · revoke · 不再参考这条候选，保留来源',{exact:true})).toBeVisible();
   await page.reload();await expect(panel.getByText('已撤销',{exact:true})).toBeVisible();
   const saved=await(await page.request.get(app.origin+base)).json();expect(saved.items[0]).toMatchObject({status:'revoked',revision:5,source_text:'一起分享一段正在读的故事',trigger_text:'分享'});expect(saved.items[0].reviews).toHaveLength(4);
  }
  for(const [button,title]of [['学习：已开启','关闭表达学习'],['参考：已开启','关闭表达参考']]){
   await press(page,panel.getByRole('button',{name:button,exact:true}));const form=page.getByRole('dialog',{name:title,exact:true});await press(page,form.getByRole('button',{name:'确认提交',exact:true}));await expect(form).toHaveCount(0);
  }
  const writes=(await app.traffic()).filter(r=>r.method==='POST'&&r.path.endsWith('/expression-learning/extractions'));expect(writes).toHaveLength(scenario==='lost-extraction'?2:1);expect(new Set(writes.map(row=>row.body.idempotencyKey)).size).toBe(1);
 });
});
