import {journey,test,expect,press,fid,type JourneyApp} from './support/journey';
import type {Page} from '@playwright/test';

async function source(page:Page,app:JourneyApp,mode:string){
  await app.open('/library/create');await press(page,page.getByRole('radio',{name:'温和魔法世界',exact:true}).first());
  await press(page,page.getByRole('button',{name:'继续，认识角色',exact:true}));
  await press(page,page.getByRole('button',{name:({blank:/从空白开始/,description:/一段描述/,json:/导入 JSON/,template:/角色模板/})[mode]}));
  const name='相识旅程 '+mode;
  if(mode!=='json')await page.getByLabel('角色名字',{exact:true}).fill(name);
  if(mode==='description')await page.getByLabel('角色描述',{exact:true}).fill('喜欢阅读与水彩的书店编辑，愿意把普通日子认真记下来。');
  if(mode==='json')await page.getByLabel('创建 JSON',{exact:true}).fill(JSON.stringify({core_persona:{identity:{name}}}));
  if(mode==='template')await press(page,page.getByRole('button',{name:/安静的记录者/}));
  const timezone=page.getByRole('combobox',{name:'生活时区',exact:true});
  await press(page,timezone);await page.getByRole('combobox',{name:'搜索生活时区',exact:true}).fill('Asia/Shanghai');
  await press(page,page.getByRole('option',{name:'北京时间',exact:true}));
  await expect(timezone).toHaveText('北京时间');
  return name;
}
async function prepared(page:Page){
  await expect(page.locator('.creation-progress-number')).toHaveText(/7\s*\/\s*7/,{timeout:15000});
  if(page.viewportSize()!.width<640)await press(page,page.getByRole('button',{name:/全部准备事项/}));
  const progress=page.getByRole('list',{name:'准备相遇的实际进度',exact:true});await expect(progress.getByRole('listitem')).toHaveCount(7);
  for(const key of ['analysis','world','wardrobe','schedule','reference','sheet','avatar'])await expect(page.getByTestId('prep-step-'+key)).toHaveAttribute('data-state','已完成');
}
async function resumeAndMeet(page:Page,app:JourneyApp){
  const activations=(await app.traffic()).filter(r=>r.path==='/api/fluctlight-creations/activate');
  const world=await(await page.request.get(app.origin+'/api/fluctlights/creation-character-1/world')).json();expect(world.world.id).toBe('fixture-world');
  await press(page,page.getByRole('link',{name:'保留进度，返回角色库',exact:true}));
  await press(page,page.getByTestId('library-card-creation-character-1').getByRole('link',{name:'查看准备进度',exact:true}));
  await expect(page).toHaveURL(/resume=creation-character-1/);await prepared(page);
  expect((await app.traffic()).filter(r=>r.path==='/api/fluctlight-creations/activate')).toHaveLength(activations.length);
  await press(page,page.getByRole('link',{name:/^去见/}));await expect(page).toHaveURL(/\/c\/creation-character-1\/chat$/);
  const input=page.getByRole('textbox',{name:'聊天消息',exact:true});await expect(input).toBeEnabled();await expect(page.locator('.companion-message')).toHaveCount(0);
  await input.fill('你好，新的故事开始了。');await press(page,page.getByRole('button',{name:'发送消息',exact:true}));await expect(page.getByText('已收到：你好，新的故事开始了。',{exact:true})).toHaveCount(1);
  const conversation=(await(await page.request.get(app.origin+'/api/fluctlights/creation-character-1/conversation')).json()).messages;expect(conversation.find((row:any)=>row.kind==='assistant').authorActorId).toBe('creation-character-1');
}
for(const mode of ['blank','description','json','template'])journey('creation-'+mode,async({page,app})=>{
  await source(page,app,mode);await press(page,page.getByTestId('wizard-analyze'));
  await expect(page.getByTestId('wizard-activate')).toBeEnabled();
  if(mode==='blank'){
    await expect(page.locator('.creation-blank-preview')).toContainText('相识旅程 blank');
    await expect(page.locator('.creation-blank-preview')).toContainText('北京时间');
    await expect(page.locator('.creation-blank-preview')).not.toContainText('Asia/Shanghai');
    await press(page,page.getByRole('button',{name:'上一步',exact:true}));await expect(page.getByLabel('角色名字',{exact:true})).toHaveValue('相识旅程 blank');await press(page,page.getByTestId('wizard-analyze'));
  }else{
    await press(page,page.getByRole('button',{name:'上一步',exact:true}));
    if(mode==='description')await expect(page.getByLabel('角色描述',{exact:true})).toHaveValue('喜欢阅读与水彩的书店编辑，愿意把普通日子认真记下来。');
    if(mode==='json')expect(JSON.parse(await page.getByLabel('创建 JSON',{exact:true}).inputValue()).core_persona.identity.name).toBe('相识旅程 json');
    if(mode==='template')await expect(page.getByRole('button',{name:/安静的记录者/})).toHaveAttribute('aria-pressed','true');
    await press(page,page.getByTestId('wizard-analyze'));
    const mobile=page.viewportSize()!.width<640;
    for(const topic of ['身份与背景','性格与表达','生活设定','人格与关系','完整设定']){
      await press(page,page.getByRole(mobile?'button':'tab',{name:topic,exact:true}));
      const scope=mobile?page.getByRole('dialog',{name:topic,exact:true}):page;
      if(topic==='身份与背景')await scope.getByLabel('昵称',{exact:true}).fill('相识旅程');
      if(topic==='性格与表达'){const slider=scope.getByRole('slider',{name:'开放性',exact:true});const value=Number(await slider.getAttribute('aria-valuenow'));await slider.press('ArrowRight');await expect(slider).toHaveAttribute('aria-valuenow',String(Math.min(1,value+.01)));}
      if(topic==='人格与关系'){const initial=scope.getByRole('checkbox',{name:'采用已预览的初始目标和意图',exact:true});await press(page,initial);await press(page,initial);}
      if(topic==='完整设定'){const input=scope.getByRole('textbox',{name:'完整设定 JSON',exact:true});const data=JSON.parse(await input.inputValue());data.extensions={...data.extensions,journeyNote:'通过完整预览核对'};await input.fill(JSON.stringify(data,null,2));await press(page,scope.getByRole('button',{name:'应用 JSON 修改',exact:true}));}
      if(mobile)await press(page,scope.getByRole('button',{name:'完成，返回资料',exact:true}));
    }
    await page.reload();await expect(page.getByTestId('wizard-activate')).toBeEnabled();
  }
  await press(page,page.getByTestId('wizard-activate'));await prepared(page);await resumeAndMeet(page,app);
  const activation=(await app.traffic()).find(r=>r.path==='/api/fluctlight-creations/activate')!;
  if(mode==='blank'){expect(activation.body.initializationMode).toBe('blank_slate');expect(activation.body.initializationTimezone).toBe('Asia/Shanghai');expect((await app.traffic()).filter(r=>r.path.endsWith('/analysis'))).toHaveLength(0);}
  else expect(activation.body.corePersona.identity.nickname).toBe('相识旅程');
});

