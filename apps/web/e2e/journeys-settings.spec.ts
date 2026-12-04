import {openOperationRecords} from './support/operation-records';
import {journey,test,expect,press,choose,type JourneyApp} from './support/journey';
import type {Page,Locator} from '@playwright/test';

async function category(page:Page,label:string){
  await expect(page.locator('.replica-management')).toBeVisible();
  const mobile=page.viewportSize()!.width<640;
  if(mobile){const back=page.getByRole('button',{name:'全部设置',exact:true});if(await back.isVisible())await press(page,back);await press(page,page.locator('.mobile-settings-directory').getByRole('button',{name:label,exact:true}));}
  else await press(page,page.getByTestId('config-section-nav').getByRole('button',{name:label,exact:true}));
  await expect(page.getByTestId('config-save-status')).toBeVisible();
}
const catalog=async(page:Page,app:JourneyApp)=>(await(await page.request.get(app.origin+'/api/configuration-catalog')).json());
const writes=async(app:JourneyApp)=>(await app.traffic()).filter(r=>r.method==='PUT'&&['/api/settings','/api/providers/endpoints','/api/providers/roles'].includes(r.path));
async function save(page:Page){await press(page,page.getByTestId('config-save'));await expect(page.getByTestId('config-save-status')).toHaveText('设置已保存；新任务使用当前有效配置。');}
async function chooseIn(page:Page,scope:Locator,label:string,option:string){await press(page,scope.getByRole('combobox',{name:label,exact:true}));await press(page,page.getByRole('option',{name:option,exact:true}));}

journey('settings-models',async({page,app})=>{
  await app.open('/settings');await category(page,'模型服务与用途');
  const endpoint=page.locator('[data-section="服务地址"] .management-block').first();
  await endpoint.getByLabel('服务地址',{exact:true}).fill('http://fixture-model.invalid/v2?wrong=true');await press(page,page.getByTestId('config-save'));
  expect(await writes(app)).toHaveLength(0);await expect(page.getByText('服务地址须为不带嵌入凭据、查询或片段的 http(s) URL',{exact:true})).toBeVisible();
  await endpoint.getByLabel('服务地址',{exact:true}).fill('http://fixture-model.invalid/v2');await save(page);
  await press(page,page.getByRole('button',{name:'同步模型目录',exact:true}));await expect(page.getByText('fixture-model',{exact:true}).first()).toBeVisible();
  await press(page,page.getByRole('tab',{name:/用途分配/}));
  const role=page.getByRole('region',{name:'思考与通用分析',exact:true});
  await chooseIn(page,role,'模型服务','fixture-model');await role.getByLabel('模型标识',{exact:true}).fill('journey-model');await role.getByLabel('请求超时（秒，可选）',{exact:true}).fill('150');
  await role.getByLabel('温度（可选）',{exact:true}).fill('0.75');await role.getByLabel('Top P（可选）',{exact:true}).fill('0.9');await save(page);
  const current=await catalog(page,app);expect(current.endpoints[0].base_url).toBe('http://fixture-model.invalid/v2');expect(current.bindings.find((r:any)=>r.role==='generic_llm')).toMatchObject({model_id:'journey-model',temperature:.75,top_p:.9,timeout_seconds:150});
  await page.reload();await category(page,'模型服务与用途');await expect(endpoint.getByLabel('服务地址',{exact:true})).toHaveValue('http://fixture-model.invalid/v2');
  await press(page,page.getByRole('tab',{name:/用途分配/}));await expect(role.getByLabel('模型标识',{exact:true})).toHaveValue('journey-model');
});

journey('settings-overrides',async({page,app})=>{
  await app.open('/settings');await category(page,'模型服务与用途');await press(page,page.getByRole('tab',{name:/用途分配/}));
  async function select(){await press(page,page.getByRole('button',{name:'按 Agent 或任务变体覆盖',exact:true}));await press(page,page.getByRole('combobox',{name:'选择 Agent 模型任务',exact:true}));await press(page,page.getByRole('option').last());}
  await select();const role=page.locator('.replica-model-role').filter({has:page.getByTestId('agent-model-source')});
  await chooseIn(page,role,'模型服务','fixture-model');await role.getByLabel('模型标识',{exact:true}).fill('journey-reflection');await role.getByLabel('请求超时（秒，可选）',{exact:true}).fill('45');await save(page);
  await expect(role.getByTestId('agent-model-source')).toContainText('任务变体覆盖');
  await page.reload();await category(page,'模型服务与用途');await press(page,page.getByRole('tab',{name:/用途分配/}));await select();await expect(role.getByLabel('模型标识',{exact:true})).toHaveValue('journey-reflection');
  await press(page,role.getByRole('button',{name:'恢复继承',exact:true}));await expect(role).toContainText('已加入恢复继承的草稿，保存后生效。');await save(page);
  const current=await catalog(page,app);expect(current.bindings.some((r:any)=>r.role==='agent:reflection:reflection_proposal_v2')).toBe(false);expect(current.agent_model_routes[0].source).toBe('default');
  await page.reload();await category(page,'模型服务与用途');await press(page,page.getByRole('tab',{name:/用途分配/}));await select();await expect(role.getByTestId('agent-model-source')).toContainText('默认用途');await expect(role.getByLabel('模型标识',{exact:true})).toHaveValue('');await expect(role.getByRole('button',{name:'恢复继承',exact:true})).toHaveCount(0);
});

