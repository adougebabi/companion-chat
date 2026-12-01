import {test,expect,press,fid} from './support/journey';
import {expectNoLayoutDefects} from './support/layout';

test.describe('profile draft close and diagnostic recovery',{tag:['@profile-draft-recovery']},()=>{
 for(const outcome of ['conflict','unknown'] as const)for(const close of ['cancel','escape','x'] as const)test(outcome+' closes with '+close+' and keeps current input through diagnostics',async({page,app})=>{
  let once=false;await page.route(/\/foundation-revisions$/,route=>{if(route.request().method()!=='POST'||once)return route.continue();once=true;return route.fulfill({status:outcome==='conflict'?409:503,json:{code:outcome==='conflict'?'revision_conflict':'fixture_unknown',message:'原提交暂未确认，保留当前输入'}});});
  await app.open('/c/'+fid+'/profile');await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));
  const editor=page.getByRole('dialog',{name:/^编辑.*的资料$/});await editor.getByLabel('名字',{exact:true}).fill('第一次提交的输入');await press(page,editor.getByRole('button',{name:'保存资料',exact:true}));await expect.poll(()=>once).toBe(true);
  const name='失败后继续输入-'+outcome+'-'+close;await editor.getByLabel('名字',{exact:true}).fill(name);
  const original=await page.evaluate(()=>{const key=Object.keys(sessionStorage).find(key=>key.includes('approved-command:')&&key.includes('profile:'));return key?{key,value:sessionStorage.getItem(key)}:null;});expect(original).not.toBeNull();
  if(close==='cancel')await press(page,editor.getByRole('button',{name:'取消',exact:true}));else if(close==='escape')await page.keyboard.press('Escape');else await press(page,editor.locator('[data-slot="dialog-close"]'));
  const confirmation=page.getByRole('alertdialog',{name:'放下这次修改？',exact:true});await expect(confirmation.getByRole('button',{name:'保留草稿并关闭',exact:true})).toBeEnabled();await expectNoLayoutDefects(page,confirmation,{minTarget:page.viewportSize()!.width<640?40:0});
  await press(page,confirmation.getByRole('button',{name:'保留草稿并关闭',exact:true}));await expect(editor).toHaveCount(0);await expect(confirmation).toHaveCount(0);
  await press(page,page.locator('[data-technical-entry="global-workspace"]'));await expect(page).toHaveURL(/#\/diag\/recovery/);
  await press(page,page.getByRole('link',{name:'返回来源页面',exact:true}));await expect(page).toHaveURL(app.origin+'/#/c/'+fid+'/profile');await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));
  await expect(editor.getByLabel('名字',{exact:true})).toHaveValue(name);expect(await page.evaluate(key=>sessionStorage.getItem(key),original!.key)).toBe(original!.value);await expect(editor).toContainText('已恢复未保存的编辑');
  await app.checkpoint('profile-draft-restored-'+outcome+'-'+close);
 });
 test('a local draft write failure keeps both dialogs and input, then allows retry',async({page,app})=>{
  await app.open('/c/'+fid+'/profile');await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));const editor=page.getByRole('dialog',{name:/^编辑.*的资料$/});await editor.getByLabel('名字',{exact:true}).fill('本机失败也保留的输入');await press(page,editor.getByRole('button',{name:'取消',exact:true}));
  await page.evaluate(()=>{const original=Storage.prototype.setItem;let fail=true;Storage.prototype.setItem=function(key,value){if(fail&&key.endsWith(':edit-draft')){fail=false;throw new DOMException('quota exceeded','QuotaExceededError');}return original.call(this,key,value);};});
  const confirmation=page.getByRole('alertdialog',{name:'放下这次修改？',exact:true});await press(page,confirmation.getByRole('button',{name:'保留草稿并关闭',exact:true}));await expect(confirmation.getByRole('alert')).toContainText('草稿保存未成功');const retainedEditor=page.getByRole('dialog',{name:/^编辑.*的资料$/,includeHidden:true});await expect(retainedEditor).toBeVisible();await expect(retainedEditor.locator('[aria-label="名字"]')).toHaveValue('本机失败也保留的输入');await expectNoLayoutDefects(page,confirmation,{minTarget:page.viewportSize()!.width<640?40:0});
  await press(page,confirmation.getByRole('button',{name:'保留草稿并关闭',exact:true}));await expect(editor).toHaveCount(0);await press(page,page.getByRole('button',{name:'编辑资料',exact:true}));await expect(editor.getByLabel('名字',{exact:true})).toHaveValue('本机失败也保留的输入');
 });
});
