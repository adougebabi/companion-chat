import {test, expect, press, fid} from './support/journey';

test.describe('diary Demo reading layout', {tag:'@journeys'}, () => {
  test('heading, paper, direct reply, search and shared tab remain connected', async ({page,app}, info) => {
    await app.open('/c/'+fid+'/life/diary');
    if(page.viewportSize()!.width>=640)await expect(page.getByText('LIFE / LITTLE PAGES',{exact:true})).toBeVisible();
    await expect(page.getByText('那些没有说出口的日常，被认真地写在这里。',{exact:true})).toBeVisible();
    await expect(page.locator('.lp-diary-index button').first()).toContainText(page.viewportSize()!.width<640?'26':'10月26日 · 2026');
    await app.checkpoint('diary-reference-directory');
    if(page.viewportSize()!.width<640) await press(page,page.locator('.lp-diary-index button').first());
    const article=page.getByRole('article',{name:'日记正文',exact:true}), composer=article.locator('[data-layout="composer"]');
    await expect(composer.getByLabel('日记留言',{exact:true})).toBeVisible();
    await expect(composer.getByRole('button',{name:'留言',exact:true})).toBeDisabled();
    const input=composer.getByLabel('日记留言',{exact:true}),send=composer.getByRole('button',{name:'留言',exact:true});
    await press(page,input);
    const boxes=await Promise.all([input.boundingBox(),send.boundingBox()]);
    expect(Math.abs(boxes[0]!.y+boxes[0]!.height-boxes[1]!.y-boxes[1]!.height)).toBeLessThanOrEqual(2);
    expect(boxes[0]!.width).toBeGreaterThan(130);
    await input.fill('这段草稿在切换日记后仍保留');
    await app.checkpoint('diary-reference-reader');
    if(page.viewportSize()!.width<640) await press(page,page.getByRole('button',{name:'返回日记目录',exact:true}));
    await press(page,page.locator('.lp-diary-index button').nth(1));
    await expect(page.getByLabel('日记留言',{exact:true})).toHaveValue('');
    if(page.viewportSize()!.width<640) await press(page,page.getByRole('button',{name:'返回日记目录',exact:true}));
    await press(page,page.locator('.lp-diary-index button').first());
    await expect(page.getByLabel('日记留言',{exact:true})).toHaveValue('这段草稿在切换日记后仍保留');
    await press(page,page.getByRole('article',{name:'日记正文',exact:true}).getByRole('button',{name:'留言',exact:true}));
    await expect(page.getByLabel('日记留言',{exact:true})).toHaveValue('');
    await page.getByLabel('日记留言',{exact:true}).fill('还可以继续留下第二条回应');
    await press(page,page.getByRole('article',{name:'日记正文',exact:true}).getByRole('button',{name:'留言',exact:true}));
    await expect(page.getByLabel('日记留言',{exact:true})).toHaveValue('');
    const writes=(await app.traffic()).filter(row=>row.method==='POST'&&row.path.endsWith('/replies'));
    expect(writes.map(row=>row.body.text)).toEqual(['这段草稿在切换日记后仍保留','还可以继续留下第二条回应']);
    expect(writes[0].body.idempotencyKey).toBeTruthy();
    expect(writes[0].body.idempotencyKey).not.toBe(writes[1].body.idempotencyKey);
    if(page.viewportSize()!.width<640) await press(page,page.getByRole('button',{name:'返回日记目录',exact:true}));
    await page.getByLabel('搜索日记',{exact:true}).fill('2026-10-25');
    await expect(page.locator('.lp-diary-index button')).toHaveCount(1);
    await expect(page.locator('.lp-diary-index button')).toContainText('25');
    await page.getByLabel('搜索日记',{exact:true}).fill('不存在的日记片段');
    await expect(page.getByText(page.viewportSize()!.width<640?'没有找到这篇日记':'没有找到这段回忆。',{exact:true})).toBeVisible();
    await page.getByLabel('搜索日记',{exact:true}).fill('');
    await press(page,page.getByRole('tab',{name:'共同经历',exact:true}));
    await expect(page.getByText('一起分享一段正在读的故事',{exact:true})).toBeVisible();
    await expect(page.getByRole('button',{name:'查看原交流',exact:false})).toBeVisible();
    expect((await app.traffic()).some(row=>row.method==='GET'&&row.path.endsWith('/shared-experiences'))).toBe(true);
    await info.attach('diary-geometry',{body:JSON.stringify({input:boxes[0],submit:boxes[1]}),contentType:'application/json'});
  });

  test.describe('long directory', () => {
    test.use({journeyScenario:{DIARY:'long-directory'}});
    test('every date remains reachable and the directory scroll preserves the paper', async ({page,app}) => {
      await app.open('/c/'+fid+'/life/diary');
      const directory=page.locator('.lp-diary-index'),entries=directory.getByRole('button');
      await expect(entries).toHaveCount(42);
      if(page.viewportSize()!.width>=640) {
        const main=page.locator('.workspace-page'),before=await main.evaluate(el=>el.scrollTop),paper=page.locator('.lp-paper-body');
        const original=await paper.textContent(),box=(await directory.boundingBox())!;
        expect(box.width).toBeCloseTo(page.viewportSize()!.width>=1024?220:185,0);
        await page.mouse.move(box.x+box.width/2,box.y+Math.min(80,box.height/2));
        for(let i=0;i<5;i++)await page.mouse.wheel(0,1200);
        await expect.poll(()=>directory.evaluate(el=>el.scrollTop)).toBeGreaterThan(0);
        expect(await main.evaluate(el=>el.scrollTop)).toBe(before);
        await expect(paper).toHaveText(original!);
      }
      await press(page,entries.last());
      await expect(page.locator('.lp-paper-body')).toHaveText('目录末尾那一天。\n\n仍然可以从原记录读到完整正文。');
      await app.checkpoint('diary-last-date');
    });
  });
});