for(const mode of ['invalid-json-busy','cancel-analysis','activation-rejected'])test.describe('creation input and waiting '+mode,()=>{
 test.use({journeyScenario:{CREATION:mode==='activation-rejected'?mode:'normal'}});
 journey('creation-recovery',async({page,app})=>{
  await source(page,app,mode==='activation-rejected'?'blank':mode==='invalid-json-busy'?'json':'description');
  if(mode==='invalid-json-busy'){await page.getByLabel('创建 JSON',{exact:true}).fill('{invalid JSON');await press(page,page.getByTestId('wizard-analyze'));await expect(page.getByRole('alert').first()).toBeVisible();await expect(page.getByLabel('创建 JSON',{exact:true})).toHaveValue('{invalid JSON');expect((await app.traffic()).filter(row=>row.path.endsWith('/analysis'))).toHaveLength(0);await page.getByLabel('创建 JSON',{exact:true}).fill(JSON.stringify({core_persona:{identity:{name:'校验后保留的角色'}}}));}
  if(mode!=='activation-rejected'){
   let release!:()=>void,held=false;const gate=new Promise<void>(resolve=>release=resolve);await page.route('**/api/fluctlight-creations/analysis',async route=>{if(held)return route.continue();held=true;await gate;try{await route.continue();}catch{}});
   try{await press(page,page.getByTestId('wizard-analyze'));await expect(page.getByText('正在整理这次的角色设定…',{exact:true})).toBeVisible();await expect(page.getByTestId('wizard-analyze')).toBeDisabled();if(mode==='cancel-analysis'){await press(page,page.getByRole('button',{name:'停止本次等待',exact:true}));await expect(page.getByLabel('角色描述',{exact:true})).toHaveValue(/喜欢阅读/);expect((await app.traffic()).filter(row=>row.path.endsWith('/activate'))).toHaveLength(0);}}finally{release();}
   if(mode==='cancel-analysis')await press(page,page.getByTestId('wizard-analyze'));await expect(page.getByTestId('wizard-activate')).toBeEnabled();
  }else await press(page,page.getByTestId('wizard-analyze'));
  await press(page,page.getByTestId('wizard-activate'));if(mode==='activation-rejected'){await expect(page.getByRole('alert').first()).toBeVisible();expect((await(await page.request.get(app.origin+'/api/fluctlights')).json()).some((row:any)=>row.id.startsWith('creation-character-'))).toBe(false);await expect(page.getByLabel('角色名字',{exact:true})).toHaveValue('相识旅程 blank');await press(page,page.getByTestId('wizard-analyze'));await press(page,page.getByTestId('wizard-activate'));}
  await prepared(page);expect((await(await page.request.get(app.origin+'/api/fluctlights')).json()).filter((row:any)=>row.id.startsWith('creation-character-'))).toHaveLength(1);await resumeAndMeet(page,app);
 });
});

