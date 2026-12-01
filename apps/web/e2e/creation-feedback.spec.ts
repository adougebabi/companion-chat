import {test,expect,press,type JourneyApp} from './support/journey';
import type {Page} from '@playwright/test';

const failure={code:'initialization_persona_invalid',message:'初始化分析尚需补充，原输入已保留；展开诊断可查看具体字段和关联记录',details:{
  correlation_id:'initialization-analysis:04667e330d87576820a04f4b53909155',retryable:false,
  validation_error:{path:'core_persona.life_profile.relationship_seeds[0]',type:'type_invalid'},
}};

async function source(page:Page,app:JourneyApp,mode:'description'|'json'='description'){
  await app.open('/library/create');
  await press(page,page.getByRole('radio',{name:'温和魔法世界',exact:true}).first());
  await press(page,page.getByRole('button',{name:'继续，认识角色',exact:true}));
  await press(page,page.getByRole('button',{name:mode==='description'?/一段描述/:/导入 JSON/}));
  if(mode==='description'){
    await page.getByLabel('角色名字',{exact:true}).fill('保留原稿的相识');
    await page.getByLabel('角色描述',{exact:true}).fill('喜欢阅读与水彩的书店编辑，记下每个普通的日子。');
  }else await page.getByLabel('创建 JSON',{exact:true}).fill(JSON.stringify({core_persona:{identity:{name:'导入的相识'}}}));
}

for(const mode of ['description','json'] as const)test(`readable initialization failure and manual recovery (${mode}) @creation-recovery`,async({page,app})=>{
  let requests=0;
  await page.route('**/api/fluctlight-creations/analysis',route=>++requests===1
    ?route.fulfill({status:422,json:{...failure,details:{...failure.details,provider_body:'PRIVATE_PROVIDER_CONTENT'}}})
    :route.continue());
  await source(page,app,mode);
  const input=page.getByLabel(mode==='description'?'角色描述':'创建 JSON',{exact:true}),original=await input.inputValue();
  await press(page,page.getByTestId('wizard-analyze'));
  const alert=page.getByRole('alert').first();
  await expect(alert).toContainText('人物关系的第 1 条');
  await expect(alert).toContainText(mode==='description'?'模型整理':'导入的人物资料');
  await expect(alert).not.toContainText('relationship_seeds');
  await expect(page.getByTestId('creation-analysis-retry')).toBeEnabled();
  await expect(input).toHaveValue(original);
  await app.checkpoint('readable-failure');

  await press(page,page.getByRole('button',{name:'查看问题排查信息',exact:true}));
  const diagnostic=page.getByRole('textbox',{name:'本次整理的排查信息',exact:true});
  await expect(diagnostic).toBeVisible();
  expect(JSON.parse(await diagnostic.inputValue())).toEqual({code:failure.code,correlation_id:failure.details.correlation_id,validation_error:failure.details.validation_error,retryable:false});
  await expect(diagnostic).not.toHaveValue(/PRIVATE_PROVIDER_CONTENT/);
  await page.evaluate(()=>Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async()=>{throw Error('clipboard denied');}}}));
  await press(page,page.getByRole('button',{name:'复制排查信息',exact:true}));
  await expect(alert.getByRole('status')).toContainText('手动复制');
  await app.checkpoint('copy-diagnostic-fallback');
  await press(page,page.getByTestId('creation-analysis-edit'));
  await expect(input).toBeFocused();await expect(input).toHaveValue(original);
  expect(requests).toBe(1);
  await press(page,page.getByTestId('wizard-analyze'));
  await expect(page.getByTestId('wizard-activate')).toBeEnabled();
  expect(requests).toBe(2);
  expect((await app.traffic()).filter(row=>row.path.endsWith('/activate'))).toHaveLength(0);
});

test('failed fresh analysis restores the last edited preview across reload @creation-recovery',async({page,app})=>{
  let requests=0;
  await page.route('**/api/fluctlight-creations/analysis',route=>++requests===1?route.continue():route.fulfill({status:422,json:failure}));
  await source(page,app);await press(page,page.getByTestId('wizard-analyze'));
  await expect(page.getByTestId('wizard-activate')).toBeEnabled();
  const mobile=page.viewportSize()!.width<640;
  if(mobile)await press(page,page.getByRole('button',{name:'身份与背景',exact:true}));
  await page.getByLabel('昵称',{exact:true}).fill('审阅后保留的昵称');
  if(mobile)await press(page,page.getByRole('button',{name:'完成，返回资料',exact:true}));
  await press(page,page.getByRole('button',{name:'上一步',exact:true}));
  await press(page,page.getByTestId('wizard-analyze'));
  await expect(page.getByRole('alert').first()).toContainText('上次可用的预览与修改仍保留');
  await press(page,page.getByTestId('creation-analysis-review'));
  await expect(page.getByTestId('wizard-activate')).toBeEnabled();
  expect(requests).toBe(2);
  await page.reload();await expect(page.getByTestId('wizard-activate')).toBeEnabled();
  if(mobile)await press(page,page.getByRole('button',{name:'身份与背景',exact:true}));
  await expect(page.getByLabel('昵称',{exact:true})).toHaveValue('审阅后保留的昵称');
  await app.checkpoint('restored-previous-review');
  expect(requests).toBe(2);
  expect((await app.traffic()).filter(row=>row.path.endsWith('/activate'))).toHaveLength(0);
});

test('unknown schema locations retain readable fallback and current input @creation-recovery',async({page,app})=>{
  await page.route('**/api/fluctlight-creations/analysis',route=>route.fulfill({status:422,json:{...failure,message:'PRIVATE_PROVIDER_CONTENT',details:{validation_error:{path:'core_persona.unknown_extension.'+'unknown_'.repeat(40),type:'unknown_type'}}}}));
  await source(page,app);await press(page,page.getByTestId('wizard-analyze'));
  await expect(page.getByRole('alert').first()).toContainText('人物资料中有些内容还无法用于创建');
  await expect(page.getByRole('alert').first()).not.toContainText('unknown_extension');
  await expect(page.getByRole('alert').first()).not.toContainText('PRIVATE_PROVIDER_CONTENT');
  await expect(page.getByLabel('角色描述',{exact:true})).toHaveValue(/书店编辑/);
  await app.checkpoint('unknown-error-fallback');
});
