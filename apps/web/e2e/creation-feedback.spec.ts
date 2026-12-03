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
  // Re-checking identical imported JSON cannot succeed; a fresh model run can.
  if(mode==='description')await expect(page.getByTestId('creation-analysis-retry')).toBeEnabled();
  else await expect(page.getByTestId('creation-analysis-retry')).toHaveCount(0);
  const editLabel=mode==='description'?'返回编辑描述':'返回编辑 JSON';
  await expect(page.getByTestId('creation-analysis-edit')).toHaveText(editLabel);
  await expect(alert).toContainText(mode==='description'?'可以重新整理，或返回编辑描述后再整理。':'请返回编辑 JSON，修改后再检查。');
  await expect(input).toHaveValue(original);
  await app.checkpoint('readable-failure');

  await expect(page.getByRole('button',{name:'查看问题排查信息',exact:true})).toHaveCount(0);
  const entry=page.locator('[data-technical-entry="global-workspace"]');await expect(entry).toHaveCount(1);
  await press(page,entry);await expect(page).toHaveURL(/#\/diag\/recovery/);
  await expect(page.getByRole('link',{name:'下载当前记录',exact:true})).toHaveCount(1);
  await page.evaluate(()=>Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async()=>{throw new DOMException('clipboard unavailable','NotAllowedError');}}}));
  await press(page,page.getByRole('button',{name:'复制当前记录',exact:true}));
  const raw=page.getByLabel('当前记录原始 JSON',{exact:true});
  await expect(raw).toBeVisible();await expect(page.getByRole('status')).toContainText('无法自动复制');
  expect(JSON.parse(await raw.innerText())).toEqual({code:failure.code,status:422,codeSource:'server',correlation_id:failure.details.correlation_id,validation_error:failure.details.validation_error,retryable:false});
  await expect(raw).not.toContainText('PRIVATE_PROVIDER_CONTENT');
  await raw.evaluate(element=>{const range=document.createRange();range.selectNodeContents(element);const selection=getSelection();selection?.removeAllRanges();selection?.addRange(range);});
  expect(await page.evaluate(()=>getSelection()?.toString())).toContain(failure.details.correlation_id);
  await app.checkpoint('central-diagnostic-record');
  await press(page,page.getByRole('link',{name:'返回来源页面',exact:true}));
  await expect(input).toHaveValue(original);expect(requests).toBe(1);
  await press(page,input);await expect(input).toBeFocused();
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
  expect(requests).toBe(2);
  await press(page,page.getByTestId('creation-analysis-review'));
  await expect(page.getByTestId('wizard-activate')).toBeEnabled();
  expect(requests,'恢复既有预览不发起第三次分析').toBe(2);
  await page.reload();await expect(page.getByTestId('wizard-activate')).toBeEnabled();
  if(mobile)await press(page,page.getByRole('button',{name:'身份与背景',exact:true}));
  await expect(page.getByLabel('昵称',{exact:true})).toHaveValue('审阅后保留的昵称');
  await app.checkpoint('restored-previous-review');
  expect(requests,'刷新恢复仍只读取原预览').toBe(2);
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

test('unconfirmed draft storage never claims a saved draft and can recover without losing input @creation-recovery',async({page,app})=>{
  let analyses=0;await page.route('**/api/fluctlight-creations/analysis',route=>{analyses++;return route.continue();});
  const worlds=await(await page.request.get(app.origin+'/api/worlds')).json();
  const selected=worlds.items.find((world:any)=>world.id==='fixture-world');expect(selected).toBeTruthy();expect(worlds.next_cursor).toBeNull();
  const world=await(await page.request.get(app.origin+'/api/worlds/fixture-world')).json();
  expect(world.available).toBe(true);expect(world.world.id).toBe(selected.id);expect(world.places.every((place:any)=>place.world_id===selected.id)).toBe(true);expect(selected.place_count).toBe(world.places.length);
  const absent=await page.request.get(app.origin+'/api/worlds/unknown-world-fixture');expect(absent.status()).toBe(404);expect((await absent.json()).code).toBe('not_found');
  await source(page,app);
  const input=page.getByLabel('角色描述',{exact:true}),original=await input.inputValue();
  await page.evaluate(()=>{
    const original=Storage.prototype.setItem;
    (window as any).restoreCreationDraftStorage=()=>{Storage.prototype.setItem=original;};
    Storage.prototype.setItem=function(key,value){if(key.startsWith('fluctlight-creation:')&&key.endsWith(':draft'))throw new DOMException('quota exceeded','QuotaExceededError');return original.call(this,key,value);};
  });
  await press(page,page.getByTestId('wizard-analyze'));
  const main=page.locator('.workspace-page');
  await expect(page.getByText('草稿保存状态暂未确认',{exact:true})).toBeVisible();
  await expect(main).not.toContainText(/草稿自动保留|每一步都会保存|草稿与原请求按当前账号保留|返回与切换页面，保留这次输入/);
  await expect(page.locator('.creation-saved-notice')).toHaveText('草稿保存待确认');
  if(page.viewportSize()!.width<640)await expect(page.locator('.creation-mobile-header small')).toContainText('草稿保存待确认');
  await expect(input).toHaveValue(original);expect(analyses).toBe(0);
  await app.checkpoint('creation-draft-unconfirmed');
  await page.evaluate(()=>(window as any).restoreCreationDraftStorage());
  await press(page,page.getByRole('button',{name:'重新保存草稿',exact:true}));
  await expect(page.getByText('草稿保存状态暂未确认',{exact:true})).toHaveCount(0);
  await expect(main).not.toContainText('当前草稿的保存状态无法确认');
  await expect(page.locator('.creation-saved-notice')).toHaveText('草稿自动保留');
  await expect(input).toHaveValue(original);
  await press(page,page.getByTestId('wizard-analyze'));await expect(page.getByTestId('wizard-activate')).toBeEnabled();expect(analyses).toBe(1);
  expect((await app.traffic()).filter(row=>row.path.endsWith('/activate'))).toHaveLength(0);
  await app.checkpoint('creation-draft-storage-recovered');
});

test('uncoded response identifies the browser fallback and actual HTTP status @creation-recovery',async({page,app})=>{
  await page.route('**/api/fluctlight-creations/analysis',route=>route.fulfill({status:503,json:{message:'unavailable'}}));
  await source(page,app);
  await press(page,page.getByTestId('wizard-analyze'));
  await press(page,page.locator('[data-technical-entry="global-workspace"]'));
  const facts=page.locator('main dl').filter({has:page.getByText('错误码来源',{exact:true})}).first();
  await expect(facts).toContainText('浏览器生成');
  await expect(facts).toContainText('503');
});

test('review warnings are visible before opening a theme @creation-recovery',async({page,app})=>{
  await page.route('**/api/fluctlight-creations/analysis',async route=>{
    const response=await route.fetch(),value=await response.json();
    value.extensions={...value.extensions,initialization_warnings:[{path:'core_persona.identity',message:'请检查人物名字'}]};
    await route.fulfill({response,json:value});
  });
  await source(page,app);
  await press(page,page.getByTestId('wizard-analyze'));
  await expect(page.getByText('部分资料的格式需要核对。',{exact:false}).first()).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(0);
});
