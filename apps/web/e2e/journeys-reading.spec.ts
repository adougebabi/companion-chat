import {journey,test,expect,press,choose,fid} from './support/journey';

test('feed detail groups responses and leaves one gap before comments',{tag:['@journeys']},async({page,app})=>{
  if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
  await app.open('/settings?section='+encodeURIComponent('高级'));
  const preference=page.getByRole('switch',{name:'在业务页面显示开发者详情',exact:true});
  if(await preference.getAttribute('aria-checked')==='false')await press(page,preference);
  await app.open('/feed');
  await press(page,page.getByTestId('feed-post-post-two').getByRole('button',{name:'查看详情',exact:true}));
  const detail=page.getByRole('dialog',{name:'一个生活片刻',exact:true});
  await press(page,detail.getByRole('button',{name:'更多回应与实际来源',exact:true}));
  const responses=detail.getByTestId('feed-post-post-two').locator('.lp-action-row'),total=detail.getByText(/^全部回应 \d/),empty=detail.getByText('尚无你的回应',{exact:true});
  await expect(empty).toBeVisible();
  const actions=(await responses.boundingBox())!,count=(await total.boundingBox())!,none=(await empty.boundingBox())!;
  expect(count.y-actions.y-actions.height).toBeGreaterThanOrEqual(8);
  expect(none.y-count.y-count.height).toBeGreaterThanOrEqual(8);
  const raw=detail.getByRole('button',{name:'原始动态记录（诊断）',exact:true});
  await expect(raw).toBeVisible();
  for(const expanded of [false,true]){
    if(expanded)await press(page,raw);
    const post=(await detail.getByTestId('feed-post-post-two').boundingBox())!,comments=(await detail.locator('.companion-comments').boundingBox())!;
    expect(comments.y-post.y-post.height).toBeGreaterThanOrEqual(12);
    expect(comments.y-post.y-post.height).toBeLessThanOrEqual(24);
    await app.checkpoint(expanded?'feed-response-source-open':'feed-response-source-closed');
  }
});

journey('memory-commands',async({page,app})=>{
  await app.open('/c/'+fid+'/growth');
  const mobile=page.viewportSize()!.width<640;
  if(mobile)await press(page,page.getByRole('button',{name:'筛选',exact:true}));
  await choose(page,'记忆类型','关系');
  if(mobile)await press(page,page.getByRole('dialog').getByRole('button',{name:'完成',exact:true}));
  await page.getByLabel('搜索记忆正文',{exact:true}).fill('下雨');
  await press(page,page.getByRole('button',{name:'应用记忆搜索',exact:true}));
  await press(page,page.getByRole('button',{name:'查看记忆 你喜欢下雨天，也喜欢坐在窗边读书。',exact:true}));
  const detail=page.getByRole('dialog',{name:'记忆详情',exact:true}),revised='你喜欢下雨天，也愿意在窗边画速写。';
  await press(page,detail.getByRole('button',{name:'记错了，纠正一下',exact:true}));
  const edit=page.getByRole('dialog',{name:'纠正这段记忆',exact:true});
  await edit.getByLabel('记忆修正正文',{exact:true}).fill(revised);
  await edit.getByLabel('记忆操作说明',{exact:true}).fill('补充虚构样本中的偏好');
  await press(page,edit.getByRole('button',{name:'保存纠正',exact:true}));
  await expect(edit).toHaveCount(0);
  await press(page,detail.getByRole('tab',{name:'这段记忆',exact:true}));await expect(detail).toContainText(revised);
  await press(page,detail.getByRole('button',{name:'遗忘这段记忆',exact:true}));
  const forget=page.getByRole('dialog',{name:'不再把这段记忆作为当前认识？',exact:true});
  await press(page,forget.getByRole('button',{name:'取消',exact:true}));
  const resource=app.origin+'/api/memories/'+fid+'-memory-one';
  expect((await(await page.request.get(resource)).json()).status).toBe('active');
  await press(page,detail.getByRole('button',{name:'遗忘这段记忆',exact:true}));
  await forget.getByLabel('记忆操作说明',{exact:true}).fill('验证遗忘与历史保留');
  await press(page,forget.getByRole('button',{name:'确认遗忘',exact:true}));await expect(forget).toHaveCount(0);
  expect((await(await page.request.get(resource)).json()).status).toBe('forgotten');
  await press(page,detail.getByRole('tab',{name:'修订记录',exact:true}));
  await press(page,detail.locator('.lp-history-item').filter({hasText:revised}).getByRole('button',{name:'补偿恢复至此版',exact:true}).first());
  const restore=page.getByRole('dialog',{name:'补偿恢复这段历史记忆',exact:true});
  await restore.getByLabel('记忆操作说明',{exact:true}).fill('恢复已核对的历史内容');
  await press(page,restore.getByRole('button',{name:'确认补偿恢复',exact:true}));await expect(restore).toHaveCount(0);
  const saved=await(await page.request.get(resource)).json();expect(saved.status).toBe('active');expect(saved.content).toBe(revised);expect(saved.revision).toBeGreaterThan(3);
  await press(page,detail.getByRole('button',{name:'关闭',exact:true}));
  await page.reload();await expect(page.getByRole('button',{name:'查看记忆 '+revised,exact:true})).toBeVisible();
});

