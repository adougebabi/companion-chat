import {expect,test,type Page} from '@playwright/test';
import {expectNoLayoutDefects} from './support/layout';
const origin=`http://127.0.0.1:${Number(process.env.UI_SCENARIO_PORT||5198)}`;
async function openChat(page:Page){
 await page.addInitScript(()=>sessionStorage.setItem('fluctlight:developer-details:scenario-owner','true'));
 await page.goto(origin+'/?scenario=chat-turn-details');
 await expect(page.getByText('去了，人不多，下次一起去。')).toBeVisible({timeout:20000});
}
test.describe('chat technical entries are centralized',{tag:['@chat-turn']},()=>{
 test('successful messages have no per-message technical controls even with developer details enabled',async({page})=>{
  await openChat(page);await expect(page.locator('[data-turn-details-trigger]')).toHaveCount(0);
  await expect(page.getByRole('button',{name:'本轮详情',exact:true})).toHaveCount(0);
  await expect(page.locator('.companion-message a[download]')).toHaveCount(0);
 });
 test('failed response keeps its original retry and one shell entry returns to source',async({page})=>{
  await openChat(page);const source=page.url(),feedback=page.locator('[data-feedback-kind="error"]').filter({hasText:'暂时没能回应'});
  await expect(feedback.getByRole('button',{name:'重试原回应'})).toBeVisible();
  await expect(feedback.getByRole('button',{name:'本轮详情'})).toHaveCount(0);
  const entry=page.locator('[data-technical-entry="global-workspace"]');await expect(entry).toHaveCount(1);
  await expectNoLayoutDefects(page,entry,{minTarget:40});await entry.click();
  await expect(page).toHaveURL(/#\/diag\/recovery/);
  await expect(page.getByRole('link',{name:'下载当前记录',exact:true})).toHaveCount(1);
  await page.getByRole('tab',{name:'原始 JSON',exact:true}).click();
  await expect(page.getByLabel('当前记录原始 JSON',{exact:true})).toContainText('turn-failed');
  await page.getByRole('link',{name:'返回来源页面',exact:true}).click();await expect(page).toHaveURL(source);
  await expect(feedback.getByRole('button',{name:'重试原回应'})).toBeVisible();
 });
});