journey('settings-chat-vision',async({page,app})=>{
  await page.route('**/api/configuration-catalog',async route=>{
    const response=await route.fetch(),data=await response.json();
    data.effective_values['conversation.reply'].failure_policy='legacy_fallback';
    await route.fulfill({response,json:data});
  },{times:1});
  await app.open('/settings');await category(page,'聊天与视觉');
  const policy=page.getByRole('combobox',{name:'回复失败策略',exact:true});
  await expect(policy).toHaveText('明确返回失败');await press(page,policy);
  await expect(page.getByRole('option')).toHaveText(['明确返回失败']);await page.keyboard.press('Escape');
  expect(await writes(app)).toHaveLength(0);
  await choose(page,'回复模式','独立回复模型');
  await page.getByLabel('表达温度精确值',{exact:true}).fill('0.72');const timeout=page.getByLabel('总超时（秒，含排队）',{exact:true});await timeout.fill('0');await press(page,page.getByTestId('config-save'));expect(await writes(app)).toHaveLength(0);
  await timeout.fill('126');await press(page,page.getByRole('checkbox',{name:'启用视觉理解',exact:true}));await save(page);
  const current=(await catalog(page,app)).effective_values;expect(current['conversation.reply']).toMatchObject({mode:'fact_only',temperature:.72,timeout_seconds:126,failure_policy:'error'});expect(current['vision.understanding'].enabled).toBe(false);
  await page.reload();await category(page,'聊天与视觉');await expect(page.getByRole('combobox',{name:'回复模式',exact:true})).toContainText('独立回复模型');await expect(timeout).toHaveValue('126');await expect(page.getByLabel('表达温度精确值',{exact:true})).toHaveValue('0.72');await expect(page.getByRole('checkbox',{name:'启用视觉理解',exact:true})).not.toBeChecked();
});

journey('settings-images',async({page,app})=>{
  await app.open('/settings');await category(page,'图片生成');const workflow=page.getByLabel('默认 API 工作流',{exact:true});
  await workflow.fill('{}');await press(page,page.getByTestId('config-save'));expect(await writes(app)).toHaveLength(0);await expect(page.getByText(/默认 API 工作流：工作流须为非空节点对象/)).toBeVisible();
  const graph={'1':{class_type:'CLIPTextEncode',inputs:{text:'{{prompt}}'}}};await workflow.fill(JSON.stringify(graph));await page.getByLabel('ComfyUI 地址',{exact:true}).fill('http://fixture-image.invalid/v2');await page.getByLabel('单次媒体处理上限（秒；受工作流总期限约束）',{exact:true}).fill('180');
  const override=page.getByLabel('视觉身份工作流覆盖（空白即跟随默认）',{exact:true});await override.fill(JSON.stringify(graph));await save(page);
  await page.reload();await category(page,'图片生成');await expect(override).not.toHaveValue('');await override.fill('');await save(page);
  const value=(await catalog(page,app)).effective_values['media.comfyui'];expect(value).toMatchObject({baseUrl:'http://fixture-image.invalid/v2',generation_timeout_seconds:180,workflow:graph,custom_preserved:{owner:'fixture'}});expect(Object.hasOwn(value,'visual_identity_workflow')).toBe(false);
  await page.reload();await category(page,'图片生成');await expect(override).toHaveValue('');await expect(page.getByLabel('ComfyUI 地址',{exact:true})).toHaveValue('http://fixture-image.invalid/v2');
});

