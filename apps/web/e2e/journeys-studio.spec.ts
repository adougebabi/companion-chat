import {readFile} from 'node:fs/promises';
import {journey,test,expect,press,choose,fid} from './support/journey';
import type {Page} from '@playwright/test';
import {editSavedResource} from './support/studio-journey';
const kinds={world:'世界底稿',character_template:'角色模板',place:'地点',item:'物品',outfit:'服装方案',npc:'世界人物',event_template:'事件',persona_fragment:'人格资料',visual_style:'视觉参考'};
const definitions:any={
 character_template:{schema:'character-template.v1',initialization:{schema_version:2,core_persona:{identity:{name:'明确采用的模板名字',interests:['阅读']},personality_system:{mode:'single'}}}},
 persona_fragment:{schema:'persona-fragment.v1',changes:{identity:{interests:['阅读','散步']}}},
};
async function publish(page:Page){
 if(page.viewportSize()!.width<640)await press(page,page.getByRole('tab',{name:'发布与使用',exact:true}));
 await press(page,page.getByRole('button',{name:'发布已保存版本',exact:true}));const form=page.getByRole('dialog',{name:'发布已保存版本',exact:true});await press(page,form.getByRole('button',{name:'确认发布保存版本',exact:true}));await expect(form).toHaveCount(0);
}
test.use({journeyScenario:{STUDIO_RUNTIME:'1'}});
for(const kind of ['world','place','item','npc','event_template','persona_fragment','visual_style','character_template'] as const){
 journey('studio-'+kind,async({page,app})=>{
  const name='旅程'+kinds[kind];await app.open('/studio');await press(page,page.getByRole('button',{name:'新建资源',exact:true}));await press(page,page.getByRole('menuitem',{name:kinds[kind],exact:true}));await page.getByLabel('资源名称',{exact:true}).fill(name);
  if(definitions[kind]){
   await press(page,page.getByRole('button',{name:'完整 JSON 定义',exact:true}));await page.getByRole('textbox',{name:'完整 JSON 定义',exact:true}).fill(JSON.stringify(definitions[kind]));await press(page,page.getByRole('button',{name:'核对并采用 JSON 输入',exact:true}));
  }else if(kind==='world'){
   await page.getByLabel('世界背景',{exact:true}).fill('沿着河流展开的日常生活。');await page.getByLabel('基础规则',{exact:true}).fill('尊重居民的独立生活。');await press(page,page.getByRole('button',{name:'场地与具体地点 · 0 类',exact:true}));await press(page,page.getByRole('button',{name:'添加场地分类',exact:true}));await page.getByLabel('分类名称1',{exact:true}).fill('阅读空间');await press(page,page.getByRole('button',{name:'添加具体地点',exact:true}));await page.getByLabel('地点名称1-1',{exact:true}).fill('河畔阅览室');await page.getByLabel('地点描述1-1',{exact:true}).fill('窗外可以看见缓慢的河流。');
  }else if(kind==='place'){
   await page.getByLabel('场景描述',{exact:true}).fill('书架与窗台之间的安静角落。');await page.getByLabel('别名',{exact:true}).fill('阅读角');
  }else if(kind==='item'){
   await choose(page,'物品类型','服饰');await choose(page,'物品分类','上装');await choose(page,'穿着部位','上装');await page.getByLabel('物品描述',{exact:true}).fill('适合阅读时穿着的青绿棉质上衣。');
  }else if(kind==='npc'){
   await page.getByLabel('身份 / 职业',{exact:true}).fill('修书师');await page.getByLabel('人物背景',{exact:true}).fill('喜欢修补旧书，也愿意听人讲故事。');
  }else if(kind==='event_template'){
   await page.getByLabel('事件描述',{exact:true}).fill('窗外的树叶轻轻落下。');await choose(page,'事件类别','环境变化');await choose(page,'事件强度','低');await page.getByLabel('持续分钟',{exact:true}).fill('30');
  }else{
   await page.getByLabel('外貌要点',{exact:true}).fill('自然的深棕短发。');await page.getByLabel('服装风格',{exact:true}).fill('简单舒适的日常衣服。');await page.getByLabel('一致性约束',{exact:true}).fill('保留原有五官。');await page.getByLabel('参考图说明',{exact:true}).fill('只用于未来生成参考。');
  }
  await page.getByLabel('保存原因',{exact:true}).fill('保存明确可审阅的旅程定义');const savedResponse=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname==='/api/studio/resources');await press(page,page.getByRole('button',{name:'保存草稿',exact:true}).last());const saved=await(await savedResponse).json();await publish(page);
  let resource=await(await page.request.get(app.origin+'/api/studio/resources/'+saved.id)).json();expect(resource.published_version).toBeTruthy();
  await editSavedResource(page,app,resource,body=>{
   if(kind==='character_template')body.initialization.core_persona.identity.nickname='重新核对的模板昵称';
   else if(kind==='persona_fragment')body.changes.identity.interests.push('绘画');
   else if(kind==='event_template')body.duration_minutes=45;
   else {const key=kind==='world'||kind==='npc'?'background':kind==='visual_style'?'appearance':'description';body[key]+=' 重新打开后核对并保存。';}
  });await publish(page);resource=await(await page.request.get(app.origin+'/api/studio/resources/'+saved.id)).json();const publication=await(await page.request.get(app.origin+'/api/studio/resources/'+saved.id+'/versions/'+encodeURIComponent(resource.published_version))).json();expect(publication.immutable).toBe(true);expect(publication.body).toEqual(resource.body);
  await press(page,page.getByRole('button',{name:'版本历史',exact:true}));const history=page.getByRole('dialog',{name:'发布版本历史',exact:true});await press(page,history.locator('.r-version-row').first());await expect(history).toContainText(name);await press(page,history.getByRole('button',{name:'关闭',exact:true}));await expect(history).toHaveCount(0);
  await app.checkpoint('studio-publish-management');await press(page,page.getByRole('button',{name:'创建独立副本',exact:true}));const copying=page.getByRole('dialog',{name:'创建独立副本',exact:true});await copying.getByLabel('副本名称',{exact:true}).fill(name+'独立副本');await copying.getByLabel('复制原因',{exact:true}).fill('保留原发布定义，创建可独立编辑的副本');await press(page,copying.getByRole('button',{name:'创建副本',exact:true}));await expect(copying).toHaveCount(0);await expect(page.getByText('查看独立副本：'+name+'独立副本',{exact:true})).toBeVisible();
  if(kind==='world'){await press(page,page.getByRole('button',{name:'查看独立副本：'+name+'独立副本',exact:true}));await expect(page.getByLabel('资源名称',{exact:true})).toHaveValue(name+'独立副本');const copyId=(await page.url()).split('/studio/edit/')[1],copy=await(await page.request.get(app.origin+'/api/studio/resources/'+copyId)).json();expect(copy.id).not.toBe(resource.id);expect(copy.body).toEqual(resource.body);await page.getByLabel('世界背景',{exact:true}).fill('只在独立副本保留的背景');await page.getByLabel('保存原因',{exact:true}).fill('修改副本，不覆盖原定义');await press(page,page.getByRole('button',{name:'保存草稿',exact:true}).last());await expect.poll(async()=>(await(await page.request.get(app.origin+'/api/studio/resources/'+copy.id)).json()).body.background).toBe('只在独立副本保留的背景');expect((await(await page.request.get(app.origin+'/api/studio/resources/'+resource.id)).json()).body).toEqual(resource.body);await press(page,page.getByTestId('studio-editor').getByRole('button',{name:'创作中心',exact:true}));await press(page,page.getByRole('button',{name:'打开资源 '+name,exact:true}));if(page.viewportSize()!.width<640)await press(page,page.getByRole('tab',{name:'发布与使用',exact:true}));}
  const download=page.waitForEvent('download');await press(page,page.getByRole('button',{name:'导出当前定义',exact:true}));const file=await download;expect(JSON.parse(await readFile((await file.path())!,'utf8')).body).toEqual(publication.body);
  await press(page,page.getByRole('button',{name:'归档资源',exact:true}));let confirm=page.getByRole('alertdialog',{name:'归档此定义',exact:true});await press(page,confirm.getByRole('button',{name:'确认',exact:true}));await expect(page.getByRole('button',{name:'恢复资源',exact:true})).toBeVisible();await press(page,page.getByRole('button',{name:'恢复资源',exact:true}));confirm=page.getByRole('alertdialog',{name:'恢复此定义',exact:true});await press(page,confirm.getByRole('button',{name:'确认',exact:true}));
  resource=await(await page.request.get(app.origin+'/api/studio/resources/'+saved.id)).json();expect(resource.status).toBe('published');
  await press(page,page.getByRole('button',{name:'应用到角色',exact:true}));const apply=page.getByRole('dialog',{name:'应用「'+name+'」',exact:true});await choose(page,'目标角色','林岚 · 验收样本');await press(page,apply.getByRole('button',{name:'读取应用差异',exact:true}));
  if(['persona_fragment','character_template','visual_style'].includes(kind))await press(page,apply.getByRole('button',{name:'全部采用允许的发布值',exact:true}));
  const applied=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname.endsWith('/apply'));await press(page,apply.getByRole('button',{name:'确认应用所选字段',exact:true}));const result=await(await applied).json();await expect(apply.getByRole('button',{name:'查看角色中的结果',exact:true})).toBeVisible();expect(result.resource_version).toBe(resource.published_version);
  await press(page,apply.getByRole('button',{name:'查看角色中的结果',exact:true}));await expect(apply).toHaveCount(0);
  if(kind==='world'){await press(page,page.getByRole('button',{name:'进入世界 '+name,exact:true}));await expect(page.locator('.replica-world')).toContainText('河畔阅览室');}
  else if(kind==='place'){await press(page,page.getByRole('button',{name:'进入世界 温和魔法世界',exact:true}));await expect(page.locator('.replica-world')).toContainText('阅读角');const point=(await(await page.request.get(app.origin+'/api/fluctlights/'+fid+'/world/catalog/fixture-world')).json()).places.find((row:any)=>row.id===result.id);expect(point).toMatchObject({name,source_resource_id:resource.id,source_version:resource.published_version});}
  else if(kind==='npc'){await press(page,page.getByRole('button',{name:'查看人物 '+name,exact:true}));await expect(page.getByRole('dialog',{name,exact:true})).toContainText('尚未读到当前人格的结识记录');}
  else if(kind==='visual_style'){await expect(page.locator('.replica-media')).toContainText('自然的深棕短发。');}
  else if(['persona_fragment','character_template'].includes(kind)){await expect(page).toHaveURL(/governance\/foundation/);const proposal=await(await page.request.get(app.origin+'/api/fluctlights/'+fid+'/foundation-revisions/'+result.proposal_id)).json();expect(proposal).toMatchObject({status:'proposed',source_resource_id:resource.id,source_version:resource.published_version});await expect(page).toHaveURL(new RegExp(result.proposal_id));await expect(page.locator('.workspace-page')).toContainText(proposal.reason);if(kind==='persona_fragment'){expect(proposal.changes.identity.interests).toEqual(['阅读','散步','绘画']);await expect(page.locator('.workspace-page')).toContainText('散步');}else expect(proposal.changes.identity.nickname).toBe('重新核对的模板昵称');const detail=await(await page.request.get(app.origin+'/api/fluctlights/'+fid+'/detail')).json();expect(detail.identity.name).not.toBe('明确采用的模板名字');}
  else if(kind==='event_template'){await press(page,page.getByRole('link',{name:'查看随机事件设定与执行记录',exact:true}));await expect(page.locator('.workspace-page')).toContainText(name);}
  else await expect(page.locator('.workspace-page')).toContainText(name);
 });
}

test('directory cards use readable publication labels and Chinese dates',{tag:'@demo-alignment'},async({page,app})=>{
 await app.open('/studio');
 const cards=page.locator('.r-resource-card');
 await expect(cards.first()).toBeVisible();
 const labels=new Set<string>();
 for(const card of await cards.all()){
  const status=await card.locator('.r-resource-state').innerText(),footer=card.locator('.r-card-footer small');
  labels.add(status);await expect(footer).toHaveText(new RegExp('^'+status+' · \\d{4}年\\d{2}月\\d{2}日 \\d{2}:\\d{2}$'));
  await expect(footer).not.toContainText(/draft:|\d{2}\/\d{2}/);
 }
 expect(labels.has('已发布')&&labels.has('草稿')).toBe(true);
});
