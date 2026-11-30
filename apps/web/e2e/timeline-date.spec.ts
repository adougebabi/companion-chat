import {test,expect,selectDate,fid} from './support/journey';

const label=(date:string)=>{const [year,month,day]=date.split('-').map(Number);return `${year}年${month}月${day}日`;};
test.describe('timeline civil date reading',{tag:'@schedule'},()=>{
 test.use({journeyScenario:{PROMISES:'normal',PEOPLE:null,PROFILE:null}});
 for(const legacy of [false,true])test('timeline date is Chinese and selection stays ISO '+(legacy?'from the old today bookmark':'from the native tab'),async({page,app})=>{
  if(page.viewportSize()!.width>=1024)await page.setViewportSize({width:1280,height:800});
  const base='/api/fluctlights/'+fid,calendar=await(await page.request.get(app.origin+base+'/schedules')).json(),today=calendar.today;
  await page.clock.setFixedTime(new Date(today+'T10:30:00+08:00'));
  await app.open('/c/'+fid+'/life/schedule?'+(legacy?'section=today':'tab=timeline')+'&date='+today);
  await expect(page.getByRole('tab',{name:'日程时间线',exact:true})).toHaveAttribute('aria-selected','true');
  const control=page.getByRole('combobox',{name:'查看日程日期',exact:true});
  await expect(control).toHaveText(label(today));await expect(control).not.toContainText(/\d{1,2}\/\d{1,2}\/\d{4}/);
  await expect(page.locator('.lp-date input[type="date"]')).toHaveCount(0);
  const [year,month,day]=today.split('-').map(Number),target=[year,String(month).padStart(2,'0'),String(day>1?day-1:2).padStart(2,'0')].join('-');
  await selectDate(page,control,target,label(target));
  await expect.poll(()=>new URL(page.url().split('#')[1],app.origin).searchParams.get('date')).toBe(target);
  await expect(control).toHaveText(label(target));await expect(page.getByRole('tab',{name:'日程时间线',exact:true})).toHaveAttribute('aria-selected','true');
  expect((await app.traffic()).filter(row=>row.method==='POST'&&(row.path.startsWith(base+'/schedules')||row.path.startsWith(base+'/promises')))).toEqual([]);
  await app.checkpoint('timeline-date-'+(legacy?'bookmark':'native'));
 });
});
