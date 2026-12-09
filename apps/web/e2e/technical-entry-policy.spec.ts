import {diagnosticDownload} from './support/diagnostic-download';
import {readFile} from 'node:fs/promises';
import {test,expect,fid,press} from './support/journey';
import {expectNoLayoutDefects} from './support/layout';

test.describe('technical entry cleanup',{tag:['@technical-entry-policy','@task-diagnostics']},()=>{
 test('ordinary reading has no raw controls and developer preference cannot restore removed entries',async({page,app})=>{
  await page.addInitScript(()=>sessionStorage.setItem('fluctlight:developer-details:human-fixture-owner','true'));
  for(const path of ['/c/'+fid+'/profile','/feed','/inbox']){
   await app.open(path);await expect(page.locator('.workspace-page a[download]')).toHaveCount(0);
   await expect(page.getByRole('button',{name:/原始.*（诊断）|下载原始记录|查看技术详情/})).toHaveCount(0);
  }
 });
 test('one selected native record exports the exact server envelope and returns to its source',async({page,app})=>{
  const api='/api/diagnostic-records/model-runs/journey-model-0',source='/diag?view=calls';
  await app.open('/diag/record/model-runs/journey-model-0?returnTo='+encodeURIComponent('#'+source));
  const expected=await(await page.request.get(app.origin+api)).json();
  await expect(page.locator('[data-diagnostic-summary]')).toContainText('模型调用');
  const reading=page.getByRole('tabpanel',{name:'记录内容'});
  await expect(reading).not.toContainText(/model-runs|correlation_id|turn_id/);
  const download=page.getByRole('link',{name:'下载当前记录',exact:true});await expect(download).toHaveCount(1);
  await expect(page.getByRole('tab',{name:'记录内容',exact:true})).toHaveAttribute('data-state','active');
  await expectNoLayoutDefects(page,page.locator('.workspace-page'),{minTarget:page.viewportSize()!.width<640?40:0});
  const downloading=page.waitForEvent('download');await press(page,download);const file=await downloading;
  expect(file.suggestedFilename()).toBe('diagnostic-record.json');expect(JSON.parse(await readFile((await file.path())!,'utf8'))).toEqual(expected);
  await press(page,page.getByRole('link',{name:'返回来源页面',exact:true}));await expect(page).toHaveURL(app.origin+'/#'+source);
  expect((await app.traffic()).filter(row=>row.method!=='GET'&&row.path.startsWith('/api/diagnostic'))).toHaveLength(0);
 });
});

test('business lookup reads the explicit role and returns to its central lookup form',{tag:'@technical-entry-policy'},async({page,app})=>{
 const target='fluctlight-fixture-two',path='/api/fluctlights/'+target+'/detail';
 await app.open('/diag/lookup');
 await page.getByLabel('所属角色标识',{exact:true}).fill(target);
 const [read]=await Promise.all([
  page.waitForResponse(response=>response.request().method()==='GET'&&new URL(response.url()).pathname===path),
  press(page,page.getByRole('button',{name:'读取完整记录',exact:true})),
 ]);
 expect(read.ok()).toBe(true);
 await expect(page).toHaveURL(/#\/diag\/record\/business-character\/current/);
 expect(new URLSearchParams(new URL(page.url()).hash.split('?')[1]).get('fid')).toBe(target);
 const file=await diagnosticDownload(page,page.getByRole('link',{name:'下载当前记录',exact:true}));
 expect(JSON.parse(await readFile((await file.path())!,'utf8'))).toEqual(await read.json());
 await expect(page.getByRole('link',{name:'返回来源页面',exact:true})).toHaveAttribute('href','#/diag/lookup');
});

test('request diagnostic keeps the full original response envelope and safe reading summary',{tag:'@technical-entry-policy'},async({page,app})=>{
 const record={id:'selected-request-policy',fluctlight_id:'fluctlight-fixture-two',kind:'memory_suggestion',status:'failed',decided_by:'agent',created_at:'2026-12-01T00:00:00Z',payload:{reason:'保留本次输入'},result:{error_code:'owner_life_assessment_failed',status:'processed',target_type:'display_avatar',clothing_type:'lower_body',owner_switch_status:'assessment_required',usage_source:'not_reported_by_provider'},result_refs:['asset_media_intent_demo','inbox_demo','life_ctx_demo','human_demo','visual_identity_session_demo','turn:turn_demo'],tasks:[],future_extension:{constructor:'保留未知键',values:[false,0,null]}};
 await page.route('**/api/owner-requests/selected-request-policy',route=>route.fulfill({json:record}));
 await app.open('/diag/request/selected-request-policy?returnTo='+encodeURIComponent('#/inbox'));
 await expect(page.locator('[data-diagnostic-summary]')).toContainText('本次请求未能完成判断');
 const reading=page.getByRole('tabpanel',{name:'记录内容'});
 for(const label of ['决定者','角色代理','已处理','展示头像','下装','需要评估','模型服务未提供','保留本次输入','保留未知键','2026年12月1日']){
  await expect(reading).toContainText(label);
 }
 await expect(reading).not.toContainText(/decided.by|future.extension|display_avatar|assessment_required|not_reported_by_provider|lower_body|asset_media_intent_|inbox_demo|life_ctx_|human_demo|visual_identity_session_|turn:turn_|T00:00:00Z/);
 await press(page,page.getByRole('tab',{name:'原始 JSON',exact:true}));
 expect(JSON.parse(await page.getByLabel('当前记录原始 JSON',{exact:true}).innerText())).toEqual(record);
 if(page.viewportSize()!.width<640)await expect(page.locator('.mobile-app-identity')).toContainText('季川');
 const file=await diagnosticDownload(page,page.getByRole('link',{name:'下载当前记录',exact:true}));
 expect(JSON.parse(await readFile((await file.path())!,'utf8'))).toEqual(record);
 await press(page,page.getByRole('link',{name:'返回来源页面',exact:true}));await expect(page).toHaveURL(app.origin+'/#/inbox');
});

test('invalid diagnostic return targets describe the fallback',{tag:'@technical-entry-policy'},async({page,app})=>{
 await app.open('/diag/record/model-runs/journey-model-0?returnTo='+encodeURIComponent('https://elsewhere.invalid/'));
 await expect(page.getByRole('link',{name:'返回分区',exact:true})).toHaveAttribute('href','#/diag/model-runs');
});