journey('settings-plugins',async({page,app})=>{
  await app.open('/settings');await category(page,'能力插件');await press(page,page.getByRole('checkbox',{name:'启用动态能力',exact:true}));await save(page);await expect(page.getByText(/动态 · 已停用/)).toBeVisible();
  await page.reload();await category(page,'能力插件');await expect(page.getByRole('checkbox',{name:'启用动态能力',exact:true})).not.toBeChecked();
  await press(page,page.getByRole('checkbox',{name:'启用动态能力',exact:true}));await save(page);await press(page,page.getByRole('button',{name:'检查动态能力',exact:true}));await expect(page.getByText(/^动态 · 已启用 · 动态列表可读取，未验证发布和模型/)).toBeVisible();
  expect((await catalog(page,app)).domain_plugins.find((r:any)=>r.id==='moment').enabled).toBe(true);
  await press(page,page.getByRole('button',{name:'检查图片服务连接',exact:true}));await expect(page.getByText(/^图片 · 已启用 · 图片服务可连接，未验证图片生成/)).toBeVisible();
});

async function pickTime(page:import('@playwright/test').Page,label:string,hhmm:string){
  const [h,m]=hhmm.split(':');
  await press(page,page.getByRole('combobox',{name:label,exact:true}));
  await press(page,page.getByRole('listbox',{name:label+'小时',exact:true}).getByRole('option',{name:h+' 时',exact:true}));
  await press(page,page.getByRole('listbox',{name:label+'分钟',exact:true}).getByRole('option',{name:m+' 分',exact:true}));
  if(page.viewportSize()!.width<640){
    await press(page,page.getByTestId('time-picker-panel').getByRole('button',{name:'完成',exact:true}));
  }
}

journey('settings-autonomy',async({page,app})=>{
  await app.open('/settings');await category(page,'自主性与安静时段');await choose(page,'全局自治模式','暂停新自治行动');
  const quiet=page.getByRole('switch',{name:'启用安静时段',exact:true});await press(page,quiet);await expect(page.getByRole('combobox',{name:'开始时间',exact:true})).toBeDisabled();await press(page,quiet);
  await press(page,page.getByRole('checkbox',{name:'主动联系',exact:true}));await press(page,page.getByRole('checkbox',{name:'主动联系需要明确指令',exact:true}));
  await page.getByLabel('授予行动预算（不是模型 Token 或虚拟货币）',{exact:true}).fill('88');await pickTime(page,'开始时间','22:30');await pickTime(page,'结束时间','07:30');await save(page);
  const value=(await catalog(page,app)).effective_values['product.autonomy'];expect(value).toMatchObject({mode:'paused',budget_remaining:88,quiet_hours:{start:'22:30',end:'07:30',timezone:'Asia/Shanghai'},custom_preserved:'keep'});expect(value.allowed_actions).not.toContain('proactive_message');expect(value.confirm_action_types).toContain('proactive_message');
  await page.reload();await category(page,'自主性与安静时段');await expect(page.getByRole('combobox',{name:'开始时间',exact:true})).toContainText('22:30');await expect(page.getByLabel('授予行动预算（不是模型 Token 或虚拟货币）',{exact:true})).toHaveValue('88');await expect(page.getByRole('checkbox',{name:'主动联系需要明确指令',exact:true})).toBeChecked();
});

journey('settings-notifications',async({page,app})=>{
  await app.open('/settings');await category(page,'通知与后台');const messages=page.getByRole('checkbox',{name:'新消息通知',exact:true});await press(page,messages);await press(page,page.getByRole('button',{name:'放弃修改',exact:true}));await expect(messages).toBeChecked();expect(await writes(app)).toHaveLength(0);
  for(const name of ['新消息通知','目标与请求结果提醒','媒体结果通知'])await press(page,page.getByRole('checkbox',{name,exact:true}));await save(page);
  expect((await catalog(page,app)).effective_values['product.notifications']).toEqual({messages:false,goals:false,media:false});
  await page.reload();await category(page,'通知与后台');for(const name of ['新消息通知','目标与请求结果提醒','媒体结果通知'])await expect(page.getByRole('checkbox',{name,exact:true})).not.toBeChecked();
});

