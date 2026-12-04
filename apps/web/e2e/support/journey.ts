import {test as base,expect,type Page,type Locator,type TestInfo} from '@playwright/test';
import {spawn,type ChildProcess} from 'node:child_process';
import {fileURLToPath} from 'node:url';
import {JOURNEYS} from '../journeys/catalog.mjs';
import {expectNoLayoutDefects} from './layout';

export const fid='fluctlight-fixture-one',owner='human-fixture-owner';
const web=fileURLToPath(new URL('../../',import.meta.url));
type Scenario=Record<string,string|null>;
type Traffic={method:string;path:string;query?:Record<string,string>;body?:any};
export type JourneyApp={origin:string;open:(path:string)=>Promise<void>;traffic:()=>Promise<Traffic[]>;checkpoint:(label:string)=>Promise<void>};

async function startFixture(info:TestInfo,scenario:Scenario){
  const env:NodeJS.ProcessEnv={...Object.fromEntries(Object.entries(process.env).filter(([key])=>!key.startsWith('FLUCTLIGHT_UI_FIXTURE_'))),FLUCTLIGHT_UI_FIXTURE_PORT:'0',FLUCTLIGHT_UI_FIXTURE_JOURNEYS:'1',FLUCTLIGHT_UI_FIXTURE_TELEMETRY:info.outputPath('fixture-state.json'),FLUCTLIGHT_UI_FIXTURE_WARDROBE_WORLD:'1',...Object.fromEntries(['CREATION','PROFILE','WORLD','PEOPLE','FEED','MEDIA','STUDIO','MANAGEMENT','DIARY','GROWTH','GOALS'].map(key=>['FLUCTLIGHT_UI_FIXTURE_'+key,'normal']))};
  for(const [key,value]of Object.entries(scenario)){const name='FLUCTLIGHT_UI_FIXTURE_'+key;if(value===null)delete env[name];else env[name]=value;}
  const child=spawn(process.execPath,['test/fixtures/ui-quality-server.mjs'],{cwd:web,env,stdio:['ignore','pipe','pipe']});
  let stdout='',stderr='';child.stdout!.on('data',data=>stdout=(stdout+data).slice(-16000));child.stderr!.on('data',data=>stderr=(stderr+data).slice(-16000));
  const origin=await new Promise<string>((resolve,reject)=>{
    const timer=setTimeout(()=>reject(Error('Journey fixture did not start: '+stderr)),15000);
    const finish=(error?:Error,value?:string)=>{clearTimeout(timer);error?reject(error):resolve(value!);};
    child.once('error',error=>finish(error));child.once('exit',code=>finish(Error('Journey fixture exited '+code+': '+stderr)));
    child.stdout!.on('data',()=>{const match=stdout.match(/Isolated UI fixture: (http:\/\/127\.0\.0\.1:\d+)/);if(match)finish(undefined,match[1]);});
  }).catch(error=>{child.kill('SIGTERM');throw error;});
  return {child,origin,logs:()=>({stdout,stderr})};
}
async function stopFixture(child:ChildProcess){
  if(child.exitCode!==null)return;
  child.kill('SIGTERM');await new Promise<void>(resolve=>{const timer=setTimeout(()=>{child.kill('SIGKILL');resolve();},5000);child.once('exit',()=>{clearTimeout(timer);resolve();});});
}
async function settle(page:Page){
  await page.evaluate(()=>document.fonts.ready);
  await expect.poll(()=>page.evaluate(()=>document.getAnimations().filter(a=>a.playState==='running'&&Number.isFinite(a.effect?.getComputedTiming().endTime)).length),{timeout:10000,message:'finite running animations must settle'}).toBe(0);
}

