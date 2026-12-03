import {test,expect,press,fid} from './support/journey';

test('system chrome and reading timezones use Chinese labels',{tag:['@journeys']},async({page,app})=>{
 if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
 await app.open('/library');
 await expect(page.locator('.workspace-page')).not.toContainText(/YOUR LITTLE WORLD|A LITTLE WORLD, A MEANINGFUL CONNECTION|CONTINUE YOUR STORY/);
 await expect(page.locator('.library-resume > small')).toHaveText('继续你们的故事');
 await expect(page.locator('.mobile-library-resume small')).toHaveText('继续你们的故事');
 if(page.viewportSize()!.width<640)await expect(page.locator('.mobile-library-resume small')).toBeVisible();
 else if(page.viewportSize()!.width>=1024)await expect(page.locator('.library-resume > small')).toBeVisible();
 await app.checkpoint('localized-library-reading');
 await app.open('/c/'+fid+'/profile');
 await expect(page.locator('.workspace-page')).toContainText('北京时间');
 await expect(page.locator('.workspace-page')).not.toContainText(/Asia\/Shanghai|A PERSON, NOT JUST A PROFILE/);
 await app.open('/c/'+fid+'/life/schedule');
 await expect(page.locator('.workspace-page')).not.toContainText('Asia/Shanghai');
 await app.checkpoint('localized-schedule-reading');
});

test('foreign reflection has a factual Chinese overview and an explicit original disclosure',{tag:['@journeys']},async({page,app})=>{
 const original='A single event log was received indicating a quiet conversation.';
 await page.route(url=>url.pathname==='/api/fluctlights/'+fid+'/reflections'||new RegExp('/api/fluctlights/'+fid+'/reflections/[^/]+$').test(url.pathname),async route=>{
  const response=await route.fetch(),value=await response.json();
  const rewrite=(row:any)=>({...row,summary:original,body:original});
  await route.fulfill({response,json:Array.isArray(value.items)?{...value,items:value.items.map(rewrite)}:rewrite(value)});
 });
 await app.open('/c/'+fid+'/growth/reflection/'+fid+'-reflection-one');
 await expect(page.getByText(/这次反思未产生新的调整/)).toBeVisible();
 await expect(page.getByText(original,{exact:true})).toHaveCount(0);
 await press(page,page.getByRole('button',{name:'查看反思原文（非中文）',exact:true}));
 await expect(page.getByText(original,{exact:true})).toBeVisible();
 await app.checkpoint('foreign-reflection-original');
});
