import {journey,test,expect,press,choose,fid} from './support/journey';
const base='/api/fluctlights/'+fid;

for(const mode of ['normal','delete-failure'])test.describe('media deletion '+mode,()=>{test.use({journeyScenario:{MEDIA:mode}});journey('media-grants-delete',async({page,app})=>{
 await app.open('/media/replica-unused');const detail=page.getByRole('dialog');
 await press(page,detail.getByRole('button',{name:'引用授权与删除管理',exact:true}));
 await press(page,detail.getByRole('button',{name:'新增参考授权',exact:true}));
 const grant=page.getByRole('dialog',{name:'限定图片参考用途',exact:true});
 await choose(page,'授权目标类型','角色');await choose(page,'明确授权目标','林岚 · 验收样本');await choose(page,'参考用途','场景参考');
 await grant.getByLabel('授权原因',{exact:true}).fill('仅作为这次场景画面的参考');
 await press(page,grant.getByRole('button',{name:'保存参考授权',exact:true}));await expect(grant.getByRole('alert').first()).toBeVisible();
 await press(page,grant.getByRole('checkbox',{name:'确认传送参考图片',exact:true}));
 const added=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname==='/api/media-reference-grants');
 await press(page,grant.getByRole('button',{name:'保存参考授权',exact:true}));const saved=await(await added).json();await expect(grant).toHaveCount(0);
 expect(saved).toMatchObject({asset_id:'replica-unused',target_scope:'fluctlight',target_id:fid,purpose:'scene',status:'active'});
 await press(page,detail.getByRole('button',{name:'授权历史',exact:true}));await expect(detail.getByRole('button',{name:'授权修订记录',exact:true})).toHaveCount(1);
 await press(page,detail.getByRole('button',{name:'实际使用记录',exact:true}));await expect(detail.getByText('尚无这类记录。',{exact:true})).toBeVisible();
 await press(page,detail.getByRole('button',{name:'撤销授权',exact:true}));const revoke=page.getByRole('dialog',{name:'撤销这份参考授权？',exact:true});
 await revoke.getByLabel('撤销原因',{exact:true}).fill('本次参考已经不再需要');await press(page,revoke.getByRole('button',{name:'确认撤销授权',exact:true}));await expect(revoke).toHaveCount(0);
 await press(page,detail.getByRole('button',{name:'查看已撤销授权',exact:true}));await expect(detail.getByText('场景参考 · 已撤销',{exact:true})).toBeVisible();
 expect((await(await page.request.get(app.origin+'/api/media-reference-grants/'+saved.id)).json()).status).toBe('revoked');
 await press(page,detail.getByRole('button',{name:'实际引用与删除',exact:true}));await press(page,detail.getByRole('button',{name:'重新查询状态与引用',exact:true}));
 await expect(detail.getByText('实际引用总数：0',{exact:true})).toBeVisible();
 await press(page,detail.getByRole('button',{name:'申请删除指定版本',exact:true}));const deletion=page.getByRole('dialog',{name:'删除指定媒体版本',exact:true});
 await deletion.getByLabel('删除或重试原因',{exact:true}).fill('确认无引用后删除此虚构样本');await press(page,deletion.getByRole('checkbox',{name:'确认删除指定对象版本',exact:true}));
 await press(page,deletion.getByRole('button',{name:'取消',exact:true}));expect((await(await page.request.get(app.origin+'/api/media-assets/replica-unused')).json()).readable).toBe(true);
 await press(page,detail.getByRole('button',{name:'申请删除指定版本',exact:true}));await deletion.getByLabel('删除或重试原因',{exact:true}).fill('确认无引用后删除此虚构样本');await press(page,deletion.getByRole('checkbox',{name:'确认删除指定对象版本',exact:true}));
 await press(page,deletion.getByRole('button',{name:'确认申请删除',exact:true}));await expect(deletion).toHaveCount(0);
 if(mode==='delete-failure'){await expect(detail.getByText('删除未完成',{exact:true})).toBeVisible();const current=await(await page.request.get(app.origin+'/api/media-assets/replica-unused')).json(),original=await(await page.request.get(app.origin+'/api/media-deletions/'+current.deletion_id)).json();await press(page,detail.getByRole('link',{name:'查看原删除任务',exact:true}));await expect(page).toHaveURL(new RegExp(original.task_id));await expect(page.getByRole('button',{name:'刷新任务状态',exact:true})).toBeVisible();await page.goBack();await press(page,page.getByRole('dialog').getByRole('button',{name:'引用授权与删除管理',exact:true}));await press(page,page.getByRole('dialog').getByRole('button',{name:'实际引用与删除',exact:true}));await press(page,page.getByRole('dialog').getByRole('button',{name:'重试失败的原删除',exact:true}));const retry=page.getByRole('dialog',{name:'重试失败的原删除',exact:true});await retry.getByLabel('删除或重试原因',{exact:true}).fill('重试原失败删除，保留对象版本与任务身份');await press(page,retry.getByRole('button',{name:'确认重试原删除',exact:true}));await expect(retry).toHaveCount(0);const saved=await(await page.request.get(app.origin+'/api/media-deletions/'+original.id)).json();expect(saved.id).toBe(original.id);expect(saved.attempt).toBe(2);const write=(await app.traffic()).find(row=>row.method==='POST'&&row.path.endsWith('/'+original.id+'/retry'));expect(write!.body.expectedRevision).toBe(original.revision);}
 await expect(detail.getByText('指定对象版本已确认删除',{exact:true})).toBeVisible({timeout:20000});
 const asset=await(await page.request.get(app.origin+'/api/media-assets/replica-unused')).json();expect(asset).toMatchObject({status:'deleted',readable:false});
});});