test('hung notification settings write keeps the original receipt and publishes a local timeout',{tag:'@schedule'},async({page,app})=>{
  test.setTimeout(45000);
  let release!:()=>void;
  const blocked=new Promise<void>(resolve=>{release=resolve;});
  const keys:string[]=[];
  await page.route('**/api/settings',async route=>{
    if(route.request().method()!=='PUT')return route.continue();
    keys.push(route.request().postDataJSON().idempotencyKey);
    await blocked;
    await route.abort().catch(()=>{});
  });
  try{
    await app.open('/settings');
    await category(page,'通知与后台');
    await press(page,page.getByRole('checkbox',{name:'新消息通知',exact:true}));
    await press(page,page.getByTestId('config-save'));
    await expect(page.getByTestId('config-save-status')).toContainText('正在保存设置');
    await expect(page.getByText('原设置提交结果待核对',{exact:true})).toBeVisible({timeout:20000});
    const checkFailure=async()=>{
      await openOperationRecords(page,/原设置提交结果待核对/);
      await expect(page.getByText('等待服务端完整响应超时',{exact:true}).first()).toBeVisible();
      await expect(page.getByText('/api/settings',{exact:true}).first()).toBeVisible();
      await expect(page.getByText('PUT',{exact:true}).first()).toBeVisible();
      await expect(page.getByRole('note').filter({hasText:'本机等待回执超时，没有收到服务端响应'})).toBeVisible();
    };
    await checkFailure();
    await press(page,page.getByRole('link',{name:'返回这项操作',exact:true}));
    await page.reload();
    await expect(page.getByText('原设置提交结果待核对',{exact:true})).toBeVisible();
    await checkFailure();
    expect(keys).toHaveLength(1);
    expect(await page.evaluate(()=>Object.entries(sessionStorage).filter(([key])=>key.startsWith('fluctlight:approved-config-command:')).map(([,value])=>value))).toEqual(keys);
  }finally{release();}
});

journey('settings-background',async({page,app})=>{
  await app.open('/settings');await category(page,'通知与后台');await page.getByLabel('摘要间隔（秒）',{exact:true}).fill('299');await press(page,page.getByTestId('config-save'));expect(await writes(app)).toHaveLength(0);
  for(const [label,value]of [['摘要间隔（秒）','420'],['意向重试上限','4'],['生成模型并发','2']])await page.getByLabel(label,{exact:true}).fill(value);
  await save(page);const current=(await catalog(page,app)).effective_values;expect(current['product.summary'].interval_seconds).toBe(420);expect(current['product.goal_retry'].max_attempts).toBe(4);expect(current['llm.queue'].generated_concurrency).toBe(2);
  await page.reload();await category(page,'通知与后台');for(const [label,value]of [['摘要间隔（秒）','420'],['意向重试上限','4'],['生成模型并发','2']])await expect(page.getByLabel(label,{exact:true})).toHaveValue(value);
});

journey('settings-system-one',async({page,app})=>{
  await app.open('/settings');await category(page,'高级设置');
  const mediaLabel=page.getByText('用于媒体决策',{exact:true}),mediaToggle=page.getByRole('checkbox',{name:'用于媒体决策',exact:true});
  const labelGeometry=await mediaLabel.evaluate(el=>{const box=el.getBoundingClientRect(),style=getComputedStyle(el);return {width:box.width,height:box.height,lineHeight:parseFloat(style.lineHeight)||parseFloat(style.fontSize)*1.5};});
  expect(labelGeometry.height,'a short setting label must fit on one line beside its checkbox, with its hint below').toBeLessThanOrEqual(labelGeometry.lineHeight+1);
  await press(page,mediaLabel);await expect(mediaToggle).not.toBeChecked();await press(page,mediaLabel);await expect(mediaToggle).toBeChecked();await app.checkpoint('system-one-checkbox-label-and-hint');
  await page.locator('[data-section="高级"]').getByLabel('服务地址',{exact:true}).fill('http://fixture-system-one.invalid/v2/systemone');await choose(page,'决策策略','带置信门槛的最优选择');
  await page.getByLabel('决策总预算（毫秒）',{exact:true}).fill('500');await press(page,page.getByTestId('config-save'));expect(await writes(app)).toHaveLength(0);await expect(page.getByText('决策模型阶段总等待时间不能短于单次请求超时',{exact:true})).toBeVisible();
  await page.getByLabel('决策总预算（毫秒）',{exact:true}).fill('3000');await page.getByLabel('最低置信概率精确值',{exact:true}).fill('0.7');await save(page);
  const value=(await catalog(page,app)).effective_values.system_one;expect(value).toMatchObject({endpoint:'http://fixture-system-one.invalid/v2/systemone',strategy:'choice_guarded',timeout_ms:1000,budget_ms:3000,min_probability:.7,min_margin:.1});expect(Object.keys(value.points)).toHaveLength(11);
  await page.reload();await category(page,'高级设置');await expect(page.getByLabel('决策总预算（毫秒）',{exact:true})).toHaveValue('3000');await expect(page.getByText('已保存配置',{exact:true})).toBeVisible();
});