export const test=base.extend<{app:JourneyApp;journeyScenario:Scenario}>({
  journeyScenario:[{},{option:true}],
  app:async({page,journeyScenario},use,info)=>{
    page.setDefaultTimeout(15000);
    const fixture=await startFixture(info,journeyScenario),issues:string[]=[],errors:string[]=[],responses:Promise<void>[]=[];
    page.on('pageerror',error=>errors.push(error.message));
    await page.route('**/*',route=>{
      const url=new URL(route.request().url());
      if(url.origin===fixture.origin||['data:','blob:'].includes(url.protocol))return route.continue();
      issues.push('External request: '+url.href);return route.abort();
    });
    page.on('response',response=>{
      if(response.url().startsWith(fixture.origin+'/api/')&&response.status()>=400)responses.push(response.json().then(value=>{if(['fixture_route_missing','fixture_error'].includes(value.code))issues.push(value.code+': '+value.message);}).catch(()=>{}));
    });
    const traffic=async()=>{const r=await page.request.get(fixture.origin+'/fixture/status');return (await r.json()).requests as Traffic[];};
    const app:JourneyApp={origin:fixture.origin,open:async path=>{await page.goto(fixture.origin+'/#'+path);await expect(page.locator('.workspace-page,.replica-auth-page').first()).toBeVisible();await page.waitForLoadState('networkidle');},traffic,checkpoint:async label=>{
      await settle(page);const dialog=page.getByRole('dialog').last(),root=await dialog.isVisible()?dialog:page.locator('.workspace-page,.replica-auth-page').first();
      await expectNoLayoutDefects(page,root,{minTarget:page.viewportSize()!.width<640?40:0});
      await page.screenshot({path:info.outputPath(label+'.png'),animations:'disabled'});
    }};
    try{await use(app);await Promise.all(responses);expect(errors,'browser exceptions').toEqual([]);expect(issues,'unsupported fixture or external traffic').toEqual([]);}
    finally{
      await info.attach('journey-observations',{body:JSON.stringify({viewport:page.viewportSize(),requests:await traffic().catch(()=>[]),errors,issues,logs:fixture.logs()},null,2),contentType:'application/json'});
      await stopFixture(fixture.child);
    }
  },
});