for(const scenario of ['normal','generation-failure'])test.describe('generation '+scenario,()=>{
 test.use({journeyScenario:{MEDIA:scenario}});
 journey('media-generation',async({page,app})=>{
  await app.open('/c/'+fid+'/media/generate');const form=page.locator('[data-slot="workspace-command-inline"]');
  await expect(form.getByRole('button',{name:'提交图片请求',exact:true})).toBeDisabled();
  await form.getByLabel('画面描述',{exact:true}).fill('画一张窗边的书页，保留柔和午后光线。');await form.getByLabel('请求原因',{exact:true}).fill('检验实际图片请求和结果归属');
  if(scenario==='normal'){await choose(page,'画面地点','迟山书店');await press(page,form.getByRole('button',{name:/^关联登记物品 ·/}));await press(page,form.locator('.media-picker-row').filter({hasText:'青绿棉质上衣'}).getByRole('button',{name:'关联画面',exact:true}));await press(page,form.getByRole('button',{name:/^参考图片 ·/}));await press(page,form.getByRole('button',{name:'选择参考',exact:true}).first());}
  const accepted=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname.endsWith('/media-generations'));
  await press(page,form.getByRole('button',{name:'提交图片请求',exact:true}));const request=(await(await accepted).json()).request;
  expect(request.kind).toBe('media_generate');
  if(scenario==='normal'){
   await expect(page.getByText('图片已生成，实际资产已读回。',{exact:true})).toBeVisible({timeout:20000});
   const result=await(await page.request.get(app.origin+base+'/media-generations/'+request.id)).json();expect(result.request.status).toBe('completed');expect(result.asset.readable).toBe(true);const write=(await app.traffic()).find(row=>row.method==='POST'&&row.path.endsWith('/media-generations'))!;expect(write.body).toMatchObject({itemId:'clothing-0',expectedItemRevision:1,placeId:fid+'-shop',referenceAsset:{grantRevision:1,assetId:'replica-landscape',purpose:'scene'}});expect(result.asset.source_snapshot).toMatchObject({request_id:request.id,item:{id:'clothing-0'},place:{id:fid+'-shop'},reference_asset:{id:write.body.referenceAsset.grantId}});
   await press(page,page.getByRole('button',{name:'查看实际素材与来源',exact:true}));await expect(page.getByRole('dialog')).toContainText('画一张窗边的书页');
  }else{
   await expect(page.locator('.r-image-result').getByRole('alert')).toBeVisible();
   const before=(await app.traffic()).filter(r=>r.method==='POST'&&r.path.endsWith('/media-generations'));const reading=page.waitForResponse(r=>r.request().method()==='GET'&&new URL(r.url()).pathname.endsWith('/media-generations/'+request.id));await press(page,page.getByRole('button',{name:'继续查询实际结果',exact:true}));expect((await(await reading).json()).request).toMatchObject({id:request.id,status:'failed'});await expect(page.locator('.r-image-result')).toContainText('服务暂时无法连接，请稍后重新读取。');expect((await app.traffic()).filter(r=>r.method==='POST'&&r.path.endsWith('/media-generations'))).toHaveLength(before.length);
  }
 });
});

