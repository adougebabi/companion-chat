import {journey,test,expect,press,choose,fid} from './support/journey';

test('profile reading gives state transitions useful labels without exposing local keys',{tag:['@journeys']},async({page,app})=>{
  if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
  await page.route('**/api/fluctlights/'+fid+'/detail',async route=>{
    const response=await route.fetch(),detail=await response.json();
    detail.core_persona.personality_system.behavior_state_machine={
      initial_state:'平静',states:[{name:'平静',description:'先听对方说完'}],
      transitions:[{id:'trans_2',from:'平静',to:'专注',condition:'聊到想认真讨论的事'},'trans_3'],
      unfamiliar_notes:{nested_notes:{summary:'依然保留自己的节奏'}},
    };
    const social={craft_history:{unmapped_detail:'偶尔修补旧书',enabled:false,count:0}};
    detail.life_profile.social_background=social;
    detail.core_persona.life_profile.social_background=social;
    await route.fulfill({response,json:detail});
  });
  await app.open('/c/'+fid+'/profile');
  await press(page,page.getByRole('tab',{name:'性格与人格',exact:true}));
  await expect(page.getByText('聊到想认真讨论的事',{exact:true})).toBeVisible();
  await expect(page.getByText('依然保留自己的节奏',{exact:true})).toBeVisible();
  const pane=page.getByRole('tabpanel');
  await expect(pane).not.toContainText(/trans_[23]|补充说明|子项/);
  const labels=await pane.locator('dt').allTextContents();
  expect(labels).toContain('初始状态');expect(labels).toContain('转换规则');
  expect(labels.every(label=>label.trim()&&/\p{Script=Han}/u.test(label))).toBe(true);
  await app.checkpoint('profile-state-transitions');
  await press(page,page.getByRole('tab',{name:'生活与此刻',exact:true}));
  await expect(page.getByText('偶尔修补旧书',{exact:true})).toBeVisible();
  await expect(pane).not.toContainText(/unmapped_detail|补充说明|子项/);
  await app.checkpoint('profile-readable-life');
});

journey('profile-edit',async({page,app})=>{
  await app.open('/c/'+fid+'/profile');
  const resource=app.origin+'/api/fluctlights/'+fid+'/detail',before=await(await page.request.get(resource)).json();
  await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));
  const editor=page.getByRole('dialog',{name:/^编辑.*的资料$/});
  await editor.getByLabel('名字',{exact:true}).fill('不保存的资料');
  await press(page,editor.getByRole('button',{name:'取消',exact:true}));
  const discard=page.getByRole('alertdialog',{name:'放下这次修改？',exact:true});
  await press(page,discard.getByRole('button',{name:'继续编辑',exact:true}));await expect(editor.getByLabel('名字',{exact:true})).toHaveValue('不保存的资料');
  await press(page,editor.getByRole('button',{name:'取消',exact:true}));await press(page,discard.getByRole('button',{name:'放弃修改',exact:true}));await expect(editor).toHaveCount(0);
  expect((await(await page.request.get(resource)).json()).current_revision).toBe(before.current_revision);
  await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));
  await editor.getByLabel('名字',{exact:true}).fill('林岚 · 资料旅程');
  await press(page,editor.getByRole('tab',{name:'性格与表达',exact:true}));await choose(page,'回复风格','温和细腻');
  await press(page,editor.getByRole('tab',{name:'生活设定',exact:true}));await editor.getByLabel('生活习惯',{exact:true}).fill('睡前阅读，也画一会儿速写。');
  await press(page,editor.getByRole('tab',{name:'基本资料',exact:true}));await expect(editor.getByLabel('名字',{exact:true})).toHaveValue('林岚 · 资料旅程');
  let rejected=false;
  await page.route(/\/foundation-revisions$/,async route=>{if(route.request().method()==='POST'&&!rejected){rejected=true;return route.fulfill({status:409,json:{code:'revision_conflict',message:'资料版本变化，保留草稿重新核对'}});}await route.continue();});
  await press(page,editor.getByRole('button',{name:'保存资料',exact:true}));
  await press(page,editor.getByRole('button',{name:'读取最新资料，保留当前编辑',exact:true}));
  await expect(editor.getByLabel('名字',{exact:true})).toHaveValue('林岚 · 资料旅程');
  await press(page,editor.getByRole('button',{name:'保存资料',exact:true}));await expect(editor).toHaveCount(0);
  const saved=await(await page.request.get(resource)).json();expect(saved.identity.name).toBe('林岚 · 资料旅程');expect(saved.behavioral_policy.response_style).toBe('温和细腻');expect(saved.life_profile.life_habits).toBe('睡前阅读，也画一会儿速写。');expect(saved.life_profile.extension).toEqual(before.life_profile.extension);
  await page.reload();await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));await expect(editor.getByLabel('名字',{exact:true})).toHaveValue('林岚 · 资料旅程');
  await press(page,editor.getByRole('button',{name:'取消',exact:true}));
});

