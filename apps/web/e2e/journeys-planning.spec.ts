import {journey,test,expect,press,choose,fid,type JourneyApp} from './support/journey';
import type {Page} from '@playwright/test';
const root='/api/fluctlights/'+fid;
const goalSet=async(page:Page,app:JourneyApp)=>(await(await page.request.get(app.origin+root+'/goal-set')).json());
test.describe('goal planning normal',()=>{
 test.use({journeyScenario:{GOAL_PLANNING:'normal'}});
 journey('goal-policy',async({page,app})=>{
  await app.open('/c/'+fid+'/life/planning');await press(page,page.getByRole('checkbox',{name:'自动规划',exact:true}));await choose(page,'排序方式','手动排序');await page.getByLabel('活跃目标上限',{exact:true}).fill('3');
  await press(page,page.getByRole('button',{name:/完成街景练习/}));await press(page,page.getByRole('button',{name:'上移所选目标',exact:true}));await press(page,page.getByRole('checkbox',{name:'整理观察笔记',exact:true}));
  await press(page,page.getByRole('button',{name:/整理观察笔记/}));await press(page,page.getByRole('checkbox',{name:'完成街景练习',exact:true}));await expect(page.getByText('这项前置条件会形成循环，已保留原来的选择。',{exact:true})).toBeVisible();await expect(page.getByRole('checkbox',{name:'完成街景练习',exact:true})).not.toBeChecked();
  expect((await app.traffic()).filter(r=>r.method==='PUT'&&r.path.endsWith('/goal-set'))).toHaveLength(0);
  await page.getByLabel('修改原因',{exact:true}).fill('在完整旅程中核对规划策略、顺序与前置条件');await press(page,page.getByRole('button',{name:'保存策略',exact:true}));
  await expect.poll(async()=>(await goalSet(page,app)).revision).toBe(2);
  const saved=await goalSet(page,app);expect(saved).toMatchObject({auto_planning_enabled:false,ordering_mode:'manual',max_active_goals:3,extension:{keep:['opaque']}});expect(saved.goals.filter((row:any)=>row.status==='active').map((row:any)=>row.id)).toEqual(['active-two','active-one']);expect(saved.dependencies).toContainEqual({goal_id:'active-two',prerequisite_id:'active-one',satisfied:false,status:'active'});
  await page.reload();await expect(page.getByRole('checkbox',{name:'自动规划',exact:true})).not.toBeChecked();await expect(page.getByRole('combobox',{name:'排序方式',exact:true})).toContainText('手动排序');await expect(page.getByLabel('活跃目标上限',{exact:true})).toHaveValue('3');await expect(page.getByRole('button',{name:/^1\s*完成街景练习/})).toBeVisible();
 });
 journey('goal-planning',async({page,app})=>{
  await app.open('/c/'+fid+'/life/planning');await press(page,page.getByRole('button',{name:'立即规划',exact:true}));await expect(page.getByText('规划方式：可采纳并更新目标',{exact:true})).toBeVisible();await page.reload();
  await expect(page.getByText('保留当前目标',{exact:true})).toBeVisible();const history=await(await page.request.get(app.origin+root+'/goal-planning')).json();expect(history.at(-1).status).toBe('succeeded');expect((await app.traffic()).filter(r=>r.method==='POST'&&r.path.endsWith('/goal-planning'))).toHaveLength(1);
  const candidate=page.getByRole('link',{name:'尝试新的绘画材料',exact:true});const row=candidate.locator('xpath=ancestor::*[.//button[normalize-space()="采纳"]][1]');await press(page,row.getByRole('button',{name:'采纳',exact:true}));const adopt=page.getByRole('dialog',{name:'采纳候选目标',exact:true});await adopt.getByLabel('原因',{exact:true}).fill('愿意在现有生活中试一试');await press(page,adopt.getByRole('button',{name:'提交判断',exact:true}));await expect(adopt).toHaveCount(0);expect((await goalSet(page,app)).goals.find((row:any)=>row.id==='candidate-one').status).toBe('active');
  const rejected=page.getByRole('link',{name:'分享阅读感想',exact:true}).locator('xpath=ancestor::*[.//button[normalize-space()="拒绝"]][1]');await press(page,rejected.getByRole('button',{name:'拒绝',exact:true}));const reject=page.getByRole('dialog',{name:'拒绝候选目标',exact:true});await reject.getByLabel('原因',{exact:true}).fill('这一次先保留当前的阅读安排');await press(page,reject.getByRole('button',{name:'提交判断',exact:true}));await expect(reject).toHaveCount(0);await expect(page.getByRole('link',{name:'分享阅读感想',exact:true})).toHaveCount(0);
  await press(page,page.getByRole('button',{name:'读取并采用最新基线，保留草稿',exact:true}));await press(page,page.getByRole('alertdialog',{name:'采用最新策略版本',exact:true}).getByRole('button',{name:'确认',exact:true}));
  await press(page,page.getByRole('button',{name:'审查命令',exact:true}));await page.getByLabel('来源裁定（JSON 数组）',{exact:true}).fill(JSON.stringify([{source_id:'source-one',expected_revision:1,operation:'dismiss'}]));await page.getByLabel('已核对目标标识（每行一项）',{exact:true}).fill('active-one\nactive-two\ncandidate-one');await page.getByLabel('审查原因',{exact:true}).fill('保留已核对目标，关闭不作为行动的初始化来源');await press(page,page.getByRole('button',{name:'提交审查',exact:true}));
  await expect.poll(async()=>(await goalSet(page,app)).source_reviews.length).toBe(0);const saved=await goalSet(page,app);expect(saved.goals.filter((row:any)=>['active-one','active-two','candidate-one'].includes(row.id)).every((row:any)=>row.context_review_required===false)).toBe(true);
  await app.open('/c/'+fid+'/life/goal/candidate-one');const detail=page.getByRole('dialog',{name:'尝试新的绘画材料',exact:true});await expect(detail).toBeVisible();await expect(detail).toContainText('结合已有生活安排逐步进行。');await press(page,detail.getByRole('button',{name:'目标修订历史',exact:true}));await expect(detail).toContainText('愿意在现有生活中试一试');
 });
});