journey('avatar',async({page,app})=>{
 await app.open('/c/'+fid+'/media/avatar?asset=replica-landscape');
 await press(page,page.getByRole('button',{name:'明确选择链接中的图片',exact:true}));await page.getByLabel('选择原因',{exact:true}).fill('明确选择自己的窗边素材作为头像');
 await press(page,page.getByRole('button',{name:'保存显示头像',exact:true}));
 await expect(page.getByText('明确选择自己的窗边素材作为头像',{exact:true})).toBeVisible();
 let saved=await(await page.request.get(app.origin+base+'/display-avatar')).json();expect(saved).toMatchObject({mode:'asset',selection:{asset_id:'replica-landscape'},avatar:{asset_id:'replica-landscape'}});
 await press(page,page.getByRole('radio',{name:'使用生成的头像',exact:true}));await page.getByLabel('选择原因',{exact:true}).fill('切回已经通过审核的独立头像');await press(page,page.getByRole('button',{name:'保存显示头像',exact:true}));
 await expect(page.getByText('切回已经通过审核的独立头像',{exact:true})).toBeVisible();saved=await(await page.request.get(app.origin+base+'/display-avatar')).json();expect(saved.mode).toBe('canonical');expect(saved.avatar.asset_id).not.toBe('replica-landscape');
 const original=saved.avatar.asset_id;await press(page,page.getByRole('button',{name:'生成新头像',exact:true}));const form=page.getByRole('dialog',{name:'生成独立头像',exact:true});await press(page,form.getByRole('button',{name:'开始生成头像',exact:true}));await expect(form).toHaveCount(0);
 await expect(page.getByRole('link',{name:'前往审核头像',exact:true})).toBeVisible({timeout:20000});
 saved=await(await page.request.get(app.origin+base+'/display-avatar')).json();expect(saved.generation.status).toBe('awaiting_review');expect(saved.avatar.asset_id).toBe(original);await press(page,page.getByRole('link',{name:'前往审核头像',exact:true}));await press(page,page.getByRole('button',{name:'查看并审核头像',exact:true}));const review=page.getByRole('dialog',{name:'评审头像',exact:true});if(page.viewportSize()!.width<640)await press(page,review.getByRole('tab',{name:'2 填写决定',exact:true}));await press(page,review.getByRole('radio',{name:'通过',exact:true}));await press(page,review.getByRole('button',{name:'提交人工评审',exact:true}));await expect(review).toHaveCount(0);await page.goBack();saved=await(await page.request.get(app.origin+base+'/display-avatar')).json();expect(saved.mode).toBe('canonical');expect(saved.avatar.asset_id).not.toBe(original);await expect(page.locator('.replica-media')).toContainText('显示头像');
});

