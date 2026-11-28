import {journey,test,expect,press} from './support/journey';
for(const mode of ['auth-login','auth-setup'])test.describe('account '+mode,()=>{
 test.use({journeyScenario:{MANAGEMENT:mode}});
 journey('account',async({page,app})=>{
  let readFailed=false;await page.route('**/auth/setup-status',async route=>{if(readFailed)return route.continue();readFailed=true;await route.fulfill({status:503,json:{message:'隔离账户状态暂未读到'}});});
  await app.open('/auth');await expect(page.getByRole('button',{name:'登录',exact:true})).toBeDisabled();await press(page,page.getByRole('button',{name:'重新读取',exact:true}));
  const submit=page.getByRole('button',{name:mode==='auth-setup'?'完成初始化':'登录',exact:true});await page.getByLabel('所有者密码',{exact:true}).fill('short');await press(page,submit);await expect(page.getByText('密码至少需要 12 个字符。',{exact:true})).toBeVisible();
  await page.getByLabel('所有者密码',{exact:true}).fill('fictional-journey-password');
  if(mode==='auth-setup'){
   await page.getByLabel('初始化令牌',{exact:true}).fill('short');await press(page,submit);await expect(page.getByText('请输入有效的初始化令牌。',{exact:true})).toBeVisible();await page.getByLabel('初始化令牌',{exact:true}).fill('fictional-setup-token-for-journeys');await page.getByLabel('再次输入密码',{exact:true}).fill('different-fictional-password');await press(page,submit);await expect(page.getByText('两次输入的密码不一致。',{exact:true})).toBeVisible();await page.getByLabel('再次输入密码',{exact:true}).fill('fictional-journey-password');
  }
  expect((await app.traffic()).filter(r=>r.method==='POST'&&['/auth/login','/auth/setup'].includes(r.path))).toHaveLength(0);
  let rejected=false;const path=mode==='auth-setup'?'/auth/setup':'/auth/login';await page.route('**'+path,async route=>{if(rejected)return route.continue();rejected=true;await route.fulfill({status:401,json:{message:'隔离样本：这次凭据未接受'}});});
  await press(page,submit);await expect(page.getByRole('alert')).toContainText('未被接受');await expect(page.getByLabel('所有者密码',{exact:true})).toHaveValue('fictional-journey-password');await press(page,submit);
  await expect(page.getByTestId('library-grid')).toBeVisible();expect((await(await page.request.get(app.origin+'/auth/session')).json()).authenticated).toBe(true);
  let logoutFailed=false;await page.route('**/auth/logout',async route=>{if(logoutFailed)return route.continue();logoutFailed=true;await route.fulfill({status:503,json:{message:'隔离退出请求未接受'}});});
  const mobile=page.viewportSize()!.width<640;
  async function logout(){
   if(mobile){const sheet=page.getByRole('dialog',{name:'探索你的世界',exact:true});if(!await sheet.isVisible())await press(page,page.getByRole('navigation',{name:'手机主导航',exact:true}).getByRole('button',{name:'打开全部功能',exact:true}));await press(page,sheet.getByRole('button',{name:'退出登录',exact:true}));}
   else{await press(page,page.getByRole('button',{name:'账户菜单',exact:true}));await press(page,page.getByRole('menuitem',{name:'退出登录',exact:true}));}
  }
  await logout();await expect(page.locator('.replica-auth-page')).toHaveCount(0);await expect(page.getByTestId('library-grid')).toBeVisible();expect((await(await page.request.get(app.origin+'/auth/session')).json()).authenticated).toBe(true);
  await logout();await expect(page.locator('.replica-auth-page')).toBeVisible();await expect(page.getByRole('button',{name:'登录',exact:true})).toBeEnabled();expect((await(await page.request.get(app.origin+'/auth/session')).json()).authenticated).toBe(false);
 });
});
