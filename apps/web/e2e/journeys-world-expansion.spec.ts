import {journey,test,expect,press,fid} from './support/journey';
for(const mode of ['normal','readback-failure','job-failure'])test.describe('world expansion '+mode,()=>{
 test.use({journeyScenario:{STUDIO_RUNTIME:'1',STUDIO:mode==='job-failure'?'job-failure-once':'normal'}});
 journey('world-expansion',async({page,app})=>{
  await app.open('/c/'+fid+'/world');await press(page,page.getByRole('button',{name:'进入世界 温和魔法世界',exact:true}));const path='/api/fluctlights/'+fid+'/world/catalog/fixture-world',read=async()=>(await(await page.request.get(app.origin+path)).json()),before=await read();expect(before.current_context).toBeTruthy();
  await press(page,page.getByRole('tab',{name:'世界设定',exact:true}));await press(page,page.getByRole('button',{name:'扩写已有场地与地点',exact:true}));await page.getByRole('textbox',{name:'扩展方向',exact:true}).fill('增加沿河阅读的花园，保留原有房间和书店。');
  let applied=false,lost=false;if(mode==='readback-failure'){
   await page.route(/\/api\/studio\/resources\/[^/]+\/apply$/,async route=>{const response=await route.fetch();applied=response.ok();await route.fulfill({response});});
   await page.route('**'+path,async route=>{if(applied&&!lost){lost=true;await route.fulfill({status:503,json:{code:'fixture_readback_failure',message:'应用已完成，目录暂未送达'}});}else await route.continue();});
  }
  await press(page,page.getByRole('button',{name:'AI 扩展世界',exact:true}));
  if(mode==='job-failure'){
   await press(page,page.getByRole('button',{name:'继续原创作任务',exact:true}));const result=page.locator('.r-sandbox-result');await press(page,result.getByRole('button',{name:'重试这个任务',exact:true}));await expect(result.locator('[data-status="completed"]').first()).toBeVisible();await page.goBack();const enter=page.getByRole('button',{name:'进入世界 温和魔法世界',exact:true});await expect(enter).toBeVisible();await press(page,enter);await press(page,page.getByRole('button',{name:'重试',exact:true}).first());
  }
  if(mode==='readback-failure'){await press(page,page.getByRole('button',{name:'只读恢复页面结果',exact:true}));}
  await expect(page.getByText('扩写已应用并读回实际地点',{exact:false})).toBeVisible({timeout:15000});const after=await read();expect(after.world.id).toBe(before.world.id);expect(after.current_context).toEqual(before.current_context);for(const place of before.places)expect(after.places.find((row:any)=>row.id===place.id)).toEqual(place);expect(after.places.filter((row:any)=>row.name==='河畔阅读园')).toHaveLength(1);
  await press(page,page.getByRole('tab',{name:/场地与地点/}));await expect(page.getByRole('heading',{name:'河畔阅读园',exact:true})).toBeVisible();
  const writes=(await app.traffic()).filter(row=>row.method!=='GET'&&row.path.startsWith('/api/studio/')),stages=writes.filter(row=>/:(source|job|save|publish|apply)$/.test(row.body?.idempotencyKey||''));expect(new Set(stages.map(row=>row.body.idempotencyKey.replace(/:(source|job|save|publish|apply)$/,''))).size).toBe(1);expect([...new Set(stages.map(row=>row.body.idempotencyKey.split(':').at(-1)))]).toEqual(['source','job','save','publish','apply']);for(const key of new Set(stages.map(row=>row.body.idempotencyKey))){const replay=stages.filter(row=>row.body.idempotencyKey===key);for(const row of replay)expect(row.body).toEqual(replay[0].body);}const sources=(await(await page.request.get(app.origin+'/api/studio/resources')).json()).items.filter((row:any)=>row.id.startsWith('studio-created-'));expect(sources).toHaveLength(1);expect((await(await page.request.get(app.origin+'/api/studio/jobs')).json()).items).toHaveLength(1);const bindings=await(await page.request.get(app.origin+'/api/fluctlights/'+fid+'/world/catalog')).json();expect(bindings.active_binding.world_id).toBe('fixture-world');
 });
});
