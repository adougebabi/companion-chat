// Public definition packs for isolated browser verification. Follows the
// resource_packs.go wire format; importing creates independent saved drafts.
import {createHash} from 'node:crypto';
import {isDeepStrictEqual} from 'node:util';
const clone=value=>structuredClone(value),schema='fluctlight-resource-pack.v1';
const escapeJSON=text=>text.replace(/[<>&\u2028\u2029]/g,char=>'\\u'+char.charCodeAt(0).toString(16).padStart(4,'0'));
const canonical=value=>Array.isArray(value)?'['+value.map(item=>canonical(item)??'null').join(',')+']':value&&typeof value==='object'?'{'+Object.keys(value).filter(key=>value[key]!==undefined).sort((a,b)=>Buffer.compare(Buffer.from(a),Buffer.from(b))).map(key=>escapeJSON(JSON.stringify(key))+':'+canonical(value[key])).join(',')+'}':value===undefined?undefined:escapeJSON(JSON.stringify(value));
export function resourcePackChecksum(value){return createHash('sha256').update(canonical(value)).digest('hex');}
const signed=value=>({...value,checksum:resourcePackChecksum(value)}),entryKey=(id,source,version)=>id+'@'+source+':'+version;
const allowedKinds=new Set(['world','character_template','place','item','outfit','npc','event_template','persona_fragment','visual_style']);
export function resourcePackJourneyFixture({owner,date,studio,groups,configuration}){
 const packs=new Map(),receipts=new Map();let serial=0;
 function validate(pack){
  const invalid=(path,message)=>({error:{code:'resource_pack_invalid',message,details:{path}},status:422});
  if(!pack||pack.schema!==schema||Object.keys(pack).some(key=>!['schema','created_at','resources','groups','preferences','checksum'].includes(key)))return invalid('/schema','需要当前版本的公开定义包');
  if(Buffer.byteLength(canonical(pack))>3*1024*1024)return invalid('/','配置包超过3MiB');
  const forbidden=new Set(['password','apikey','secret','secrets','credential','credentials','ciphertext','nonce','accesstoken','refreshtoken','authorization','cookie','settingskey','servicekey','assetid','grantid','mediascope','owneractorid','fluctlightid','actoruserid','actorselfid','conversationid','memories','conversations','innerstate','lifefacts','schedules','moments']);
  function sensitive(value){return value&&typeof value==='object'&&Object.entries(value).some(([key,child])=>forbidden.has(key.toLowerCase().replaceAll('_',''))||sensitive(child));}
  if(sensitive(pack))return invalid('/','公开定义包不能包含凭据、媒体授权或运行事实字段');
  if(!Number.isFinite(Date.parse(pack.created_at)))return invalid('/created_at','缺少有效导出时间');
  const {checksum,...unsigned}=pack;if(checksum!==resourcePackChecksum(unsigned))return invalid('/checksum','配置包摘要不匹配；草稿已保留，请重新导出');
  if(!Array.isArray(pack.resources)||!Array.isArray(pack.groups)||!pack.preferences||typeof pack.preferences!=='object')return invalid('/resources','公开定义列表格式错误');
  if(pack.groups.length>200||pack.groups.some(row=>!row||Object.keys(row).some(key=>key!=='name')||typeof row.name!=='string'||!row.name.trim()))return invalid('/groups','分组只能包含名称建议，不迁移运行成员');
  if(Object.keys(pack.preferences).some(key=>key!=='product.notifications'))return invalid('/preferences','公开包只包含受支持的产品偏好');
  const notifications=pack.preferences['product.notifications'];if(notifications&&(typeof notifications!=='object'||Object.entries(notifications).some(([key,value])=>!['messages','goals','media'].includes(key)||typeof value!=='boolean')))return invalid('/preferences','通知偏好必须保留明确布尔值');
  const entries=new Map(),published=new Map();
  for(const [index,entry]of pack.resources.entries()){
   const path='/resources/'+index;if(!entry||Object.keys(entry).some(key=>!['key','source_resource_id','source','source_version','source_revision','kind','name','body','checksum'].includes(key))||!entry.source_resource_id||!entry.source_version||!['draft','published'].includes(entry.source)||entry.key!==entryKey(entry.source_resource_id,entry.source,entry.source_version)||entries.has(entry.key)||!Number.isSafeInteger(entry.source_revision)||entry.source_revision<1||!allowedKinds.has(entry.kind)||!entry.name?.trim()||!entry.body||typeof entry.body!=='object'||Array.isArray(entry.body))return invalid(path,'资源身份、来源或定义格式错误');
   const {checksum,...unsigned}=entry;if(checksum!==resourcePackChecksum(unsigned))return invalid(path+'/checksum','资源内容摘要不匹配');entries.set(entry.key,entry);if(entry.source==='published')published.set(entry.source_resource_id+':'+entry.source_version,entry.key);
  }
  const order=[],seen=new Set(),visiting=new Set();let missing='';
  function visit(key){if(seen.has(key))return;if(visiting.has(key)){missing='资源引用形成循环';return;}visiting.add(key);const entry=entries.get(key);if(entry.kind==='outfit')for(const member of entry.body.members||[]){const dependency=published.get(member.resource_id+':'+member.resource_version);if(!dependency){missing='缺少套装成员的精确发布定义';return;}visit(dependency);}visiting.delete(key);seen.add(key);order.push(key);}
  for(const key of entries.keys())visit(key);if(missing)return invalid('/resources',missing);
  return {value:{valid:true,schema,digest:checksum,entries:[...entries.values()].map(entry=>({entry_key:entry.key,kind:entry.kind,name:entry.name})),publish_order:order,external_bindings:[],semantics:'创建独立草稿；发布与应用、分组和通知偏好分别明确确认。'}};
 }
 function exportPack(id){
  const state=studio();if(!state)return {error:{code:'resource_pack_unavailable',message:'设定目录暂未读到'},status:503};const entries=new Map();
  function add(record,source='draft',version=record.draft_version){
   const key=entryKey(record.id,source,version);if(entries.has(key))return true;
   const publication=source==='published'?state.publications.get(record.id+':'+version):record;if(!publication)return false;
   entries.set(key,signed({key,source_resource_id:record.id,source,source_version:version,source_revision:record.revision,kind:publication.kind,name:publication.name,body:clone(publication.body)}));
   if(publication.kind==='outfit')for(const member of publication.body.members||[]){const child=state.resources.get(member.resource_id);if(!child||!add(child,'published',member.resource_version))return false;}return true;
  }
  const selected=id?[state.resources.get(id)]:[...state.resources.values()].filter(row=>row.status!=='archived');if(selected.some(row=>!row))return {error:{code:'not_found',message:'指定作品不存在'},status:404};
  for(const row of selected)if(!add(row))return {error:{code:'resource_pack_dependency_missing',message:'定义依赖尚未完整读取'},status:422};
  const notifications=configuration()?.effective_values?.['product.notifications'];
  const pack=signed({schema,created_at:date,resources:[...entries.values()],groups:groups().filter(row=>row.name).map(row=>({name:row.name})),preferences:notifications?{'product.notifications':clone(notifications)}:{}}),checked=validate(pack);return checked.error?checked:{value:{pack,validation:checked.value,scope:'saved-definition',available:true,complete:true}};
 }
 return {packs,receipts,validate,exportPack,handler({path,method,body={},url,json,res}){
  if(!path.startsWith('/api/studio/packs'))return false;const send=(value,status=200)=>{json(res,clone(value),status);return true;},error=(code,message,status=409)=>send({code,message},status);
  if(path==='/api/studio/packs/export'&&method==='GET'){const result=exportPack(url.searchParams.get('resourceId'));return send(result.error||result.value,result.status||200);}
  if(path==='/api/studio/packs/validate'&&method==='POST'){const result=validate(body.pack);return send(result.error||result.value,result.status||200);}
  const key=owner+':'+body.idempotencyKey,prior=receipts.get(key),fingerprint={path,body};if(method!=='GET'&&prior)return isDeepStrictEqual(prior.fingerprint,fingerprint)?send(prior.value):error('idempotency_conflict','原身份已用于不同内容');
  const commit=value=>{receipts.set(key,{fingerprint:clone(fingerprint),value:clone(value)});return send(value);};
  if(path==='/api/studio/packs'&&method==='POST'){
   if(!body.idempotencyKey||!body.reason?.trim())return error('invalid_request','请保留原身份并填写导入理由',422);const checked=validate(body.pack);if(checked.error)return send(checked.error,checked.status);if(body.expectedDigest!==checked.value.digest)return error('revision_conflict','待导入内容与已核对的包不同');
   const state=studio();if(!state)return error('resource_pack_unavailable','创作目录暂不可读取',503);const id='journey-pack-'+ ++serial,ids=new Map(body.pack.resources.map(entry=>[entry.key,'journey-imported-resource-'+ ++serial])),published=new Map(body.pack.resources.filter(entry=>entry.source==='published').map(entry=>[entry.source_resource_id+':'+entry.source_version,entry.key])),mapping=[];
   for(const entry of body.pack.resources){const resourceId=ids.get(entry.key),definition=clone(entry.body);if(entry.kind==='outfit')definition.members=definition.members.map(member=>({resource_id:ids.get(published.get(member.resource_id+':'+member.resource_version)),resource_version:'1'}));const resource={id:resourceId,kind:entry.kind,name:entry.name,body:definition,status:'draft',revision:1,draft_version:'1',published_version:null,referenced_by:[],tags:[],versions:[{version:'1',created_at:date}],created_at:date,updated_at:date,pack_source:{pack_id:id,pack_digest:checked.value.digest,entry_key:entry.key,source_resource_id:entry.source_resource_id,source_version:entry.source_version,source:entry.source,definition_checksum:entry.checksum}};state.resources.set(resourceId,resource);mapping.push({entry_key:entry.key,resource_id:resourceId,version:'1',kind:entry.kind,name:entry.name,status:'draft'});}
   const pack={id,revision:1,created_at:date,schema,digest:checked.value.digest,resource_versions:mapping,groups:clone(body.pack.groups),adopted_groups:{},preferences:clone(body.pack.preferences),publish_order:checked.value.publish_order,external_bindings:checked.value.external_bindings,life_write:false};packs.set(id,pack);return commit({id,pack_id:id,status:'draft',resource_versions:mapping,digest:pack.digest,life_write:false,published:false,validation:checked.value});
  }
  const match=path.match(/^\/api\/studio\/packs\/([^/]+)(?:\/groups\/(\d+)\/adopt)?$/);if(!match)return false;const pack=packs.get(decodeURIComponent(match[1]));if(!pack)return error('not_found','原导入包不存在',404);if(method==='GET')return send(pack);
  if(match[2]!==undefined&&method==='POST'){
   if(!body.idempotencyKey||!body.name?.trim()||!body.reason?.trim())return error('invalid_request','请填写分组名称和采用理由',422);if(body.expectedRevision!==pack.revision)return error('revision_conflict','导入建议版本已变化');const index=Number(match[2]),source=pack.groups[index];if(!source)return error('not_found','包内没有这项分组建议',404);
   let group=groups().find(row=>row.name===body.name),reused=!!group;if(!group){group={id:'journey-imported-group-'+ ++serial,name:body.name,actor_ids:[]};groups().push(group);}pack.revision++;const value={id:group.id,name:group.name,source_name:source.name,reused_existing:reused,members_moved:false,pack_revision:pack.revision};pack.adopted_groups[index]=clone(value);return commit(value);
  }
  return false;
 }};
}
