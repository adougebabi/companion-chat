import {openOperationRecords} from './support/operation-records';
import {test,expect,press,fid} from './support/journey';
import {expectNoLayoutDefects} from './support/layout';

test.describe('profile draft close and diagnostic recovery',{tag:['@profile-draft-recovery']},()=>{
 for(const outcome of ['conflict','unknown'] as const)for(const close of ['cancel','escape','x'] as const)test(outcome+' closes with '+close+' and keeps current input through diagnostics',async({page,app})=>{
  let once=false;await page.route(/\/foundation-revisions$/,route=>{if(route.request().method()!=='POST'||once)return route.continue();once=true;return route.fulfill({status:outcome==='conflict'?409:503,json:{code:outcome==='conflict'?'revision_conflict':'fixture_unknown',message:'原提交暂未确认，保留当前输入'}});});
  await app.open('/c/'+fid+'/profile');await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));
  const editor=page.getByRole('dialog',{name:/^编辑.*的资料$/});await editor.getByLabel('名字',{exact:true}).fill('第一次提交的输入');await press(page,editor.getByRole('button',{name:'保存资料',exact:true}));await expect.poll(()=>once).toBe(true);
  const feedback=editor.locator('[data-feedback-kind]').filter({hasText:outcome==='conflict'?'版本':'提交结果尚未确认'});
  await expect(feedback).toHaveCount(1);
  await expect(feedback).toBeInViewport();
  const name='失败后继续输入-'+outcome+'-'+close;await editor.getByLabel('名字',{exact:true}).fill(name);
  if(outcome==='unknown'){
    await press(page,editor.getByRole('button',{name:'保存资料',exact:true}));
    await expect(editor).toContainText('本次没有发送新请求');
  }
  await press(page,editor.getByRole('tab',{name:'生活设定',exact:true}));
  const readOriginal=()=>page.evaluate(()=>{const key=Object.keys(sessionStorage).find(key=>key.includes('approved-command:')&&key.includes('profile:'));return key?{key,value:sessionStorage.getItem(key)}:null;});
  if(outcome==='conflict')await expect.poll(async()=>{
    const saved=await readOriginal();return saved?.value&&JSON.parse(saved.value).rejection;
  }).toEqual({status:409,code:'revision_conflict'});
  const original=await readOriginal();expect(original).not.toBeNull();
  if(close==='cancel')await press(page,editor.getByRole('button',{name:'取消',exact:true}));else if(close==='escape')await page.keyboard.press('Escape');else await press(page,editor.locator('[data-slot="dialog-close"]'));
  const confirmation=page.getByRole('alertdialog',{name:'放下这次修改？',exact:true});await expect(confirmation.getByRole('button',{name:'保留草稿并关闭',exact:true})).toBeEnabled();await expectNoLayoutDefects(page,confirmation,{minTarget:page.viewportSize()!.width<640?40:0});
  await press(page,confirmation.getByRole('button',{name:'保留草稿并关闭',exact:true}));await expect(editor).toHaveCount(0);await expect(confirmation).toHaveCount(0);
  await openOperationRecords(page,/^角色详情：待核对/);await expect(page).toHaveURL(/#\/diag\/recovery/);
  await press(page,page.getByRole('link',{name:'返回这项操作',exact:true}));await expect(page).toHaveURL(app.origin+'/#/c/'+fid+'/profile');await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));
  await expect(editor.getByRole('tab',{name:'生活设定',exact:true})).toHaveAttribute('aria-selected','true');
  await press(page,editor.getByRole('tab',{name:'基本资料',exact:true}));
  await expect(editor.getByLabel('名字',{exact:true})).toHaveValue(name);expect(await page.evaluate(key=>sessionStorage.getItem(key),original!.key)).toBe(original!.value);await expect(editor).toContainText('已恢复未保存的编辑');
  await app.checkpoint('profile-draft-restored-'+outcome+'-'+close);
 });
 for (const stage of ['proposal', 'acceptance'] as const) for (const close of ['cancel', 'escape', 'x'] as const) {
  test('hung '+stage+' times out and recovers through '+close+' without discarding the original command', async ({page, app}) => {
   test.setTimeout(45000);
   let release!: () => void, entered = false;
   const gate = new Promise<void>(resolve => { release = resolve; });
   await page.route(/\/foundation-revisions(?:\/[^/]+\/accept)?$/, async route => {
    const matches = stage === 'proposal' ? route.request().url().endsWith('/foundation-revisions') : route.request().url().endsWith('/accept');
    if (route.request().method() !== 'POST' || !matches || entered) return route.continue();
    entered = true;
    await gate;
    await route.abort().catch(() => {});
   });
   try {
    await app.open('/c/'+fid+'/profile');
    await press(page, page.getByRole('button', {name: '编辑资料', exact: true}));
    const editor = page.getByRole('dialog', {name: /^编辑.*的资料$/});
    await editor.getByLabel('名字', {exact: true}).fill('挂起的原提交');
    await press(page, editor.getByRole('button', {name: '保存资料', exact: true}));
    await expect.poll(() => entered).toBe(true);
    const cancel = editor.getByRole('button', {name: '取消', exact: true});
    await expect(cancel).toBeDisabled();
    const original = await page.evaluate(() => {
     const key = Object.keys(sessionStorage).find(key => key.includes('approved-command:') && key.includes('profile:'));
     return key ? {key, value: sessionStorage.getItem(key)} : null;
    });
    expect(original).not.toBeNull();
    // Use the real production deadline: the HTTP request never returns here.
    await expect(cancel).toBeEnabled({timeout: 20000});
    await expect(editor).toContainText('提交等待超时，结果尚未确认');
    const name = '超时后保留的草稿-'+stage+'-'+close;
    await editor.getByLabel('名字', {exact: true}).fill(name);
    if (close === 'cancel') await press(page, cancel);
    else if (close === 'escape') await page.keyboard.press('Escape');
    else await press(page, editor.locator('[data-slot="dialog-close"]'));
    const confirmation = page.getByRole('alertdialog', {name: '放下这次修改？', exact: true});
    await expectNoLayoutDefects(page, confirmation, {minTarget: page.viewportSize()!.width < 640 ? 40 : 0});
    await press(page, confirmation.getByRole('button', {name: '保留草稿并关闭', exact: true}));
    await expect(editor).toHaveCount(0);
    await openOperationRecords(page,/^角色详情：待核对/);
    await expect(page).toHaveURL(/#\/diag\/recovery/);
    await expect(page.locator('main')).toContainText('本机等待回执超时');
    await expect(page.getByText('POST',{exact:true}).first()).toBeVisible();
    await expect(page.getByText(/\/foundation-revisions/).first()).toBeVisible();
    await press(page, page.getByRole('link', {name: '返回这项操作', exact: true}));
    await press(page, page.getByRole('button', {name: '编辑资料', exact: true}));
    await expect(editor.getByLabel('名字', {exact: true})).toHaveValue(name);
    expect(await page.evaluate(key => sessionStorage.getItem(key), original!.key)).toBe(original!.value);
    const requests = await app.traffic();
    expect(requests.filter(row => row.method === 'POST' && /\/foundation-revisions(?:\/[^/]+\/accept)?$/.test(row.path))).toHaveLength(stage === 'proposal' ? 0 : 1);
    await app.checkpoint('profile-hung-'+stage+'-'+close);
   } finally { release(); }
  });
 }
 test('a local draft write failure keeps both dialogs and input, then allows retry',async({page,app})=>{
  await app.open('/c/'+fid+'/profile');await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));const editor=page.getByRole('dialog',{name:/^编辑.*的资料$/});await editor.getByLabel('名字',{exact:true}).fill('本机失败也保留的输入');await press(page,editor.getByRole('button',{name:'取消',exact:true}));
  await page.evaluate(()=>{const original=Storage.prototype.setItem;let fail=true;Storage.prototype.setItem=function(key,value){if(fail&&key.endsWith(':edit-draft')){fail=false;throw new DOMException('quota exceeded','QuotaExceededError');}return original.call(this,key,value);};});
  const confirmation=page.getByRole('alertdialog',{name:'放下这次修改？',exact:true});await press(page,confirmation.getByRole('button',{name:'保留草稿并关闭',exact:true}));await expect(confirmation.getByRole('alert')).toContainText('草稿保存未成功');const retainedEditor=page.getByRole('dialog',{name:/^编辑.*的资料$/,includeHidden:true});await expect(retainedEditor).toBeVisible();await expect(retainedEditor.locator('[aria-label="名字"]')).toHaveValue('本机失败也保留的输入');await expectNoLayoutDefects(page,confirmation,{minTarget:page.viewportSize()!.width<640?40:0});
  await press(page,confirmation.getByRole('button',{name:'保留草稿并关闭',exact:true}));await expect(editor).toHaveCount(0);await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));await expect(editor.getByLabel('名字',{exact:true})).toHaveValue('本机失败也保留的输入');
 });
});