journey('diary-annotation',async({page,app},info)=>{
  await app.open('/c/'+fid+'/life/diary');
  await page.getByLabel('搜索日记',{exact:true}).fill('隔离验收');
  await press(page,page.locator('.lp-diary-index button').first());
  const article=page.getByRole('article',{name:'日记正文',exact:true}),body=article.locator('.lp-paper-body'),original=await body.innerText();
  await press(page,page.getByRole('button',{name:'写一点批注',exact:true}));
  const form=page.locator('[data-slot="workspace-command-inline"]:not([data-layout="composer"])');
  await form.getByLabel('日记批注',{exact:true}).fill('取消的批注');await press(page,form.getByRole('button',{name:'取消',exact:true}));
  expect((await app.traffic()).filter(r=>r.path.endsWith('/annotation')&&r.method!=='GET')).toHaveLength(0);
  await press(page,page.getByRole('button',{name:'写一点批注',exact:true}));
  await form.getByLabel('日记批注',{exact:true}).fill('这段日常值得慢慢记住');await press(page,form.getByRole('checkbox'));
  await press(page,form.getByRole('button',{name:'保存批注',exact:true}));await expect(form).toHaveCount(0);
  await expect(body).toHaveText(original);
  const row=await(await page.request.get(app.origin+'/api/fluctlights/'+fid+'/diary/diary-fixture-one')).json();
  expect(row.annotation.note).toBe('这段日常值得慢慢记住');expect(row.annotation.favorite).toBe(true);expect(row.body).toBe(original);
  await expect(page.getByText('这段日常值得慢慢记住',{exact:true})).toBeVisible();
  if(page.viewportSize()!.width<640)await press(page,page.getByRole('button',{name:'返回日记目录',exact:true}));
  await page.getByLabel('搜索日记',{exact:true}).fill('');
  await expect(page.locator('[data-slot="sheet-overlay"]')).toHaveCount(0);
  const favorite=page.getByRole('switch',{name:'只看收藏',exact:true});
  // Bring the switch into view with real scrolling before measuring its hit point.
  await press(page,favorite);
  await expect.poll(()=>favorite.evaluate(el=>{const b=el.getBoundingClientRect(),hit=document.elementFromPoint(b.x+b.width/2,b.y+b.height/2);return !!hit&&(hit===el||el.contains(hit));})).toBe(true);
  await info.attach('diary-controls',{body:JSON.stringify(await page.locator('.replica-diary-controls [aria-label]').evaluateAll(nodes=>nodes.map(node=>({label:node.getAttribute('aria-label'),box:node.getBoundingClientRect().toJSON(),position:getComputedStyle(node).position,touchWidth:getComputedStyle(node,'::after').width}))),null,2),contentType:'application/json'});
  await expect(page.locator('.lp-diary-index button')).toHaveCount(2);
  await press(page,page.locator('.lp-diary-index button').first());await expect(page.getByRole('article',{name:'日记正文',exact:true}).locator('.lp-paper-body')).toHaveText(original);
});