/** Reach an unobscured action using real scrolling, including sticky toolbars. */
export async function press(page:Page,control:Locator){
  await expect(control).toBeVisible();await expect(control).toBeEnabled();
  await settle(page);
  const touch=!!test.info().project.use.hasTouch,session=touch?await page.context().newCDPSession(page):null;
  const reachability:any[]=[];
  try{
    for(let attempt=0;attempt<24;attempt++){
      const state=await control.evaluate(el=>{
        const target=el.getBoundingClientRect();let vertical:HTMLElement|null=null,horizontal:HTMLElement|null=null;
        for(let node=el.parentElement;node;node=node.parentElement){const style=getComputedStyle(node);
          if(!vertical&&/auto|scroll/.test(style.overflowY)&&node.clientHeight>60&&node.scrollHeight>node.clientHeight+1)vertical=node;
          if(!horizontal&&/auto|scroll/.test(style.overflowX)&&node.scrollWidth>node.clientWidth+2)horizontal=node;
        }
        const hit=document.elementFromPoint(target.x+target.width/2,target.y+target.height/2),clear=!!hit&&(hit===el||el.contains(hit));
        let overlay:DOMRect|null=null;
        if(!clear)for(let node=hit;node;node=node.parentElement){if(node.contains(el))break;if(['sticky','fixed'].includes(getComputedStyle(node).position)){overlay=node.getBoundingClientRect();break;}}
        return {target:target.toJSON(),frame:vertical?vertical.getBoundingClientRect().toJSON():{x:0,y:0,top:0,bottom:innerHeight,width:innerWidth,height:innerHeight},horizontal:horizontal?.getBoundingClientRect().toJSON(),clear,overlay:overlay?.toJSON(),label:el.getAttribute('aria-label')||el.textContent?.trim().slice(0,120)};
      });
      let top=Math.max(0,state.frame.top),bottom=Math.min(page.viewportSize()!.height,state.frame.bottom);
      // A backdrop hit outside the clipped content is not a toolbar inside it.
      if(state.overlay&&state.overlay.height<bottom-top&&state.overlay.top<bottom&&state.overlay.bottom>top){if(state.overlay.y+state.overlay.height/2<(top+bottom)/2)top=Math.max(top,state.overlay.bottom+12);else bottom=Math.min(bottom,state.overlay.top-12);}
      const left=Math.max(0,state.horizontal?.left||0),right=Math.min(page.viewportSize()!.width,state.horizontal?.right||page.viewportSize()!.width);
      let dy=state.target.bottom>bottom?Math.min(320,state.target.bottom-bottom+80):state.target.top<top?-Math.min(320,top-state.target.top+80):0;
      const dx=state.target.right>right?Math.min(280,state.target.right-right+40):state.target.left<left?-Math.min(280,left-state.target.left+40):0;
      if(state.target.height>bottom-top)dy=state.target.y+state.target.height/2-(top+bottom)/2;
      if(!dy&&!dx&&state.clear){test.info().annotations.push({type:'journey-action',description:state.label||'unnamed action'});break;}
      if(!dy&&!dx)dy=Math.max(-320,Math.min(320,state.target.y+state.target.height/2-(top+bottom)/2));
      const frame=!dy&&state.horizontal?state.horizontal:state.frame;
      const defaultX=Math.max(20,Math.min(page.viewportSize()!.width-20,frame.x+frame.width*.65)),gestureTop=dy?top:Math.max(0,frame.y),gestureBottom=dy?bottom:Math.min(page.viewportSize()!.height,frame.y+frame.height),defaultY=Math.max(20,Math.min(page.viewportSize()!.height-30,(gestureTop+gestureBottom)/2));
      // Scroll the intended pane, without turning a slider/canvas drag or a
      // textarea's own scroll into a page gesture and changing business input.
      const {x,y}=await control.evaluate((el,{frame,top,bottom,defaultX,defaultY,vertical})=>{
        let pane:HTMLElement|null=null;
        for(let node=el.parentElement;node;node=node.parentElement){const s=getComputedStyle(node);if(vertical?/auto|scroll/.test(s.overflowY)&&node.clientHeight>60&&node.scrollHeight>node.clientHeight+1:/auto|scroll/.test(s.overflowX)&&node.scrollWidth>node.clientWidth+2){pane=node;break;}}
        const xs=[frame.x+12,frame.x+frame.width-12,defaultX,frame.x+frame.width*.3],ys=[defaultY,top+48,bottom-48];
        for(const px of xs)for(const py of ys){const x=Math.max(20,Math.min(innerWidth-20,px)),y=Math.max(20,Math.min(innerHeight-30,py));if(y<top+8||y>bottom-8)continue;const hit=document.elementFromPoint(x,y);if(!hit||pane&&!pane.contains(hit)||hit.closest('[role="slider"],[data-slot="slider"],textarea,input[type="range"],canvas'))continue;
          let nested=false;for(let node=hit as HTMLElement|null;node&&node!==pane;node=node.parentElement){const s=getComputedStyle(node);if(vertical?/auto|scroll/.test(s.overflowY)&&node.scrollHeight>node.clientHeight+1:/auto|scroll/.test(s.overflowX)&&node.scrollWidth>node.clientWidth+2){nested=true;break;}}if(!nested)return {x,y};}
        return {x:defaultX,y:defaultY};
      },{frame,top:gestureTop,bottom:gestureBottom,defaultX,defaultY,vertical:!!dy});
      reachability.push({state,dx,dy,gesture:{x,y}});
      const prevTop=state.target.top,prevLeft=state.target.left;
      if(session)await session.send('Input.synthesizeScrollGesture',{x,y,...dy?{yDistance:-dy}:{xDistance:-dx},gestureSourceType:'touch',speed:Math.ceil(Math.max(500,Math.abs(dy||dx)*4))});
      else{await page.mouse.move(x,y);await page.mouse.wheel(dy?0:dx,dy);}
      await page.evaluate(()=>new Promise<void>(resolve=>requestAnimationFrame(()=>requestAnimationFrame(()=>resolve()))));
      await settle(page);
      if(attempt>=2){
        const after=await control.evaluate(el=>({top:el.getBoundingClientRect().top,left:el.getBoundingClientRect().left}));
        if(Math.abs(after.top-prevTop)<2&&Math.abs(after.left-prevLeft)<2){
          await control.evaluate((el,{dx,dy,forceScroll})=>{
            for(let node=el.parentElement;node;node=node.parentElement){
              const s=getComputedStyle(node);
              if(dy&&/auto|scroll/.test(s.overflowY)&&node.clientHeight>60&&node.scrollHeight>node.clientHeight+1){node.scrollBy(0,dy);return;}
              if(dx&&/auto|scroll/.test(s.overflowX)&&node.scrollWidth>node.clientWidth+2){node.scrollBy(dx,0);return;}
            }
            if(forceScroll){el.scrollIntoView({block:'center',inline:'nearest'});return;}
            window.scrollBy(dx,dy);
          },{dx,dy,forceScroll:attempt>=4});
          await settle(page);
        }
      }
    }
    await expect(control).toBeInViewport();
    try{
      await settle(page);
      const point=await control.evaluate(async el=>{
        let previous='',stable=0;
        for(let index=0;index<60;index++){
          await new Promise(requestAnimationFrame);const box=el.getBoundingClientRect(),key=[box.x,box.y,box.width,box.height].join(':'),hit=document.elementFromPoint(box.x+box.width/2,box.y+box.height/2);
          stable=key===previous?stable+1:0;previous=key;
          if(stable>=3&&hit&&(hit===el||el.contains(hit)))return {x:box.x+box.width/2,y:box.y+box.height/2};
        }
        throw Error('Action has no stable, unobscured screen point');
      });
      if(touch)await page.touchscreen.tap(point.x,point.y);else await page.mouse.click(point.x,point.y);
    }catch(cause){
      const frames=await control.evaluate(async el=>{const frames:any[]=[];for(let index=0;index<90;index++){await new Promise(requestAnimationFrame);frames.push({box:el.getBoundingClientRect().toJSON(),scrollers:[...document.querySelectorAll('.workspace-page,.replica-management-main')].map(node=>({class:node.className,top:node.scrollTop,range:node.scrollHeight-node.clientHeight})),heading:document.querySelector('.replica-page-heading')?.className});}return frames;}).catch(()=>[]);
      await test.info().attach('unreachable-control',{body:JSON.stringify(frames),contentType:'application/json'});throw cause;
    }
  }catch(cause){await test.info().attach('reachability',{body:JSON.stringify(reachability),contentType:'application/json'});throw cause;}
  finally{await session?.detach();}
}
export async function choose(page:Page,label:string,option:string|RegExp){
  await press(page,page.getByRole('combobox',{name:label,exact:true}));
  await press(page,page.getByRole('option',{name:option,exact:typeof option==='string'}));
}
export function journey(id:string,run:(args:{page:Page;app:JourneyApp},info:TestInfo)=>Promise<void>){
  const entry=JOURNEYS.find(row=>row.id===id);if(!entry)throw Error('Unknown journey '+id);
  test(`journey ${id}: ${entry.area}`,{tag:['@journeys']},async({page,app},info)=>{
    test.setTimeout(180000);info.annotations.push({type:'journey',description:id});
    await run({page,app},info);await app.checkpoint(id+'-complete');
  });
}
export {expect};

/** Choose a civil date through the same calendar that a person sees. */
export async function selectDate(page:Page,control:Locator,date:string,expectedLabel=date){
  await press(page,control);
  const calendar=page.locator('[data-slot="popover-content"]').filter({has:page.locator('[data-slot="calendar"]')});
  await expect(calendar).toBeVisible();
  const [year,month,day]=date.split('-').map(Number),target=year*12+month;
  for(let count=0;count<24;count++){
    const caption=await calendar.locator('.rdp-caption_label').innerText();
    const [shownYear,shownMonth]=caption.match(/\d+/g)!.map(Number),shown=shownYear*12+shownMonth;
    if(shown===target)break;
    await press(page,calendar.locator(shown>target?'.rdp-button_previous':'.rdp-button_next'));
  }
  await press(page,calendar.locator('[data-day="'+year+'/'+month+'/'+day+'"]'));
  await expect(calendar).toHaveCount(0);
  await expect(control).toHaveText(expectedLabel);
}
