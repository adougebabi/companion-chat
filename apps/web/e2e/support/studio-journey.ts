import type {Page} from '@playwright/test';
import {expect,press,type JourneyApp} from './journey';

/** Reopen and edit a saved resource while its previous publication stays immutable. */
export async function editSavedResource(page:Page,app:JourneyApp,resource:any,change:(body:any)=>void){
 const read=async(path:string)=>(await(await page.request.get(app.origin+'/api/studio/resources/'+resource.id+path)).json()),oldVersion=resource.published_version,old=await read('/versions/'+encodeURIComponent(oldVersion));
 const reopen=async()=>{await press(page,page.getByTestId('studio-editor').getByRole('button',{name:'创作中心',exact:true}));await press(page,page.getByRole('button',{name:'打开资源 '+resource.name,exact:true}));if(page.viewportSize()!.width<640)await press(page,page.getByRole('tab',{name:'编辑内容',exact:true}));};
 await reopen();const next=structuredClone(resource.body);change(next);await press(page,page.getByRole('button',{name:'完整 JSON 定义',exact:true}));await page.getByRole('textbox',{name:'完整 JSON 定义',exact:true}).fill(JSON.stringify(next));await press(page,page.getByRole('button',{name:'核对并采用 JSON 输入',exact:true}));await page.getByLabel('保存原因',{exact:true}).fill('重新打开已保存资源后明确修改定义');await press(page,page.getByRole('button',{name:'保存草稿',exact:true}).last());await expect.poll(async()=>(await read('')).body).toEqual(next);expect((await read('')).published_version).toBe(oldVersion);expect(await read('/versions/'+encodeURIComponent(oldVersion))).toEqual(old);
 await reopen();await press(page,page.getByRole('button',{name:'完整 JSON 定义',exact:true}));expect(JSON.parse(await page.getByRole('textbox',{name:'完整 JSON 定义',exact:true}).inputValue())).toEqual(next);
}
