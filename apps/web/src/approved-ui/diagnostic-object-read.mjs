// Explicit read-only adapters. No dynamic method name supplied by a route.
export const diagnosticObjectKinds = [
 ['character','角色资料','lifeClient','detail',true,false],
 ['goal','目标','lifeClient','goal',true,true],
 ['promise','约定','lifeClient','readPromise',true,true],
 ['schedule-request','日程请求','lifeClient','scheduleRequest',true,true],
 ['memory','记忆','memoryClient','read',true,true],
 ['diary','日记','diaryClient','read',true,true],
 ['reflection','反思','reflectionClient','read',true,true],
 ['self','认识','selfClient','read',true,true],
 ['inventory','衣物与物品','inventoryClient','read',true,true],
 ['outfit','穿搭方案','inventoryClient','outfit',true,true],
 ['world','当前世界与地点人物','studioClient','world',true,false],
 ['world-item','世界物品','mockWorld','item',true,true],
 ['world-event','世界事件','mockWorld','event',true,true],
 ['world-template','世界事件模板','mockWorld','template',true,true],
 ['npc','世界人物','studioClient','npc',true,true],
 ['media','媒体资产','mediaClient','asset',false,true],
 ['studio-resource','创作资源','studioClient','resource',false,true],
 ['studio-job','创作任务','studioClient','job',false,true],
 ['studio-material','创作素材','studioClient','material',false,true],
 ['moment','动态','momentsClient','record',false,true],
 ['resource-pack','导入配置包','dataToolsClient','pack',false,true],
 ['backup','业务备份记录','dataToolsClient','backup',false,true],
 ['goal-history','目标修订历史','lifeClient','goalHistory',true,true,{page:true}],
 ['goal-evidence','目标证据','lifeClient','goalEvidence',true,true,{page:true}],
 ['goal-set','目标规划配置','lifeClient','goalSet',true,false],
 ['goal-planning','目标规划记录','lifeClient','planningHistory',true,false],
 ['memory-revisions','记忆修订历史','memoryClient','revisions',true,true,{page:true}],
 ['memory-sources','记忆来源','memoryClient','sources',true,true,{revision:true,page:true}],
 ['diary-replies','日记留言','diaryClient','replies',true,true,{page:true}],
 ['shared','共同经历','diaryClient','shared',true,false,{page:true}],
 ['self-revisions','认识修订','selfClient','history',true,true,{variant:'revisions',page:true}],
 ['self-reviews','认识复核','selfClient','history',true,true,{variant:'reviews',page:true}],
 ['expression-sources','表达学习来源','selfClient','expressionSources',true,false,{page:true}],
 ['inventory-history','物品修订历史','inventoryClient','history',true,true,{page:true}],
 ['outfit-history','穿搭修订历史','inventoryClient','outfitHistory',true,true,{page:true}],
 ['wearing-history','穿着历史','inventoryClient','wearingHistory',true,false,{page:true}],
 ['world-template-runs','事件模板执行','mockWorld','eventRuns',true,true,{page:true}],
 ['studio-versions','创作资源版本','studioClient','versions',false,true,{pageOptions:true}],
 ['studio-material-history','创作素材保留历史','studioClient','materialHistory',false,true,{page:true}],
 ['moment-interactions','动态人物互动','momentsClient','npcInteractions',false,true,{page:true}],
 ['moment-comments','动态评论','momentsClient','comments',false,true,{page:true}],

];
export async function readDiagnosticObject(services,kind,{fid='',ref='',cursor='',revision=''}={}){
 const adapter=diagnosticObjectKinds.find(row=>row[0]===kind);
 if(!adapter)throw Error('未支持的业务记录类型。');
 const [,label,service,method,scoped,identified]=adapter;
 if(scoped&&!fid.trim())throw Error('请填写这条记录所属的角色标识。');
 if(identified&&!ref.trim())throw Error('请填写需要核对的记录标识。');
 const args=[...(scoped?[fid]:[]),...(identified?[ref]:[])],options=adapter[6]||{};
 if(options.variant)args.push(options.variant);
 if(options.revision){if(!/^\d+$/.test(String(revision))||!Number.isSafeInteger(Number(revision)))throw Error('请填写需要核对的实际修订序号。');args.push(Number(revision));}
 if(options.page)args.push(cursor);
 if(options.pageOptions)args.push({cursor});
 const value=await services[service][method](...args);
 if(value==null)throw Error(label+'尚未读到。');
 return value;
}