for(const scenario of ['conflict','readback-failure'])test.describe('goal policy '+scenario,()=>{
 test.use({journeyScenario:{GOAL_PLANNING:scenario}});
 journey('goal-policy',async({page,app})=>{
  await app.open('/c/'+fid+'/life/planning');await page.getByLabel('活跃目标上限',{exact:true}).fill('3');await page.getByLabel('修改原因',{exact:true}).fill('保留当前策略草稿核对原提交');await press(page,page.getByRole('button',{name:'保存策略',exact:true}));
  if(scenario==='readback-failure'){await press(page,page.getByRole('button',{name:'只读恢复已保存提交结果',exact:true}));await expect(page.getByRole('button',{name:'只读恢复已保存提交结果',exact:true})).toHaveCount(0);expect((await app.traffic()).filter(r=>r.method==='PUT'&&r.path.endsWith('/goal-set'))).toHaveLength(1);}
  else{await expect(page.getByText('目标资料已变化，当前输入已保留，请重新读取后核对。',{exact:true})).toBeVisible();await page.reload();await press(page,page.getByRole('button',{name:'读取并采用最新基线，保留草稿',exact:true}));await press(page,page.getByRole('alertdialog',{name:'采用最新策略版本',exact:true}).getByRole('button',{name:'确认',exact:true}));await expect(page.getByLabel('活跃目标上限',{exact:true})).toHaveValue('3');await press(page,page.getByRole('button',{name:'保存策略',exact:true}));}
  await expect.poll(async()=>(await goalSet(page,app)).max_active_goals).toBe(3);await page.reload();await expect(page.getByLabel('活跃目标上限',{exact:true})).toHaveValue('3');
 });
});