for(const scenario of ['analysis-failure','activation-unknown','recovery-unknown'])test.describe('creation recovery '+scenario,()=>{
  test.use({journeyScenario:{CREATION:scenario}});
  journey('creation-recovery',async({page,app})=>{
    const mode=scenario==='analysis-failure'?'description':'blank';await source(page,app,mode);await press(page,page.getByTestId('wizard-analyze'));
    if(scenario==='analysis-failure'){
      await expect(page.getByRole('alert').first()).toBeVisible();await expect(page.getByLabel('角色描述',{exact:true})).toHaveValue(/喜欢阅读/);await press(page,page.getByTestId('wizard-analyze'));
    }
    await press(page,page.getByTestId('wizard-activate'));
    if(scenario==='activation-unknown')await press(page,page.getByRole('button',{name:'查询或重试原激活',exact:true}));
    if(scenario==='recovery-unknown'){
      if(page.viewportSize()!.width<640)await press(page,page.getByRole('button',{name:/全部准备事项/}));
      await press(page,page.getByRole('button',{name:'重试此环节',exact:true}));
      await press(page,page.getByRole('button',{name:'核对原恢复提交',exact:true}));
    }
    // The recovery view may already have its steps expanded.
    await expect(page.locator('.creation-progress-number')).toHaveText(/7\s*\/\s*7/);await resumeAndMeet(page,app);
    const writes=(await app.traffic()).filter(r=>r.path==='/api/fluctlight-creations/activate');
    expect(new Set(writes.map(r=>r.body.requestId)).size).toBe(1);
    expect((await(await page.request.get(app.origin+'/api/fluctlights')).json()).filter((row:any)=>row.id.startsWith('creation-character-'))).toHaveLength(1);
  });
});
