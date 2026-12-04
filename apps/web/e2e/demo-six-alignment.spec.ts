import {test, expect, press, choose, fid} from './support/journey';

test.describe('six Demo layout and interaction fixes', {tag:'@demo-alignment'}, () => {
  test('now presents one upcoming arrangement across the phone boundary', async ({page,app}) => {
    await app.open('/c/'+fid+'/life/now');
    const upcoming=page.getByRole('region',{name:'接下来安排',exact:true});
    await expect(upcoming).toHaveCount(1);
    if(page.viewportSize()!.width<640){
      await expect(page.getByText('接下来的一点小事',{exact:true})).toHaveCount(0);
      const original=page.viewportSize()!;
      for(const width of [639,640,1023,1024]){
        await page.setViewportSize({width,height:900});
        await expect(upcoming).toHaveCount(1);
        if(width<640)await expect(page.getByText('接下来的一点小事',{exact:true})).toHaveCount(0);
        else await expect(page.getByText('接下来的一点小事',{exact:true})).toBeVisible();
      }
      await page.setViewportSize(original);
    }else await expect(page.getByText('接下来的一点小事',{exact:true})).toBeVisible();
    await app.checkpoint('now-single-upcoming');
  });

  test('wardrobe filters use the phone sheet and preserve search through reset', async ({page,app}) => {
    await app.open('/c/'+fid+'/life/wardrobe');
    const phone=page.viewportSize()!.width<640,search=page.getByRole('textbox',{name:'搜索衣服',exact:true});
    await search.fill('外套');
    if(phone)await press(page,page.getByRole('button',{name:'筛选衣柜',exact:true}));
    await choose(page,'按类型筛选','外套');
    if(phone){
      const sheet=page.getByRole('dialog',{name:'筛选衣柜',exact:true});
      await expect(sheet).toHaveAttribute('data-mobile-mode','sheet');
      await app.checkpoint('wardrobe-filter-sheet');
      await press(page,sheet.getByRole('button',{name:/^查看.*衣物$/}));
      await expect(search).toHaveValue('外套');
      await expect(page.locator('.r-garment-card')).not.toHaveCount(0);
      await press(page,page.getByRole('button',{name:'筛选衣柜',exact:true}));
      await expect(sheet.getByRole('combobox',{name:'按类型筛选',exact:true})).toContainText('外套');
      await press(page,sheet.getByRole('checkbox',{name:'查看已归档衣物',exact:true}));
      await expect.poll(async()=> (await app.traffic()).some(row=>row.path.endsWith('/inventory')&&row.query?.state==='archived')).toBe(true);
      await press(page,sheet.getByRole('button',{name:'重置',exact:true}));
      await expect(sheet.getByRole('combobox',{name:'按类型筛选',exact:true})).toContainText('所有类型');
      await expect(sheet.getByRole('checkbox',{name:'查看已归档衣物',exact:true})).not.toBeChecked();
      await press(page,sheet.getByRole('button',{name:/^查看.*衣物$/}));
      await expect(search).toHaveValue('外套');
      await expect(page.getByRole('button',{name:'筛选衣柜',exact:true})).toBeFocused();
    }else{
      await expect(page.getByRole('combobox',{name:'按季节筛选',exact:true})).toBeVisible();
      await expect(page.getByRole('button',{name:'筛选衣柜',exact:true})).toHaveCount(0);
    }
    expect((await app.traffic()).filter(row=>row.path.includes('/inventory')&&row.method!=='GET')).toHaveLength(0);
    await app.checkpoint('wardrobe-filtered-directory');
  });

  test('feed quick ranges preserve committed query and status and clear the opposite scope', async ({page,app}) => {
    await app.open('/feed?status=all&q='+encodeURIComponent('故事'));
    const phone=page.viewportSize()!.width<640;
    if(phone){
      const tabs=page.getByRole('tablist',{name:'动态范围',exact:true});
      await press(page,tabs.getByRole('tab').filter({hasText:'林岚'}));
      let query=new URLSearchParams(new URL(page.url()).hash.split('?')[1]);
      expect(query.get('fid')).toBe(fid);expect(query.get('author')).toBeNull();
      expect(query.get('q')).toBe('故事');expect(query.get('status')).toBe('all');
      await press(page,tabs.getByRole('tab',{name:'我的',exact:true}));
      query=new URLSearchParams(new URL(page.url()).hash.split('?')[1]);
      expect(query.get('author')).toBe('me');expect(query.get('fid')).toBeNull();
      await expect(page.getByText('“我发布的”筛选已读动态；可继续加载更早记录。',{exact:true})).toBeVisible();
      await press(page,tabs.getByRole('tab',{name:'所有人',exact:true}));
      query=new URLSearchParams(new URL(page.url()).hash.split('?')[1]);
      expect(query.get('author')).toBeNull();expect(query.get('fid')).toBeNull();
      expect(query.get('q')).toBe('故事');expect(query.get('status')).toBe('all');
      await press(page,page.getByRole('button',{name:'筛选动态',exact:true}));
      const sheet=page.getByRole('dialog',{name:'筛选动态',exact:true});
      await expect(sheet.getByRole('combobox',{name:'动态展示状态',exact:true})).toContainText('全部动态');
      await app.checkpoint('feed-quick-ranges-and-filter');
      await press(page,sheet.getByRole('button',{name:'完成',exact:true}));
    }else await expect(page.getByRole('combobox',{name:'动态角色范围',exact:true})).toBeVisible();
    const reads=(await app.traffic()).filter(row=>row.path==='/api/moment-feed');
    expect(reads.some(row=>row.query?.q==='故事'&&row.query?.status==='all')).toBe(true);
    expect(reads.some(row=>row.query?.author==='me')).toBe(false);
    await app.checkpoint('feed-range-directory');
  });

  test('studio phone cards are compact and filter reset leaves the unsubmitted search draft', async ({page,app}) => {
    await app.open('/studio');
    const phone=page.viewportSize()!.width<640,card=page.locator('.r-resource-card').first();
    await expect(card).toBeVisible();
    if(phone){
      await expect(page.locator('.r-studio-intro')).toHaveCount(0);
      const thumb=(await card.locator('.r-resource-thumb').boundingBox())!,body=(await card.locator('.r-card-body').boundingBox())!;
      expect(thumb.x+thumb.width).toBeLessThan(body.x);
      expect(Math.abs(thumb.y+thumb.height/2-body.y-body.height/2)).toBeLessThanOrEqual(2);
      expect(thumb.width).toBeCloseTo(76,0);expect(thumb.height).toBeCloseTo(100,0);
      const search=page.getByRole('searchbox',{name:'搜索资源名称',exact:true});
      await search.fill('尚未提交的搜索草稿');
      await press(page,page.getByRole('button',{name:'筛选创作资源',exact:true}));
      const sheet=page.getByRole('dialog',{name:'筛选创作资源',exact:true});
      await choose(page,'资源类型','世界底稿');
      await expect.poll(async()=> (await app.traffic()).some(row=>row.path==='/api/studio/resources'&&row.query?.kind==='world')).toBe(true);
      await app.checkpoint('studio-filter-sheet');
      await press(page,sheet.getByRole('button',{name:'查看资源',exact:true}));
      await expect(search).toHaveValue('尚未提交的搜索草稿');
      await press(page,page.getByRole('button',{name:'筛选创作资源',exact:true}));
      await expect(sheet.getByRole('combobox',{name:'资源类型',exact:true})).toContainText('世界底稿');
      await press(page,sheet.getByRole('button',{name:'重置',exact:true}));
      await expect(sheet.getByRole('combobox',{name:'资源类型',exact:true})).toContainText('全部类型');
      await press(page,sheet.getByRole('button',{name:'查看资源',exact:true}));
      await expect(search).toHaveValue('尚未提交的搜索草稿');
      expect((await app.traffic()).filter(row=>row.path==='/api/studio/resources').some(row=>row.query?.q==='尚未提交的搜索草稿')).toBe(false);
      await search.fill('晨雾');await press(page,page.getByRole('button',{name:'查询',exact:true}));
      await expect(page.locator('.r-resource-card')).toHaveCount(1);
    }else await expect(page.locator('.r-studio-intro')).toBeVisible();
    await app.checkpoint('studio-directory');
    const first=page.locator('.r-resource-card').first(),menu=first.getByRole('button',{name:/的操作$/});
    await press(page,menu);await expect(page.getByRole('menuitem',{name:'编辑资源',exact:true})).toBeVisible();
    await page.keyboard.press('Escape');await expect(menu).toBeFocused();
    await press(page,first.getByRole('button',{name:'查看与编辑',exact:false}));
    await expect(page.getByLabel('资源名称',{exact:true})).toBeVisible();
    expect((await app.traffic()).filter(row=>row.path==='/api/studio/resources'&&row.method!=='GET')).toHaveLength(0);
  });

  test('pending tab promotes the real source panels without duplicating readers and survives a return', async ({page,app}) => {
    await app.open('/inbox');
    const pendingTab=page.getByRole('tab',{name:/^待处理/});
    await expect(pendingTab).toBeVisible();await expect(pendingTab).toBeInViewport();
    const initialReads=(await app.traffic()).filter(row=>row.path==='/api/pending').length;
    await press(page,pendingTab);await expect(pendingTab).toHaveAttribute('aria-selected','true');
    await expect(page.locator('.replica-notice-panel')).toHaveCount(0);
    await expect(page.getByRole('heading',{name:'需要你决定',exact:true})).toBeVisible();
    await expect(page.locator('.replica-inbox-aside')).toHaveCount(1);
    expect((await app.traffic()).filter(row=>row.path==='/api/pending')).toHaveLength(initialReads);
    await app.checkpoint('inbox-pending-panel');
    await press(page,page.getByRole('tab',{name:/^全部通知/}));
    await expect(page.locator('.replica-notice-panel')).toBeVisible();
    expect((await app.traffic()).filter(row=>row.path==='/api/pending')).toHaveLength(initialReads);
    await press(page,pendingTab);
    await app.open('/c/'+fid+'/chat');await app.open('/inbox');
    await expect(page.getByRole('tab',{name:/^待处理/})).toHaveAttribute('aria-selected','true');
    await expect(page.locator('.replica-notice-panel')).toHaveCount(0);
  });

  test('phone media thumbnails are square while the detail keeps the original fit and focus', async ({page,app}) => {
    await app.open('/c/'+fid+'/media');
    const phone=page.viewportSize()!.width<640,buttons=page.locator('.r-media-image-button');
    await expect(buttons.first()).toBeVisible();
    const boxes=await buttons.evaluateAll(nodes=>nodes.map(node=>node.getBoundingClientRect().toJSON()));
    if(phone)for(const box of boxes)expect(Math.abs(box.width-box.height)).toBeLessThanOrEqual(1);
    else expect(boxes[0].height).toBeCloseTo(page.viewportSize()!.width>1200?215:185,0);
    await app.checkpoint('media-directory-ratio');
    const imageButton=buttons.filter({has:page.locator('img')}).first();
    await press(page,imageButton);
    const detail=page.getByRole('dialog').last(),image=detail.locator('img.r-media-detail-art');
    await expect(image).toBeVisible();
    await expect.poll(()=>image.evaluate(node=>(node as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
    expect(await image.evaluate(node=>getComputedStyle(node).objectFit)).toBe('contain');
    const original=page.viewportSize()!;
    if(phone)await page.setViewportSize({width:768,height:1024});
    await press(page,detail.getByRole('button',{name:'关闭',exact:true}));
    await expect(imageButton).toBeFocused();
    if(phone)await page.setViewportSize(original);
  });

  test('wardrobe archive failures remain visible in the filter and retry the same read', async ({page,app}) => {
    let fail=true;
    await page.route('**/api/fluctlights/'+fid+'/inventory?*',async route=>{
      if(new URL(route.request().url()).searchParams.get('state')==='archived'&&fail){fail=false;await route.fulfill({status:503,json:{code:'service_unavailable',message:'归档目录暂不可读'}});return;}
      await route.continue();
    });
    await app.open('/c/'+fid+'/life/wardrobe');
    const phone=page.viewportSize()!.width<640;
    if(phone)await press(page,page.getByRole('button',{name:'筛选衣柜',exact:true}));
    const frame=phone?page.getByRole('dialog',{name:'筛选衣柜',exact:true}):page;
    await press(page,frame.getByRole('checkbox',{name:phone?'查看已归档衣物':'已归档',exact:true}));
    const retry=frame.getByRole('button',{name:'重新读取归档衣服',exact:true});
    await expect(retry).toBeVisible();await app.checkpoint('wardrobe-filter-read-failure');
    await press(page,retry);await expect(retry).toHaveCount(0);
    await expect(frame.getByRole('checkbox',{name:phone?'查看已归档衣物':'已归档',exact:true})).toBeChecked();
  });

  test('studio filter exposes a failed query and recovers without losing the chosen type', async ({page,app}) => {
    let fail=true;
    await page.route('**/api/studio/resources?*',async route=>{
      if(new URL(route.request().url()).searchParams.get('kind')==='world'&&fail){fail=false;await route.fulfill({status:503,json:{code:'service_unavailable',message:'资源目录暂不可读'}});return;}
      await route.continue();
    });
    await app.open('/studio');const phone=page.viewportSize()!.width<640;
    if(phone)await press(page,page.getByRole('button',{name:'筛选创作资源',exact:true}));
    const frame=phone?page.getByRole('dialog',{name:'筛选创作资源',exact:true}):page;
    await choose(page,'资源类型','世界底稿');
    const retry=frame.getByRole('button',{name:'重新读取资源',exact:true});
    await expect(retry).toBeVisible();await app.checkpoint('studio-filter-read-failure');
    await press(page,retry);await expect(retry).toHaveCount(0);
    await expect(frame.getByRole('combobox',{name:'资源类型',exact:true})).toContainText('世界底稿');
  });

  test('feed search validation is visible beside the retained input without submitting a query', async ({page,app}) => {
    await app.open('/feed');const phone=page.viewportSize()!.width<640;
    if(phone)await press(page,page.getByRole('button',{name:'筛选动态',exact:true}));
    const frame=phone?page.getByRole('dialog',{name:'筛选动态',exact:true}):page;
    const reads=(await app.traffic()).filter(row=>row.path==='/api/moment-feed').length;
    const text='长'.repeat(201),input=frame.getByRole('searchbox',{name:'寻找一个片刻',exact:true});
    await input.fill(text);await press(page,frame.getByRole('button',{name:'搜索动态',exact:true}));
    await expect(frame.getByText('搜索最多200个字符。',{exact:true})).toBeVisible();
    await expect(input).toHaveValue(text);
    expect((await app.traffic()).filter(row=>row.path==='/api/moment-feed')).toHaveLength(reads);
    await app.checkpoint('feed-search-validation');
  });
});

test('library filter touch plane adapts to coarse pointers and widths below 640px',{tag:'@mobile'},async({page,app},info)=>{
 await app.open('/library');
 const target=page.locator('.tag-filter').getByRole('button',{name:'全部',exact:true});
 for(const width of [390,639,640,680,700]){
  await page.setViewportSize({width,height:844});await target.scrollIntoViewIfNeeded();
  await expect.poll(()=>target.evaluate(el=>{
   const rect=el.getBoundingClientRect(),pseudo=getComputedStyle(el,'::after');
   const coarse=window.matchMedia('(pointer: coarse)').matches;
   return {extends:document.elementFromPoint(rect.left+rect.width/2,rect.top-4)===el,
    hit44:pseudo.content==='""'&&parseFloat(pseudo.height)>=44&&parseFloat(pseudo.width)>=44,
    expected:coarse||window.innerWidth<640};
  })).toEqual({extends:expect.any(Boolean),hit44:expect.any(Boolean),expected:expect.any(Boolean)});
  const res=await target.evaluate(el=>{
   const rect=el.getBoundingClientRect(),pseudo=getComputedStyle(el,'::after');
   const expected=window.matchMedia('(pointer: coarse)').matches||window.innerWidth<640;
   return {extends:document.elementFromPoint(rect.left+rect.width/2,rect.top-4)===el,
    hit44:pseudo.content==='""'&&parseFloat(pseudo.height)>=44&&parseFloat(pseudo.width)>=44,expected};
  });
  expect(res.extends).toBe(res.expected);
  expect(res.hit44).toBe(res.expected);
  if(width===390||width===680)await page.screenshot({path:info.outputPath('filter-hit-area-'+width+'.png'),animations:'disabled'});
 }
});
