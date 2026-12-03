import {readFile} from 'node:fs/promises';
import {journey,expect,press,choose,owner,fid} from './support/journey';

journey('data-local-backup',async({page,app})=>{
 await app.open('/data');const backups=page.getByRole('region',{name:'本地备份',exact:true});await expect(backups.getByText('0 份本地备份',{exact:true})).toBeVisible();await press(page,backups.getByRole('button',{name:'创建备份',exact:true}));await expect(backups.getByText('1 份本地备份',{exact:true})).toBeVisible();
 const local=await page.evaluate(key=>JSON.parse(localStorage.getItem(key)!), 'fluctlight-local-backups:'+owner);expect(local).toHaveLength(1);expect(local[0].pack.schema).toBe('fluctlight-resource-pack.v1');
 const downloading=page.waitForEvent('download');await press(page,backups.getByRole('button',{name:'下载',exact:true}));const downloaded=await downloading;expect(JSON.parse(await readFile((await downloaded.path())!,'utf8'))).toEqual(local[0].pack);
 await press(page,backups.getByRole('button',{name:'填入导入草稿',exact:true}));const draft=page.getByRole('textbox',{name:'设定文件内容（JSON）',exact:true});await expect(draft).toHaveValue(JSON.stringify(local[0].pack,null,2));
 await press(page,backups.getByRole('button',{name:/^删除设定备份/}));const confirm=page.getByRole('alertdialog',{name:'删除这份本地备份？',exact:true});await press(page,confirm.getByRole('button',{name:'取消',exact:true}));await expect(backups.getByText('1 份本地备份',{exact:true})).toBeVisible();
 await page.reload();await expect(backups.getByText('1 份本地备份',{exact:true})).toBeVisible();await press(page,backups.getByRole('button',{name:/^删除设定备份/}));await press(page,confirm.getByRole('button',{name:'删除备份',exact:true}));await expect(backups.getByText('0 份本地备份',{exact:true})).toBeVisible();
 expect(await page.evaluate(key=>JSON.parse(localStorage.getItem(key)!), 'fluctlight-local-backups:'+owner)).toEqual([]);expect((await app.traffic()).filter(row=>row.method==='POST'&&row.path==='/api/studio/packs')).toHaveLength(0);
});

journey('data-revisions',async({page,app})=>{
 await app.open('/data/revisions');await expect(page.getByRole('link').filter({hasText:'阅读记忆的修订'})).toBeVisible();await press(page,page.getByRole('button',{name:'下一页真实对象',exact:true}));await expect(page.getByRole('link').filter({hasText:'朋友关系的修订'})).toBeVisible();await press(page,page.getByRole('button',{name:'上一页',exact:true}));
 await choose(page,'对象类型','记忆');await choose(page,'角色范围','林岚 · 验收样本');await page.getByRole('textbox',{name:'标题搜索',exact:true}).fill('阅读');await press(page,page.getByRole('button',{name:'精确对象筛选',exact:true}));await page.getByRole('textbox',{name:'精确对象 ID',exact:true}).fill(fid+'-memory-one');await press(page,page.getByRole('button',{name:'完成',exact:true}));await press(page,page.getByRole('button',{name:'查询',exact:true}));
 await expect(page.getByText('当前结果已按指定对象筛选。',{exact:true})).toBeVisible();await press(page,page.getByRole('link').filter({hasText:'阅读记忆的修订'}));const detail=page.getByRole('dialog',{name:'记忆详情',exact:true});await press(page,detail.getByRole('tab',{name:'修订记录',exact:true}));await expect(detail.locator('.lp-history-item').first()).toBeVisible();await page.goBack();
 await press(page,page.getByRole('link',{name:'返回数据工具',exact:true}));await expect(page).toHaveURL(/\/data$/);await press(page,page.getByRole('link',{name:'角色生活恢复说明 →',exact:true}));await expect(page.getByTestId('domain-workspace').getByRole('heading',{name:'角色时间线回档',exact:true})).toBeVisible();
 const read=(await app.traffic()).filter(row=>row.path==='/api/data/revisions').find(row=>row.query?.objectId===fid+'-memory-one');expect(read?.query).toMatchObject({kind:'memory',fluctlightId:fid,objectId:fid+'-memory-one',q:'阅读'});
});
