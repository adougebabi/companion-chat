import {journey,test,expect,press,selectDate,fid} from './support/journey';
const base='/api/fluctlights/'+fid;

for(const scenario of ['normal','rejected'])test.describe('schedule edit '+scenario,()=>{
 test.use({journeyScenario:{SCHEDULE:scenario,PEOPLE:null,PROFILE:null}});
 journey('schedule-edit',async({page,app})=>{
  await app.open('/c/'+fid+'/life/schedule');
  const before=(await(await page.request.get(app.origin+base+'/schedules')).json()).days[0].schedule;
  await press(page,page.getByTestId('schedule-22:00'));const detail=page.getByRole('dialog',{name:'这一段安排',exact:true});await expect(detail).toContainText('海边散步');
  await press(page,detail.getByRole('button',{name:'提出修改',exact:true}));const editor=page.getByRole('dialog',{name:'提出日程调整',exact:true});
  await editor.getByLabel('建议活动内容',{exact:true}).fill('取消的修改');await press(page,editor.getByRole('button',{name:'取消修改',exact:true}));await expect(detail).toContainText('海边散步');
  await press(page,detail.getByRole('button',{name:'提出修改',exact:true}));await press(page,editor.getByRole('button',{name:'提交调整建议',exact:true}));await expect(editor.getByRole('alert').first()).toBeVisible();
  await editor.getByLabel('建议活动内容',{exact:true}).fill('慢慢欣赏海边落日');await editor.getByLabel('日程建议原因',{exact:true}).fill('想让这段安排更轻松一点');
  await expect(editor.getByRole('button',{name:'高级地点关联',exact:true})).toHaveCount(0);
  const sent=page.waitForResponse(r=>r.request().method()==='PUT'&&new URL(r.url()).pathname.endsWith('/items/slot-11'));
  await press(page,editor.getByRole('button',{name:'提交调整建议',exact:true}));const envelope=await(await sent).json();const progress=page.getByRole('dialog',{name:'日程建议处理进度',exact:true});
  for(let n=0;n<2;n++)await press(page,progress.getByRole('button',{name:'刷新原请求',exact:true}));
  await expect(progress.getByText(scenario==='rejected'?'暂未采纳':'本次处理已结束',{exact:true})).toBeVisible();
  await expect(progress.getByRole('button',{name:'原请求与运行记录',exact:true})).toHaveCount(0);
  await press(page,progress.getByRole('button',{name:'关闭',exact:true}));
  const after=(await(await page.request.get(app.origin+base+'/schedules')).json()).days[0].schedule;
  expect(after.items.find((i:any)=>i.id==='slot-11').activity).toBe(scenario==='rejected'?'海边散步':'慢慢欣赏海边落日');
  expect((await(await page.request.get(app.origin+'/api/owner-requests/'+envelope.request.id)).json()).status).toBe(scenario==='rejected'?'rejected':'completed');
  if(scenario==='normal'){
   await press(page,page.getByRole('tab',{name:'日程时间线',exact:true}));await press(page,page.getByTestId('schedule-22:00'));await press(page,detail.getByRole('button',{name:'建议取消这段安排',exact:true}));
   await editor.getByLabel('日程建议原因',{exact:true}).fill('临时改为自由休息');
   await press(page,editor.getByRole('button',{name:'提交取消建议',exact:true}));for(let n=0;n<2;n++)await press(page,progress.getByRole('button',{name:'刷新原请求',exact:true}));await expect(progress.getByText('本次处理已结束',{exact:true})).toBeVisible();
   expect((await(await page.request.get(app.origin+base+'/schedules')).json()).days[0].schedule.items.find((i:any)=>i.id==='slot-11').status).toBe('cancelled');
  }else expect(after).toEqual(before);
 });
});

for(const scenario of ['normal','unknown-plan'])test.describe('schedule planning '+scenario,()=>{
 test.use({journeyScenario:{SCHEDULE:scenario,PEOPLE:null,PROFILE:null}});
 journey('schedule-generation',async({page,app})=>{
  await app.open('/c/'+fid+'/life/schedule');const initial=await(await page.request.get(app.origin+base+'/schedules')).json(),today=initial.today;const next=new Date(today+'T12:00:00Z');next.setUTCDate(next.getUTCDate()+1);const date=next.toISOString().slice(0,10);
  await press(page,page.getByRole('button',{name:'规划日程',exact:true}));const form=page.getByRole('dialog',{name:'为一天安排生活',exact:true});
  await expect(form.getByRole('button',{name:'请求安排日程',exact:true})).toBeDisabled();
  await selectDate(page,form.getByRole('combobox',{name:'规划日期',exact:true}),date);await form.getByLabel('安排说明',{exact:true}).fill('为明天补齐自然的生活安排');
  await press(page,form.getByRole('button',{name:'请求安排日程',exact:true}));
  if(scenario==='unknown-plan'){
   await expect(form.getByText('原提交回执尚未确认，输入与身份已经保留。',{exact:true})).toBeVisible();
   await press(page,form.getByRole('button',{name:'查询或重试原规划',exact:true}));
  }
  await expect(form).toHaveCount(0);
  await expect(page.getByText('整理手边的事情',{exact:true}).first()).toBeVisible({timeout:20000});
  const result=await(await page.request.get(app.origin+base+'/schedules?from='+date+'&to='+date)).json();expect(result.days[0].schedule.items).toHaveLength(2);expect(result.days[0].request.status).toBe('completed');
  const writes=(await app.traffic()).filter(r=>r.method==='POST'&&r.path.endsWith('/schedules/requests'));
  expect(new Set(writes.map(r=>r.body.idempotencyKey)).size).toBe(1);expect(writes.every(r=>r.body.localDate===date)).toBe(true);
  const original=await(await page.request.get(app.origin+base+'/schedules?from='+today+'&to='+today)).json();expect(original.days[0].schedule).toEqual(initial.days[0].schedule);
 });
});
