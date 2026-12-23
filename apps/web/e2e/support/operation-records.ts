import {expect,type Page} from '@playwright/test';
import {choose,press} from './journey';

// Navigate inside the running SPA, so its account-scoped diagnostic snapshots survive.
export async function openOperationRecords(page:Page,title?:RegExp,viaNavigation=false){
 await expect(page.locator('[data-technical-entry="global-workspace"],[data-technical-entry="diagnostics-recovery"]')).toHaveCount(0);
 const mobile=page.viewportSize()!.width<640;
 if(viaNavigation){
  if(mobile){
   await press(page,page.getByRole('navigation',{name:'手机主导航'}).getByRole('button',{name:'打开全部功能'}));
   await press(page,page.getByRole('dialog',{name:'探索你的世界'}).getByRole('button',{name:'管理中心',exact:true}));
   const directory=page.getByRole('button',{name:'全部设置',exact:true});
   if(await directory.isVisible())await press(page,directory);
  }else await press(page,page.getByTestId('nav-管理中心'));
 }else await page.evaluate(()=>{location.hash='/settings';});
 const nav=page.viewportSize()!.width<640?page.locator('.mobile-settings-directory'):page.getByTestId('config-section-nav');
 await press(page,nav.getByRole('button',{name:'诊断与任务',exact:true}));
 const entry=page.getByRole('link',{name:'操作排查记录',exact:true});
 await expect(entry).toHaveCount(1);
 await press(page,entry);
 await expect(page).toHaveURL(/#\/diag\/recovery/);
 if(title)await choose(page,'操作排查记录',title);
}