journey('feed-publish',async({page,app})=>{
  await app.open('/feed');await press(page,page.getByRole('button',{name:'我来发动态',exact:true}));
  const compose=page.getByRole('dialog',{name:'留下一点今天的生活',exact:true});
  await compose.getByLabel('动态正文',{exact:true}).fill('取消发布的草稿');await press(page,compose.getByRole('button',{name:'取消',exact:true}));
  expect((await app.traffic()).filter(r=>r.method==='POST'&&r.path==='/api/moments')).toHaveLength(0);
  await press(page,page.getByRole('button',{name:'我来发动态',exact:true}));
  const text='旅程动态：今天在窗边画了一幅速写。';await compose.getByLabel('动态正文',{exact:true}).fill(text);
  await press(page,compose.getByRole('button',{name:/从我的素材库选择附件/}));
  await press(page,compose.locator('.feed-picker-row').filter({hasText:'午后的窗边'}).getByRole('button',{name:'选择',exact:true}));
  await press(page,compose.getByRole('link',{name:'上传或管理素材',exact:true}));
  await expect(page.locator('.replica-media')).toBeVisible();await page.goBack();
  await press(page,page.getByRole('button',{name:'继续核对动态发布',exact:true}));
  await expect(compose.getByLabel('动态正文',{exact:true})).toHaveValue(text);await expect(compose.getByRole('button',{name:'移除 午后的窗边',exact:true})).toBeVisible();
  const published=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname==='/api/moments');
  await press(page,compose.getByRole('button',{name:'发布动态',exact:true}));const post=await(await published).json();
  const detail=page.getByRole('dialog',{name:'一个生活片刻',exact:true});await expect(detail).toContainText(text);
  await detail.getByLabel('评论内容',{exact:true}).fill('保留这次真实形状的虚构评论');
  await press(page,detail.getByRole('button',{name:'发布评论',exact:true}));
  await expect(detail.getByText('保留这次真实形状的虚构评论',{exact:true})).toBeVisible();
  await press(page,detail.getByRole('button',{name:'关闭',exact:true}));
  const saved=await(await page.request.get(app.origin+'/api/moment-feed/'+post.id)).json();expect(saved.text).toBe(text);expect(saved.media_asset_ids).toEqual(['replica-landscape']);
  await page.reload();await expect(page.getByText(text,{exact:true})).toBeVisible();await press(page,page.getByTestId('feed-post-'+post.id).getByRole('button',{name:'查看动态详情',exact:true}));await expect(detail).toContainText('保留这次真实形状的虚构评论');await expect(detail.getByRole('link',{name:'查看媒体来源',exact:true})).toBeVisible();await press(page,detail.getByRole('button',{name:'关闭',exact:true}));await press(page,page.getByTestId('feed-post-post-one').getByRole('button',{name:'查看动态详情',exact:true}));for(const note of ['分页留言一：阅读窗边的光','分页留言二：保留原评论来源']){const reopen=detail.getByRole('button',{name:'写评论或继续核对原提交',exact:true});if(await reopen.isVisible())await press(page,reopen);await detail.getByLabel('评论内容',{exact:true}).fill(note);await press(page,detail.getByRole('button',{name:'发布评论',exact:true}));await expect(detail.getByText(note,{exact:true})).toBeVisible();await expect(detail.getByLabel('评论内容',{exact:true})).toHaveCount(0);}await press(page,detail.getByRole('button',{name:'加载更多评论',exact:true}));await expect(detail).toContainText('这一句读起来很温柔。');await expect(detail).toContainText('我也想读读这本书。');await expect(detail.getByText('分页留言一：阅读窗边的光',{exact:true})).toHaveCount(1);
});

journey('feed-reactions',async({page,app})=>{
  await app.open('/feed');const card=page.getByTestId('feed-post-post-two'),resource=app.origin+'/api/moment-feed/post-two';
  await press(page,card.getByRole('button',{name:'赞这条动态',exact:true}));
  const reaction=page.getByRole('dialog',{name:'回应这个片刻',exact:true});await choose(page,'回应','关心');
  await press(page,reaction.getByRole('button',{name:'确认回应',exact:true}));await expect(reaction).toHaveCount(0);expect((await(await page.request.get(resource)).json()).viewer_reaction).toBe('care');
  await press(page,card.getByRole('button',{name:'赞这条动态',exact:true}));await choose(page,'回应','取消我的回应');
  await press(page,reaction.getByRole('button',{name:'确认回应',exact:true}));await expect(reaction).toHaveCount(0);expect((await(await page.request.get(resource)).json()).viewer_reaction).toBeNull();
  await press(page,card.getByRole('button',{name:'隐藏这条动态',exact:true}));
  const hide=page.getByRole('dialog',{name:'隐藏这条动态？',exact:true});await press(page,hide.getByRole('button',{name:'取消',exact:true}));expect((await(await page.request.get(resource)).json()).status).toBe('visible');
  await press(page,card.getByRole('button',{name:'隐藏这条动态',exact:true}));await press(page,hide.getByRole('button',{name:'确认隐藏',exact:true}));await expect(hide).toHaveCount(0);await expect(card).toHaveCount(0);
  const mobile=page.viewportSize()!.width<640;if(mobile)await press(page,page.getByRole('button',{name:'筛选动态',exact:true}));
  await choose(page,'动态展示状态','已隐藏');if(mobile)await press(page,page.getByRole('dialog',{name:'筛选动态',exact:true}).getByRole('button',{name:'完成',exact:true}));
  await expect(card).toBeVisible();await press(page,card.getByRole('button',{name:'恢复展示动态',exact:true}));
  const restore=page.getByRole('dialog',{name:'恢复展示这条动态？',exact:true});await press(page,restore.getByRole('button',{name:'确认恢复展示',exact:true}));await expect(restore).toHaveCount(0);
  expect((await(await page.request.get(resource)).json()).status).toBe('visible');
  if(mobile)await press(page,page.getByRole('button',{name:'筛选动态',exact:true}));await choose(page,'动态展示状态','可见动态');if(mobile)await press(page,page.getByRole('dialog',{name:'筛选动态',exact:true}).getByRole('button',{name:'完成',exact:true}));
  await page.reload();await expect(card).toBeVisible();
});
