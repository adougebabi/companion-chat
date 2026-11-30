import { expect, test } from '@playwright/test';
import { expectNoLayoutDefects } from './support/layout';

// 通知与待处理 (#/inbox) — the only in-app route that renders BrowsePage — with
// /api/notifications, /api/pending and read-all answered at the fetch boundary by
// the scenario preview mode (VITE_API_SCENARIOS=1, src/v3/scenarios), in the
// shapes of Core's notification_center.go and pending_center.go.
const SCENARIO_ORIGIN = `http://127.0.0.1:${Number(process.env.UI_SCENARIO_PORT || 5198)}`;

test.describe('inbox: notifications and pending (scenario preview)', { tag: ['@inbox'] }, () => {
  test('shows the linked reply and the failed task, marks all read once, opens the original task', async ({ page }) => {
    await page.goto(`${SCENARIO_ORIGIN}/?scenario=inbox`);
    await expect(page.locator('[data-api-scenarios]')).toBeVisible({ timeout: 30_000 });
    const main = page.getByRole('main');
    await expect(main.getByRole('heading', { name: '林夏 · 新回复' })).toBeVisible({ timeout: 20_000 });
    // The preview is the exact linked message, read through the conversation API.
    await expect(main).toContainText('今天的画画完了，傍晚的海很好看，回头给你看。');
    await expect(main.getByRole('tab', { name: '未读 1' })).toBeVisible();
    const failedRow=main.locator('[data-pending-kind="failed_task"] [data-ui-record-item]').filter({hasText:'独立目标规划'});
    const failed = failedRow.getByRole('link', { name: /独立目标规划/ });
    await expect(failedRow).toContainText('执行失败');
    await expectNoLayoutDefects(page, main, { minTarget: 0 });

    await main.getByRole('button', { name: '全部标为已读' }).click();
    await expect(main.getByRole('tab', { name: '未读 0' })).toBeVisible();
    await expect(main.getByRole('button', { name: '标为已读', exact: true })).toHaveCount(0);
    // Marking read does not resolve the pending item.
    await expect(failed).toBeVisible();

    await failed.click();
    const dialog = page.getByRole('dialog').last();
    await expect(dialog.locator('.replica-task-overview')).toContainText('需要处理', { timeout: 20_000 });
  });
});

test('actual inbox toolbar preserves desktop alignment and phone touch targets', {tag:'@inbox'}, async({page})=>{
 await page.goto(`${SCENARIO_ORIGIN}/?scenario=inbox`);
 const toolbar=page.locator('.replica-inbox-toolbar');
 const select=toolbar.getByRole('combobox'),tabs=toolbar.getByRole('tablist'),refresh=toolbar.getByRole('button',{name:'重新读取通知'});
 await expect(refresh).toBeVisible();
 const boxes=await Promise.all([select,tabs,refresh].map(node=>node.boundingBox()));
 const phone=page.viewportSize()!.width<640;
 for(const [index,box] of boxes.entries()){expect(box).not.toBeNull();expect(box!.height).toBeGreaterThanOrEqual(phone||index===1?40:36);if(!phone&&index!==1)expect(box!.height).toBe(36);}
 const centers=boxes.map(box=>box!.y+box!.height/2);
 if(phone){expect(boxes[1]!.y+boxes[1]!.height).toBeLessThanOrEqual(boxes[0]!.y);expect(Math.abs(centers[0]-centers[2])).toBeLessThanOrEqual(1);}
 else expect(Math.max(...centers)-Math.min(...centers)).toBeLessThanOrEqual(1);
 await expectNoLayoutDefects(page,toolbar,{minTarget:phone?40:0});
 if(phone){
  for(const width of [360,430]){
   await page.setViewportSize({width,height:844});
   await expect.poll(async()=>Math.round((await toolbar.boundingBox())!.width)).toBe(width-36);
   await expectNoLayoutDefects(page,toolbar,{minTarget:40});
  }
 }
 await select.click();
 await page.getByRole('option',{name:'林夏',exact:true}).click();
 await expect(select).toHaveText('林夏');
 await refresh.click();
 await expect(select).toHaveText('林夏');
});
