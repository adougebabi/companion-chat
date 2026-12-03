import {journey,test,expect,press,selectDate,fid} from './support/journey';
import type {Page} from '@playwright/test';
async function back(page:Page,name:string){await press(page,page.getByRole('button',{name,exact:true}).or(page.getByRole('link',{name,exact:true})).first());}
const base='/api/fluctlights/'+fid;
for(const [stance,label,title]of [['agree','赞同这次观察','赞同这次观察'],['disagree','说说不同看法','说说不同的看法']])test.describe('reflection '+stance,()=>{
 journey('reflection-feedback',async({page,app})=>{
  const original=await(await page.request.get(app.origin+base+'/reflections/'+fid+'-reflection-one')).json();await app.open('/c/'+fid+'/growth/reflection');await press(page,page.getByRole('link').filter({has:page.getByRole('heading',{name:'听完，再说',exact:true})}));const detail=page.getByRole('dialog');await press(page,detail.getByRole('button',{name:'提议与实际改变',exact:true}));await press(page,detail.getByRole('button',{name:label,exact:true}));
  const form=page.getByRole('dialog',{name:title,exact:true});await press(page,form.getByRole('button',{name:'提交反馈',exact:true}));await expect(form.getByRole('alert').first()).toBeVisible();const text=stance==='agree'?'我也愿意先认真听完，再交流自己的看法。':'我更希望需要建议时能直接说清楚。';await form.getByLabel('反思反馈内容',{exact:true}).fill(text);await press(page,form.getByRole('button',{name:'提交反馈',exact:true}));await expect(form).toHaveCount(0);
  for(let count=0;count<3;count++)await press(page,detail.getByRole('button',{name:'刷新原请求',exact:true}));await expect(detail.getByText('本次处理已结束',{exact:true}).first()).toBeVisible();await press(page,detail.getByRole('button',{name:'所有者反馈与处理记录',exact:true}));await press(page,detail.getByRole('button',{name:'跟进原反馈请求',exact:true}));await expect(detail).toContainText(text);
  const writes=(await app.traffic()).filter(r=>r.method==='POST'&&r.path.endsWith('/reflections/'+fid+'-reflection-one/feedback'));expect(writes).toHaveLength(1);expect(writes[0].body).toMatchObject({stance,text});expect(await(await page.request.get(app.origin+base+'/reflections/'+fid+'-reflection-one')).json()).toEqual(original);
 });
});

journey('diary-reply-generation',async({page,app})=>{
 await app.open('/c/'+fid+'/life/diary');await press(page,page.locator('.lp-diary-index').getByRole('button').first());const form=page.locator('[data-layout="composer"]');await form.getByLabel('日记留言',{exact:true}).fill('这一天的普通小事也值得认真记住。');await press(page,form.getByRole('button',{name:'留言',exact:true}));await expect(form.getByLabel('日记留言',{exact:true})).toHaveValue('');
 for(let count=0;count<3;count++)await press(page,page.getByRole('button',{name:'刷新原请求',exact:true}));await expect(page.getByText('处理状态：留言处理已结束',{exact:true}).first()).toBeVisible();await press(page,page.getByRole('button',{name:'跟进这条留言',exact:true}));if(page.viewportSize()!.width<640)await press(page,page.getByRole('button',{name:'返回日记目录',exact:true}));
 await press(page,page.getByRole('button',{name:'整理一篇日记',exact:true}));const generate=page.getByRole('dialog',{name:'整理过去一天的日记',exact:true});const dates=await page.evaluate(()=>[0,86400000].map(offset=>new Intl.DateTimeFormat('sv-SE',{timeZone:'Asia/Shanghai'}).format(new Date(Date.now()+offset))));
 for(const date of dates){await selectDate(page,generate.getByRole('combobox',{name:'日记整理日期',exact:true}),date,new Intl.DateTimeFormat('zh-CN',{year:'numeric',month:'long',day:'numeric',timeZone:'UTC'}).format(new Date(date)));await press(page,generate.getByRole('button',{name:'请求整理日记',exact:true}));await expect(generate.getByText('请选择该时区已经结束的一天。',{exact:true})).toBeVisible();}
 expect((await app.traffic()).filter(r=>r.method==='POST'&&r.path.endsWith('/diary/generate'))).toHaveLength(0);
 await selectDate(page,generate.getByRole('combobox',{name:'日记整理日期',exact:true}),'2026-10-24','2026年10月24日');const zone=generate.getByRole('combobox',{name:'日记整理时区'});
 await expect(zone).toHaveText('北京时间');await press(page,zone);
 await page.getByRole('combobox',{name:'搜索日记整理时区',exact:true}).fill('Pacific/Kiritimati');
 const option=page.getByRole('option');await expect(option).toHaveCount(1);const localized=await option.innerText();expect(localized).toMatch(/[\u3400-\u9fff]/);await press(page,option);await expect(zone).toHaveText(localized);
 const response=page.waitForResponse(r=>r.request().method()==='POST'&&new URL(r.url()).pathname.endsWith('/diary/generate'));await press(page,generate.getByRole('button',{name:'请求整理日记',exact:true}));const id=(await(await response).json()).diary_id;await expect(generate).toHaveCount(0);await press(page,page.locator('.lp-diary-index').getByRole('button').filter({hasText:'24'}));
 await expect(page.getByRole('article',{name:'日记正文',exact:true})).toContainText('这是隔离服务整理完成后返回的真实样本正文。',{timeout:15000});const saved=await(await page.request.get(app.origin+base+'/diary/'+id)).json();expect(saved).toMatchObject({date:'2026-10-24',status:'ready',timezone:'Pacific/Kiritimati'});
 expect((await app.traffic()).find(row=>row.method==='POST'&&row.path.endsWith('/diary/generate'))?.body).toMatchObject({localDate:'2026-10-24',timezone:'Pacific/Kiritimati'});
});

