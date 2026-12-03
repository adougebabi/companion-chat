import {test,expect,press,fid,type JourneyApp} from './support/journey';
import type {Locator,Page} from '@playwright/test';

const base='/api/fluctlights/'+fid;
async function inspectTimes(page:Page,app:JourneyApp,dialog:Locator,names:string[],checkpoint:string){
  for(const name of names){
    const input=dialog.getByRole('textbox',{name,exact:true});
    await expect(input).toBeVisible();await expect(input).toHaveAttribute('placeholder','例如 09:30');
    await input.fill('');await expect(input).toHaveValue('');
    expect(await input.evaluate(el=>el.matches(':placeholder-shown'))).toBe(true);
  }
  await app.checkpoint(checkpoint);
  for(const name of names){
    const input=dialog.getByRole('textbox',{name,exact:true});await input.fill('09:30');
    await expect(input).toHaveValue('09:30');expect(await input.evaluate(el=>(el as HTMLInputElement).checkValidity())).toBe(true);
  }
  await press(page,dialog.getByRole('button',{name:'取消',exact:true}));
  await expect(dialog).toHaveCount(0);
}

test.describe('localized shared time hints',{tag:'@schedule'},()=>{
  test.use({journeyScenario:{PROMISES:'normal',PEOPLE:null,PROFILE:null}});
  test('proposal, reschedule and retained arrange forms show Chinese empty time hints without a write',async({page,app})=>{
    if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
    const calendar=await(await page.request.get(app.origin+base+'/schedules')).json();
    await page.clock.setFixedTime(new Date(calendar.today+'T10:30:00+08:00'));
    const day=new Date(Date.parse(calendar.today+'T12:00:00Z')+86400000).toISOString().slice(0,10);
    const record={request_id:'ui31-promise',fluctlight_id:fid,title:'时间占位符检查约定',revision:1,timezone:'Asia/Shanghai',lifecycle:'accepted',window_start:day+'T09:00:00+08:00',window_end:day+'T11:00:00+08:00',intention_id:'ui31-intention',intention:{id:'ui31-intention',status:'qualified',action:'时间占位符检查约定'},scheduled_items:[],evaluations:[],planning:[]};
    await page.route(url=>url.pathname===base+'/promises'||url.pathname.startsWith(base+'/promises/'+record.request_id),async route=>{
      if(route.request().method()!=='GET')return route.continue();
      const path=new URL(route.request().url()).pathname;
      await route.fulfill({json:path===base+'/promises'?{items:[record],next_cursor:''}:path.endsWith('/history')?{items:[],next_cursor:''}:record});
    });
    await app.open('/c/'+fid+'/life/schedule?tab=promises');
    await press(page,page.getByRole('button',{name:'和她约定',exact:true}));
    await inspectTimes(page,app,page.getByRole('dialog',{name:'和她约定',exact:true}),['最早开始（可选）时间','最迟履行期限时间'],'proposal-time-hints');
    await app.open('/c/'+fid+'/life/schedule?tab=promises&promiseId='+record.request_id);
    const detail=page.getByRole('dialog',{name:'约定与履行证据',exact:true});
    await press(page,detail.getByRole('button',{name:'请求改期',exact:true}));
    const reschedule=page.getByRole('dialog',{name:'请求约定改期',exact:true});
    const expectedDay=new Intl.DateTimeFormat('zh-CN',{year:'numeric',month:'long',day:'numeric',timeZone:'UTC'}).format(new Date(day));
    for(const name of ['最早开始（可选）日期','最迟履行期限日期'])await expect(reschedule.getByRole('combobox',{name,exact:true})).toHaveText(expectedDay);
    await inspectTimes(page,app,reschedule,['最早开始（可选）时间','最迟履行期限时间'],'reschedule-time-hints');
    await press(page,detail.getByRole('button',{name:'为约定安排时间',exact:true}));
    const arrange=page.getByRole('dialog',{name:'为约定安排时间',exact:true});
    await expect(arrange).toContainText('时间（北京时间）');
    await expect(arrange).not.toContainText('Asia/Shanghai');
    await expect(arrange.locator('form.ui-edit-form')).toHaveCount(1);
    await expect(arrange.getByRole('button',{name:'请求安排'})).toBeVisible();
    await expect(arrange.getByRole('combobox',{name:'开始时间日期'})).toHaveText(/年.+月.+日/);
    const appearance=(control:Locator)=>control.evaluate(el=>{const style=getComputedStyle(el);return {background:style.backgroundColor,color:style.color,height:el.getBoundingClientRect().height};});
    const expectedStyle=await appearance(arrange.getByRole('combobox',{name:'开始时间日期'}));
    await inspectTimes(page,app,arrange,['开始时间时间','结束时间时间'],'arrange-time-hints');
    await app.open('/c/'+fid+'/life/diary');
    await press(page,page.getByRole('button',{name:'整理一篇日记',exact:true}));
    const diary=page.getByRole('dialog',{name:'整理过去一天的日记'});
    const diaryDate=diary.getByRole('combobox',{name:'日记整理日期'});
    await expect(diaryDate).toHaveText(/年.+月.+日/);
    await expect(diary.getByRole('combobox',{name:'日记整理时区'})).toHaveText('北京时间');
    await page.mouse.move(0,0);
    await expect.poll(()=>appearance(diaryDate)).toEqual(expectedStyle);
    expect(expectedStyle.background).not.toBe('rgb(255, 255, 255)');
    await app.checkpoint('diary-localized-date-and-timezone');
    expect((await app.traffic()).filter(row=>['POST','PUT','PATCH','DELETE'].includes(row.method)&&row.path.startsWith(base))).toEqual([]);
  });
});