for(const decision of ['accepted','regenerate'])test.describe('visual '+decision,()=>{
 journey('visual-identity',async({page,app})=>{
  await app.open('/c/'+fid+'/media/identity');const before=await(await page.request.get(app.origin+base+'/visual-identity')).json();
  await press(page,page.getByRole('button',{name:'编辑视觉定义',exact:true}));const form=page.getByRole('dialog',{name:'视觉定义',exact:true});
  await form.getByLabel('外貌要点',{exact:true}).fill('保留原有五官，使用自然的深棕短发。');await form.getByLabel('保存原因',{exact:true}).fill('明确补充可审阅的形象参考');await press(page,form.getByRole('button',{name:'保存视觉定义',exact:true}));await expect(form).toHaveCount(0);
  const brief=await(await page.request.get(app.origin+base+'/visual-brief')).json();expect(brief.brief.appearance).toBe('保留原有五官，使用自然的深棕短发。');
  await press(page,page.getByRole('button',{name:'查看候选并评审',exact:true}));const review=page.getByRole('dialog',{name:'评审这次视觉候选',exact:true});
  if(page.viewportSize()!.width<640)await press(page,review.getByRole('tab',{name:'2 填写决定',exact:true}));
  await press(page,review.getByRole('radio',{name:decision==='accepted'?'通过':'不通过',exact:true}));if(decision==='regenerate')await review.getByLabel('不通过的原因',{exact:true}).fill('请保持原有深棕短发，避免错误发色。');
  await press(page,review.getByRole('button',{name:'提交人工评审',exact:true}));await expect(review).toHaveCount(0);
  const actual=await(await page.request.get(app.origin+base+'/visual-identity')).json();
  if(decision==='accepted'){expect(actual.current_revision).toBe(before.current_revision+1);expect(actual.canonical_asset_id).toBe(before.session.attempts.find((a:any)=>a.attempt_number===before.session.current_attempt).candidate_asset_id);await expect(page.getByRole('button',{name:'查看并审核角色设定图',exact:true})).toBeVisible({timeout:20000});
   for(const kind of ['角色设定图','头像']){
    await press(page,page.getByRole('button',{name:'查看并审核'+kind,exact:true}));const derived=page.getByRole('dialog',{name:'评审'+kind,exact:true});
    if(page.viewportSize()!.width<640)await press(page,derived.getByRole('tab',{name:'2 填写决定',exact:true}));
    await press(page,derived.getByRole('radio',{name:'通过',exact:true}));await press(page,derived.getByRole('button',{name:'提交人工评审',exact:true}));await expect(derived).toHaveCount(0);
   }
   const completed=await(await page.request.get(app.origin+base+'/visual-identity')).json();expect(completed.session.status).toBe('completed');expect(completed.character_sheet_asset_id).toBeTruthy();expect(completed.generated_reviews.avatar.status).toBe('accepted');await press(page,page.getByRole('button',{name:'查看实际素材',exact:true}));await expect(page.getByRole('dialog')).toContainText('角色设定图');await press(page,page.getByRole('dialog').getByRole('button',{name:'关闭',exact:true}));
   await press(page,page.getByRole('button',{name:'生成新候选',exact:true}));const generation=page.getByRole('dialog',{name:'生成新的视觉候选',exact:true});await generation.getByLabel('生成原因',{exact:true}).fill('使用新定义重新准备候选，保留原规范');
   await press(page,generation.getByRole('button',{name:'开始准备候选',exact:true}));await expect(generation).toHaveCount(0);await expect(page.getByRole('button',{name:'查看候选并评审',exact:true})).toBeEnabled({timeout:20000});
   expect((await(await page.request.get(app.origin+base+'/visual-identity')).json()).canonical_asset_id).toBe(completed.canonical_asset_id);
  }
  else{expect(actual.canonical_asset_id).toBe(before.canonical_asset_id);await expect(page.getByRole('button',{name:'查看候选并评审',exact:true})).toBeVisible({timeout:20000});expect((await(await page.request.get(app.origin+base+'/visual-identity')).json()).session.current_attempt).toBe(before.session.current_attempt+1);}
 });
});