test.describe('diary reply original receipt',()=>{
 test.use({journeyScenario:{DIARY:'unknown'}});
 journey('diary-reply-generation',async({page,app})=>{
  await app.open('/c/'+fid+'/life/diary');await press(page,page.locator('.lp-diary-index').getByRole('button').first());const form=page.locator('[data-layout="composer"]'),text='回执丢失时仍保留这条原留言';await form.getByLabel('日记留言',{exact:true}).fill(text);
  let release!:()=>void;const gate=new Promise<void>(resolve=>release=resolve);let held=false;await page.route('**/api/fluctlights/'+fid+'/diary/*/replies',async route=>{if(route.request().method()!=='POST'||held)return route.continue();held=true;await gate;await route.continue();});
  try{await press(page,form.getByRole('button',{name:'留言',exact:true}));await expect(form.getByRole('button',{name:'正在处理…',exact:true})).toBeDisabled();}finally{release();}
  await press(page,form.getByRole('button',{name:'核对或重试原提交',exact:true}));await expect(form.getByLabel('日记留言',{exact:true})).toHaveValue('');await expect(page.getByRole('region',{name:'留言与实际处理记录',exact:true})).toContainText(text);
  const writes=(await app.traffic()).filter(row=>row.method==='POST'&&row.path.endsWith('/replies'));expect(writes).toHaveLength(2);expect(writes[0].body).toEqual(writes[1].body);const replies=await(await page.request.get(app.origin+writes[0].path)).json();expect(replies.items.filter((row:any)=>row.payload?.text===text||row.request?.payload?.text===text)).toHaveLength(1);
 });
});

journey('diary-object-shared',async({page,app})=>{
 await app.open('/c/'+fid+'/life/shared');await press(page,page.getByRole('button',{name:'共同经历详情',exact:true}));await expect(page.getByRole('button',{name:'陪伴天数 32 天',exact:true})).toBeVisible();await expect(page.getByRole('button',{name:'完成回复轮次 12 轮',exact:true})).toBeVisible();for(const name of ['陪伴天数 32 天','完成回复轮次 12 轮']){await press(page,page.getByRole('button',{name,exact:true}));const source=page.getByRole('dialog',{name:'这次回顾的依据',exact:true});await expect(source).toContainText('远程交流不表示双方曾在同一地点。');await press(page,source.getByRole('button',{name:'关闭',exact:true}));await expect(page).toHaveURL(/life\/shared$/);}
 await press(page,page.getByRole('link',{name:'她记得的事',exact:true}));await expect(page).toHaveURL(/growth\?aboutOwner=true/);await page.goBack();await press(page,page.getByRole('link',{name:'我们的约定',exact:true}));await expect(page).toHaveURL(/schedule\?tab=promises/);await page.goBack();
 await press(page,page.getByRole('link',{name:'查看记录',exact:true}).first());await expect(page.getByText(/^这是一篇隔离验收日记。/)).toBeVisible();await press(page,page.getByRole('button',{name:'生成尝试、素材与来源',exact:true}));
 await press(page,page.getByRole('link',{name:'原交流消息',exact:true}));const source=page.getByRole('dialog',{name:'那些聊过的日常',exact:true});await expect(source).toContainText('一起分享一段正在读的故事');await press(page,source.getByRole('button',{name:'关闭',exact:true}));await expect(page).toHaveURL(/life\/diary\/diary-fixture-one/);
 const reply=page.locator('[data-layout="composer"]');await reply.getByLabel('日记留言',{exact:true}).fill('从共同经历打开日记，也能留下同样的回应。');await press(page,reply.getByRole('button',{name:'留言',exact:true}));await expect(reply.getByLabel('日记留言',{exact:true})).toHaveValue('');await expect(page.getByRole('region',{name:'留言与实际处理记录',exact:true})).toContainText('从共同经历打开日记，也能留下同样的回应。');await back(page,'返回共同经历');
 await press(page,page.getByRole('button',{name:'阅读选项',exact:true}));await press(page,page.getByRole('button',{name:'回顾依据',exact:true}));const basis=page.getByRole('dialog',{name:'这次回顾的依据',exact:true});await expect(basis).toContainText('远程交流不表示双方曾在同一地点。');await press(page,basis.getByRole('button',{name:'关闭',exact:true}));
 await press(page,page.getByRole('link',{name:'查看全部交流',exact:true}));await press(page,page.getByRole('link',{name:'查看原交流',exact:true}));await expect(page).toHaveURL(/conversation=conversation-fixture/);await expect(page).toHaveURL(/message=shared-fixture-message/);const history=page.getByRole('dialog',{name:'那些聊过的日常',exact:true});await expect(history).toContainText('一起分享一段正在读的故事');await press(page,history.getByRole('button',{name:'关闭',exact:true}));await expect(page).toHaveURL(/life\/shared\?view=records/);await back(page,'返回共同经历');await expect(page.getByRole('link',{name:'查看全部交流',exact:true})).toBeVisible();
});
