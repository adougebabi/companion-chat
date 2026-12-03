import {expect,test,type Locator,type Page} from '@playwright/test';

// Reach the control before starting the download-event window. Locator
// activation rechecks the element if its position changes before the tap.
export async function diagnosticDownload(page:Page,control:Locator){
 const activate=(trial=false)=>test.info().project.use.hasTouch?control.tap({trial}):control.click({trial});
 await activate(true);
 await expect(control).toBeInViewport();
 const [file]=await Promise.all([page.waitForEvent('download'),activate()]);
 return file;
}