for(const mode of ['lost-settings','lost-endpoint','unaccepted-cancel','readback-endpoint'])test.describe('configuration original command '+mode,()=>{
 journey(mode.includes('endpoint')?'settings-models':'settings-chat-vision',async({page,app})=>{
  await app.open('/settings');await category(page,mode.includes('endpoint')?'模型服务与用途':'聊天与视觉');const path=mode.includes('endpoint')?'/api/providers/endpoints':'/api/settings',field=mode.includes('endpoint')?page.locator('[data-section="服务地址"] .management-block').first().getByLabel('服务地址',{exact:true}):page.getByLabel('总超时（秒，含排队）',{exact:true}),original=mode.includes('endpoint')?'http://fixture-model.invalid/original':'140',draft=mode.includes('endpoint')?'http://fixture-model.invalid/new-draft':'155';await field.fill(original);
  let release!:()=>void,intercepted=false,captured:any=null,accepted=false,failedRead=false;const gate=new Promise<void>(resolve=>release=resolve);
  await page.route('**'+path,async route=>{if(route.request().method()!=='PUT'||intercepted)return route.continue();intercepted=true;captured=route.request().postDataJSON();await gate;if(mode==='unaccepted-cancel')return route.fulfill({status:503,json:{code:'fixture_unaccepted',message:'原配置未送到服务，尚未受理'}});const response=await route.fetch();accepted=true;if(mode==='readback-endpoint')return route.fulfill({response});return route.fulfill({status:503,json:{code:'fixture_response_lost',message:'原配置已保存，回执暂未送达'}});});
  if(mode==='readback-endpoint')await page.route('**/api/configuration-catalog',async route=>{if(accepted&&!failedRead){failedRead=true;return route.fulfill({status:503,json:{code:'fixture_catalog_read_failed',message:'已保存配置的生效来源暂未读回'}});}return route.continue();});
  try{await press(page,page.getByTestId('config-save'));await expect(page.getByTestId('config-save')).toBeDisabled();await expect(page.getByTestId('config-save')).toHaveText('保存中…');await field.fill(draft);}finally{release();}
  if(mode==='readback-endpoint')await expect(page.getByRole('button',{name:'读取最新基线（保留输入）',exact:true})).toBeVisible();
  else {await press(page,page.getByRole('button',{name:mode==='unaccepted-cancel'?'停止未受理提交':'核对原提交',exact:true}));await expect(page.getByRole('button',{name:'读取最新基线（保留输入）',exact:true})).toBeVisible();}
  await press(page,page.getByRole('button',{name:'读取最新基线（保留输入）',exact:true}));await expect(field).toHaveValue(draft);let current=await catalog(page,app);if(mode.includes('endpoint'))expect(current.endpoints.find((row:any)=>row.id==='fixture-model').base_url).toBe(original);else expect(current.effective_values['conversation.reply'].timeout_seconds).toBe(mode==='unaccepted-cancel'?120:140);
  const before=await writes(app);expect(before.filter(row=>row.path===path)).toHaveLength(mode==='unaccepted-cancel'?0:1);const identity=captured.idempotencyKey;
  if(mode==='unaccepted-cancel'){const record=await(await page.request.get(app.origin+'/api/configuration-commands/by-key?key='+encodeURIComponent(identity))).json();expect(record.status).toBe('cancelled');}
  await save(page);current=await catalog(page,app);if(mode.includes('endpoint'))expect(current.endpoints.find((row:any)=>row.id==='fixture-model').base_url).toBe(draft);else expect(current.effective_values['conversation.reply'].timeout_seconds).toBe(155);const all=(await writes(app)).filter(row=>row.path===path);expect(all).toHaveLength(mode==='unaccepted-cancel'?1:2);expect(all.at(-1)!.body.idempotencyKey).not.toBe(identity);await page.reload();await category(page,mode.includes('endpoint')?'模型服务与用途':'聊天与视觉');await expect(field).toHaveValue(draft);
 });
});

for(const status of [409,503])test('configuration recovery distinguishes HTTP '+status+' after reopening',{tag:'@schedule'},async({page,app})=>{
 await app.open('/settings');
 await category(page,'模型服务与用途');
 await page.route('**/api/providers/endpoints',route=>route.request().method()==='PUT'?route.fulfill({status,json:{code:status===409?'configuration_version_conflict':'request_failed'}}):route.continue());
 await page.locator('[data-section="服务地址"] .management-block').first().getByLabel('服务地址',{exact:true}).fill('https://fixture-model.invalid/v3');
 await press(page,page.getByTestId('config-save'));
 const title=status===409?'设置版本已变化':'原设置提交结果待核对';
 await expect(page.getByText(title,{exact:true})).toBeVisible();
 await openOperationRecords(page,new RegExp(title));
 await press(page,page.getByRole('link',{name:'返回这项操作'}));
 await page.reload();
 await expect(page.getByText(title,{exact:true})).toBeVisible();
});
