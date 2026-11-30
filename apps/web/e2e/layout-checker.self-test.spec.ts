import { expect, test } from '@playwright/test';
import { findLayoutDefects } from './support/layout';

// The gate must FAIL on known-bad layouts. If any of these stop reporting a
// defect, the checker has lost its teeth and the UI gate must not be trusted.

test('detects clipped controls, page overflow and spilled button text', { tag: '@gate' }, async ({ page }) => {
  await page.setContent(`<!doctype html><meta name=viewport content="width=device-width">
    <body style="margin:0">
      <section id=box style="width:200px;overflow:hidden;display:flex;gap:8px">
        <button style="flex:none;width:120px">一</button><button style="flex:none;width:120px">被裁切</button>
      </section>
      <div style="width:calc(100vw + 40px);height:4px"></div>
      <section id=fixed style="width:120px"><button style="height:24px;width:100px;white-space:normal">很长很长很长很长很长的按钮文字</button></section>
    </body>`);
  const clipped = await findLayoutDefects(page, page.locator('#box'));
  expect(clipped.map(d => d.kind)).toContain('control-clipped');
  expect(clipped.map(d => d.kind)).toContain('page-overflow');
  const spilled = await findLayoutDefects(page, page.locator('#fixed'));
  expect(spilled.map(d => d.kind)).toContain('content-overflow');
});

test('fixed-height controls still fail against a real long promise summary', { tag: ['@gate', '@schedule'] }, async ({ page }) => {
  test.skip(page.viewportSize()!.width >= 640, 'the regression is phone-only');
  await page.clock.setFixedTime(new Date('2026-11-16T10:30:00+08:00'));
  await page.goto('/ui-lab/?fixture=gallery&component=promises&state=long');
  const sheet = page.locator('[data-gallery-target]');
  await expect(sheet).toBeVisible();
  const control=sheet.getByRole('button',{name:'查看约定',exact:true}).first(),title=await sheet.locator('.ui-record-item__title').first().innerText();
  await expect(control).toBeVisible();
  // Inject the same failure mode into a retained real control; the checker
  // must catch the spilled multi-line label instead of accepting 36px.
  await control.evaluate((el,text)=>{el.textContent=text;(el as HTMLElement).style.cssText+=';height:36px!important;min-height:36px!important;max-height:36px!important;width:160px!important;white-space:normal!important;overflow:visible!important';},title);
  await page.waitForTimeout(300);
  const defects = await findLayoutDefects(page, sheet, { minTarget: 40 });
  expect(defects.length, JSON.stringify(defects, null, 1)).toBeGreaterThan(0);
  expect(defects.map(d => d.kind)).toContain('content-overflow');
});

test('clipped preview text is not mistaken for painted overflow', {tag:'@gate'}, async({page})=>{
  await page.setContent(`<section id="box"><button style="width:160px;height:70px"><span style="display:block;width:120px;height:24px;overflow:hidden;white-space:normal;line-height:24px">很长很长的列表摘要，完整正文在详情中阅读，裁切部分没有绘制到按钮外面。</span></button></section>`);
  expect((await findLayoutDefects(page,page.locator('#box'))).filter(d=>d.kind==='content-overflow')).toEqual([]);
  await page.locator('span').evaluate(el=>(el as HTMLElement).style.overflow='visible');
  expect((await findLayoutDefects(page,page.locator('#box'))).map(d=>d.kind)).toContain('content-overflow');
});