journey('profile-switch',async({page,app})=>{
  await app.open('/c/'+fid+'/profile');await press(page,page.getByRole('tab',{name:'性格与人格',exact:true}));
  await press(page,page.getByRole('button',{name:'切换人格',exact:true}));
  const form=page.getByRole('dialog',{name:'切换当前人格',exact:true});
  await choose(page,'目标人格','专注人格');await form.getByLabel('切换原因',{exact:true}).fill('想一起认真讨论一本书');
  await expect(form.getByRole('button',{name:'确认切换',exact:true})).toBeDisabled();await press(page,form.getByRole('checkbox',{name:'确认向当前角色提出切换',exact:true}));
  await press(page,form.getByRole('button',{name:'确认切换',exact:true}));await expect(form).toHaveCount(0,{timeout:20000});
  const saved=await(await page.request.get(app.origin+'/api/fluctlights/'+fid+'/detail')).json();expect(saved.personality_runtime.active_profile_id).toBe('focused');expect(saved.persona_switch_history).toHaveLength(1);
  await page.reload();await press(page,page.getByRole('tab',{name:'性格与人格',exact:true}));await expect(page.locator('.companion-timeline')).toContainText('想一起认真讨论一本书');
});

for(const mode of ['switch-rejected','switch-unknown','switch-readback'])test.describe('persona recovery '+mode,()=>{
 test.use({journeyScenario:{PROFILE:mode}});
 journey('profile-switch',async({page,app})=>{
  await app.open('/c/'+fid+'/profile');const api='/api/fluctlights/'+fid,initial=await(await page.request.get(app.origin+api+'/detail')).json();await press(page,page.getByRole('tab',{name:'性格与人格',exact:true}));await press(page,page.getByRole('button',{name:'切换人格',exact:true}));const form=page.getByRole('dialog',{name:'切换当前人格',exact:true});await choose(page,'目标人格','专注人格');await form.getByRole('textbox',{name:'切换原因',exact:true}).fill('原切换：一起认真讨论这本书');await press(page,form.getByRole('checkbox',{name:'确认向当前角色提出切换',exact:true}));
  let completed=false,failed=false,allowRead=false;if(mode==='switch-readback'){
   await page.route('**/api/owner-requests/profile-persona-*',async route=>{const r=await route.fetch(),body=await r.json();if(body.status==='completed')completed=true;await route.fulfill({response:r});});
   await page.route('**'+api+'/detail',async route=>{if(completed&&!allowRead){failed=true;return route.fulfill({status:503,json:{code:'fixture_readback_failed',message:'实际人格暂未完整读回'}});}return route.continue();});
  }
  await press(page,form.getByRole('button',{name:'确认切换',exact:true}));
  if(mode==='switch-unknown'){
   await expect(form.getByRole('button',{name:'核对或重试原切换',exact:true})).toBeVisible();await form.getByRole('textbox',{name:'切换原因',exact:true}).fill('后续草稿：另一次尚未提交的邀请');await press(page,form.getByRole('button',{name:'关闭',exact:true}));await page.reload();await press(page,page.getByRole('tab',{name:'性格与人格',exact:true}));await press(page,page.getByRole('button',{name:'切换人格',exact:true}));await press(page,form.getByRole('button',{name:'核对或重试原切换',exact:true}));await expect(form.getByRole('textbox',{name:'切换原因',exact:true})).toHaveValue('后续草稿：另一次尚未提交的邀请');
  }
  if(mode==='switch-readback'){await expect.poll(()=>failed,{timeout:20000}).toBe(true);await expect(form.getByRole('button',{name:'重新读取人格切换结果',exact:true})).toBeVisible();allowRead=true;await press(page,form.getByRole('button',{name:'重新读取人格切换结果',exact:true}));}
  if(mode==='switch-rejected'){await expect(form).toContainText('原切换请求未被采纳',{timeout:20000});expect((await(await page.request.get(app.origin+api+'/detail')).json()).personality_runtime).toEqual(initial.personality_runtime);await press(page,form.getByRole('button',{name:'关闭',exact:true}));}
  else {await expect.poll(async()=>(await(await page.request.get(app.origin+api+'/detail')).json()).personality_runtime.active_profile_id,{timeout:20000}).toBe('focused');if(mode==='switch-readback')await expect(form).toHaveCount(0);if(await form.isVisible()){await expect(form.getByRole('textbox',{name:'切换原因',exact:true})).toHaveValue('后续草稿：另一次尚未提交的邀请');await press(page,form.getByRole('button',{name:'关闭',exact:true}));}}
  await expect(form).toHaveCount(0);const writes=(await app.traffic()).filter(row=>row.method==='POST'&&row.path===api+'/persona-switch');expect(writes).toHaveLength(mode==='switch-unknown'?2:1);if(mode==='switch-unknown')expect(writes[0].body).toEqual(writes[1].body);const saved=await(await page.request.get(app.origin+api+'/detail')).json();expect(saved.persona_switch_history).toHaveLength(mode==='switch-rejected'?0:1);
 });
});
