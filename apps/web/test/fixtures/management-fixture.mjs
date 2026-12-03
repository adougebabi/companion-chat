// Group 16 fixture. Loopback-only server consumes this; never imported by product.
export function managementFixture({owner,fid,date,scenario='normal',journeys=false}){
 const calls=[],read=new Set(),receipts=new Map(),jobs=new Map();let pendingReads=0,authenticated=false,unknownImport=false;const adopted={};
 const config={effective_values:{},endpoints:scenario==='empty'?[]:[{id:'fixture-model',kind:'openai-compatible',base_url:'http://fixture-model.invalid/v1',secret_configured:false}],bindings:scenario==='empty'?[]:[{role:'generic_llm',endpoint_id:'fixture-model',model_id:'fixture-model',timeout_seconds:120}],versions:{'endpoint:fixture-model':1,'binding:generic_llm':1}};
 if(journeys&&scenario!=='empty'){
  const points=Object.fromEntries(['world.event.admit','context.select','goal.completion_check','goal.replenish_plan','media.capture_plan','media.subject_route','media.view_plan','persona.switch','runtime.reflection','runtime.wakeup','tools.select'].map(key=>[key,true]));
  Object.assign(config.effective_values,{
   'plugins.domains':{image:true,moment:true},
   'conversation.reply':{mode:'direct',expression_version:'fact-only-reply.v8',temperature:.6,top_p:1,timeout_seconds:120,concurrency:1,retry_limit:1,max_action_handoffs:1,failure_policy:'error'},
   'vision.understanding':{enabled:true,model_ref:'vision_understanding'},
   'media.comfyui':{baseUrl:'http://fixture-image.invalid',generation_timeout_seconds:120,workflow:{'1':{class_type:'CLIPTextEncode',inputs:{text:'{{prompt}}'}}},custom_preserved:{owner:'fixture'}},
   'product.autonomy':{mode:'active',allowed_actions:['proactive_message','moment'],confirm_action_types:[],budget_remaining:1000,concurrency_limit:1,cooldown_seconds:60,outreach_paused:false,notifications_muted:false,quiet_hours:{start:'22:00',end:'08:00',timezone:'Asia/Shanghai',days:[1,2,3,4,5]},custom_preserved:'keep'},
   'product.wakeup':{enabled:true,interval_seconds:600},'product.summary':{interval_seconds:360,max_runes:2048},'product.goal_retry':{max_attempts:3,base_seconds:60,max_seconds:3600},
   'llm.queue':{generated_concurrency:1,embedding_concurrency:1},'product.notifications':{messages:true,goals:true,media:true},
   system_one:{enabled:true,media_enabled:true,endpoint:'http://fixture-system-one.invalid/v1/systemone',points,timeout_ms:1000,budget_ms:2000,concurrency:1,batch_size:4,response_bytes:65536,request_bytes:131072,strategy:'choice_argmax',min_probability:.6,min_margin:.1,max_deferrals:3,deferral_seconds:60,retention_days:7,model:'fixture',model_revision:'fixture-v1'}
  });
  config.value_sources={};for(const key of Object.keys(config.effective_values)){config.versions[key]=1;config.value_sources[key]='stored';}
  config.domain_plugins=[{id:'image',version:'1',enabled:true,health:'not_checked',required_dependencies:['comfyui'],optional_dependencies:[]},{id:'moment',version:'1',enabled:true,health:'not_checked',required_dependencies:[],optional_dependencies:['image']}];
  config.agent_model_routes=[{key:'agent:reflection:reflection_proposal_v2',agent_id:'reflection',variant:'reflection_proposal_v2',writable:true,source:'default',state:'configured',model_id:'fixture-model'}];
 }
 const clone=value=>JSON.parse(JSON.stringify(value));
 function refreshConfiguration(){
  for(const plugin of config.domain_plugins||[])plugin.enabled=config.effective_values['plugins.domains'][plugin.id];
  for(const route of config.agent_model_routes||[]){const explicit=config.bindings.find(row=>row.role===route.key),binding=explicit||config.bindings.find(row=>row.role==='generic_llm');Object.assign(route,{source:explicit?'variant':'default',state:binding?'configured':'unconfigured',model_id:binding?.model_id||'',endpoint_id:binding?.endpoint_id||''});}
 }
 function configurationRequest({path,method,body,url,json,res}){
  if(!journeys)return false;
  const send=(value,status=200)=>{json(res,clone(value),status);return true;};
  if(path==='/api/configuration-catalog'&&scenario!=='failure'&&scenario!=='loading'){refreshConfiguration();return send(config);}
  if(path==='/api/settings/moment/test-health'&&method==='POST')return send({state:'ready',config_version:config.versions['plugins.domains'],plugin_enabled:config.effective_values['plugins.domains'].moment,registry_checked:true,data_read_tested:true,publication_tested:false,model_tested:false});
  if(path==='/api/settings/media/test-connection'&&method==='POST')return send({state:'reachable',config_version:config.versions['media.comfyui'],generation_tested:false});
  if(path.startsWith('/api/configuration-commands/')){
   const key=url.searchParams.get('key')||body.key,record=receipts.get(key);
   if(path==='/api/configuration-commands/cancel-unaccepted'&&method==='POST'){
    if(!key)return send({code:'configuration_key_required',message:'缺少原配置提交身份'},422);
    if(record)return send(record.receipt);
    const receipt={status:'cancelled',applied_versions:{}};receipts.set(key,{path:null,request:null,receipt});return send(receipt);
   }
   if(path==='/api/configuration-commands/by-key'&&method==='GET'||path==='/api/configuration-commands/recover'&&method==='POST')return record?send(record.receipt):send({code:'configuration_command_not_found',message:'原配置提交尚未受理'},404);
   return false;
  }
  if(method==='GET'||!['/api/providers/endpoints','/api/providers/roles','/api/settings'].includes(path))return false;
  if(method!=='PUT')return send({code:'configuration_method_invalid',message:'配置写入需要 PUT'},405);
  calls.push({path,method,body:clone(body)});
  const key=body.idempotencyKey,previous=receipts.get(key),request=JSON.stringify(body);
  if(previous)return previous.receipt.status==='cancelled'?send({code:'configuration_command_cancelled',message:'原提交已经取消',details:{configuration_admission:'rejected'}},409):previous.path===path&&previous.request===request?send(previous.receipt):send({code:'configuration_idempotency_conflict',message:'原提交身份与输入不一致'},409);
  if(!key)return send({code:'idempotency_key_required',message:'配置提交需要原始身份'},422);
  const required=path==='/api/settings'?Object.keys(body.values||{}):path.endsWith('/endpoints')?['endpoint:'+body.endpointId,...Object.keys(body.secrets||{}).map(name=>'secret:'+name),...(body.clearSecrets||[]).map(name=>'secret:'+name)]:['binding:'+body.role,...body.clearOverride?[]:['endpoint:'+body.endpointId]];
  if(!body.expectedVersions||typeof body.expectedVersions!=='object'||Array.isArray(body.expectedVersions)||!required.length||required.some(name=>!Object.hasOwn(body.expectedVersions,name)||!Number.isSafeInteger(body.expectedVersions[name])||body.expectedVersions[name]<0))return send({code:'configuration_versions_required',message:'缺少完整的配置版本基线',details:{configuration_admission:'rejected'}},422);
  for(const [name,version]of Object.entries(body.expectedVersions||{}))if(version!==(config.versions[name]||0))return send({code:'configuration_version_conflict',message:'配置版本已经变化',details:{configuration_admission:'rejected'}},409);
  const bump=name=>config.versions[name]=(config.versions[name]||0)+1;
  if(path==='/api/providers/endpoints'){
   config.endpoints=config.endpoints.filter(e=>e.id!==body.endpointId).concat({id:body.endpointId,kind:body.kind,base_url:body.baseUrl,secret_configured:!!body.secrets&&Object.values(body.secrets).some(Boolean)});
   bump('endpoint:'+body.endpointId);
   for(const name of [...Object.keys(body.secrets||{}),...(body.clearSecrets||[])])bump('secret:'+name);
   for(const row of config.bindings.filter(b=>b.endpoint_id===body.endpointId))bump('binding:'+row.role);
   config.bindings=config.bindings.filter(b=>b.endpoint_id!==body.endpointId);
  }else if(path==='/api/providers/roles'){
   const prior=config.bindings.find(b=>b.role===body.role);config.bindings=config.bindings.filter(b=>b.role!==body.role);
   if(!body.clearOverride)config.bindings.push({role:body.role,endpoint_id:body.endpointId,model_id:body.modelId,timeout_seconds:body.timeoutSeconds,temperature:Object.hasOwn(body,'temperature')?body.temperature:prior?.temperature??null,top_p:Object.hasOwn(body,'topP')?body.topP:prior?.top_p??null});
   bump('binding:'+body.role);
  }else for(const [name,value]of Object.entries(body.values||{})){config.effective_values[name]=clone(value);config.value_sources[name]='stored';bump(name);}
  refreshConfiguration();const receipt={status:'applied',applied_versions:clone(config.versions)};receipts.set(key,{path,request,receipt});return send(receipt);
 }
 const notices=[{id:'inbox-fixture-one',fluctlight_id:fid,title:'日常准备需要继续',body:'图片准备暂时中断，可以查看原任务与真实恢复方式。',link:'/diag/task/task-fixture',created_at:date},{id:'inbox-fixture-two',fluctlight_id:fid,title:'新的生活近况',body:'这是一条来自隔离验收环境的通知，标为已读不会处理其他事项。',link:'/c/'+fid+'/chat',created_at:date}];
 return {calls,configuration:()=>clone(config),async handler({path,method,body,url,json,res}){
  if(configurationRequest({path,method,body,url,json,res}))return true;
  if(path==='/api/owner-requests/request-missing'&&method==='GET'){json(res,{code:'owner_request_not_found',message:'这条请求记录不存在'},404);return true;}
  if(path==='/fixture/management-scenario'){scenario=url.searchParams.get('value')||'normal';if(scenario.startsWith('auth'))authenticated=false;json(res,{scenario,calls});return true;}
  if(scenario.startsWith('auth')&&path==='/auth/session'){json(res,authenticated?{authenticated:true,actorId:owner}:{authenticated:false});return true;}
  if(scenario.startsWith('auth')&&path==='/auth/setup-status'){if(scenario==='auth-loading')await new Promise(r=>setTimeout(r,2000));if(scenario==='auth-read-failure'){json(res,{message:'隔离账户状态读取失败'},503);return true;}json(res,{setupAvailable:scenario==='auth-setup'});return true;}
  if(scenario.startsWith('auth')&&['/auth/login','/auth/setup'].includes(path)){calls.push({path,method,credential_fields:Object.keys(body)});if(scenario==='auth-failure'){json(res,{error:'隔离样本：密码未被接受'},401);return true;}if(scenario==='auth-loading')await new Promise(r=>setTimeout(r,1800));authenticated=true;json(res,{authenticated:true,actorId:owner});return true;}
  if(path==='/auth/logout'&&method==='POST'){authenticated=false;scenario='auth-login';json(res,{});return true;}
  if(path.startsWith('/api/ops/backups')){if(scenario==='loading')await new Promise(r=>setTimeout(r,1800));if(scenario==='failure'){json(res,{message:'隔离备份来源读取失败'},503);return true;}const parts=path.split('/'),id=parts[4];if(method==='POST'){let job=id?jobs.get(id):null;const action=parts[5]||'create';if(!job)job={id:'backup-created-'+jobs.size,kind:'backup',status:'queued',revision:1,attempt:1,reason:body.reason,stage:'queued',result:{},steps:[],created_at:date};if(action==='restore')job={...job,id:'restore-created-'+jobs.size,kind:'restore',source_backup_id:id,status:'queued',target_name:body.targetName,revision:1,stage:'queued',result:{},steps:[],started_at:null,finished_at:null};if(action==='cancel')job={...job,status:'cancelled',revision:job.revision+1};if(action==='retry')job={...job,status:'queued',attempt:job.attempt+1,revision:job.revision+1};jobs.set(job.id,job);calls.push({path,method,body});json(res,job);return true;}if(!jobs.size&&scenario!=='empty'){for(const [i,status] of ['completed','failed','queued'].entries())jobs.set('backup-'+status,{id:'backup-'+status,kind:'backup',source_backup_id:null,target_name:null,status,revision:2,attempt:i+1,reason:'隔离维护样本',stage:status==='completed'?'backup_verified':'queued',result:status==='completed'?{restorable:true}: {},steps:[],created_at:date,started_at:status==='queued'?null:date,finished_at:status==='completed'?date:null});}json(res,id?jobs.get(id):{items:scenario==='empty'?[]:[...jobs.values()],next_cursor:'',maintenance_required:true});return true;}
  if(path.startsWith('/api/studio/packs')){const pack={schema:'fluctlight.resource-pack.v1',created_at:date,checksum:'fixture-checksum',resources:[{key:'resource-fixture',kind:'item',name:'窗边书签',body:{name:'窗边书签',description:'保留的样本定义'}}],groups:[{name:'导入建议分组'}],preferences:{}};const validation={valid:true,schema:pack.schema,digest:'fixture-exact-digest',entries:[{entry_key:'resource-fixture',kind:'item',name:'窗边书签'}],publish_order:['resource-fixture'],external_bindings:[],semantics:'仅创建独立定义草稿，不发布、不应用、不覆盖生活数据。'};if(scenario==='failure'){json(res,{message:'隔离资源包校验失败'},503);return true;}if(scenario==='loading')await new Promise(r=>setTimeout(r,1500));if(path.endsWith('/export')){json(res,{pack,validation,complete:true,available:true,scope:'saved-definition'});return true;}if(path.endsWith('/validate')){json(res,validation);return true;}if(path==='/api/studio/packs'&&method==='POST'){calls.push({path,method,body});if(scenario==='unknown-import'&&!unknownImport){unknownImport=true;json(res,{message:'隔离样本：原导入结果暂未确认'},503);return true;}json(res,{pack_id:'pack-fixture',status:'imported',resource_versions:[{resource_id:'resource-fixture',version:'draft:1'}],digest:validation.digest,life_write:false,published:false});return true;}if(path.includes('/groups/')){calls.push({path,method,body});adopted[path.split('/')[6]]={id:'group-imported',name:body.name};json(res,adopted[path.split('/')[6]]);return true;}json(res,{id:'pack-fixture',revision:1,digest:validation.digest,created_at:date,resource_versions:[{entry_key:'resource-fixture',resource_id:'resource-fixture',version:'draft:1',kind:'item',name:'窗边书签'}],groups:pack.groups,adopted_groups:adopted,preferences:{},publish_order:validation.publish_order,external_bindings:[]});return true;}
  if(path==='/api/data/revisions'){
   const rows=journeys?[{kind:'memory',id:fid+'-memory-one',fluctlight_id:fid,title:'阅读记忆的修订',updated_at:date,href:'/c/'+fid+'/growth/memory/'+fid+'-memory-one'},{kind:'relationship',id:fid+'-owner-relation',fluctlight_id:fid,title:'朋友关系的修订',updated_at:date,href:'/c/'+fid+'/people/relation/'+fid+'-owner-relation'}]:[];
   const filtered=rows.filter(row=>(!url.searchParams.get('kind')||row.kind===url.searchParams.get('kind'))&&(!url.searchParams.get('fluctlightId')||row.fluctlight_id===url.searchParams.get('fluctlightId'))&&(!url.searchParams.get('objectId')||row.id===url.searchParams.get('objectId'))&&(!url.searchParams.get('q')||row.title.includes(url.searchParams.get('q'))));
   const at=url.searchParams.get('cursor')==='revisions:1'?1:0;json(res,{items:filtered.slice(at,at+1),next_cursor:filtered.length>at+1?'revisions:1':''});return true;
  }
  if(path.startsWith('/api/diagnostics/tasks/')){if(scenario==='loading')await new Promise(r=>setTimeout(r,1800));if(scenario==='failure'){json(res,{message:'隔离任务详情读取失败'},503);return true;}json(res,{task_id:'task-fixture',workflow_id:'workflow-fixture',fluctlight_id:fid,kind:'visual_identity.prepare',status:'failed',runs:2,created_at:date,started_at:date,completed_at:date,source:{last_error:'隔离样本：服务连接暂不可用'},steps:scenario==='empty'?[]:[{id:'s1',name:'确认角色资料',status:'completed',at:date},{id:'s2',name:'准备图片',status:'failed',reason_code:'provider_unavailable',at:date}],has_more_steps:false});return true;}
  if(path.startsWith('/api/workflow-controls/')){if(method==='GET'){json(res,path.endsWith('/history')?{items:[{id:4,type:'ActivityTaskCompleted',at:date,resettable:true,details:{result:'已确认资料'}}],next_cursor:''}:{intent:{id:'task-fixture',status:'failed',revision:3},runtime:{run_id:'run-fixture',status:'failed'},runtime_state:'available',allowed_actions:scenario==='empty'?[]:['restart','reset'],commands:[],control_semantics:'沿用原任务输入。提交后读取实际执行状态。'});return true;}calls.push({path,method,body});json(res,{status:'accepted'});return true;}
  if(path.startsWith('/api/diagnostic-records/')){if(scenario==='loading')await new Promise(r=>setTimeout(r,1500));if(scenario==='failure'){json(res,{message:'隔离调用列表读取失败'},503);return true;}const kind=decodeURIComponent(path.split('/')[3]);const row={kind,ref:kind+'-fixture',occurred_at:date,data:{id:'task-fixture',intent_type:'visual_identity.prepare',fluctlight_id:fid,status:'failed',created_at:date,started_at:date,completed_at:date,model_id:'fixture-model',binding_role:'generic_llm',scenario:'wake_up',error_code:'provider_request_failed',prompt:[{role:'user',content:'隔离样本输入'}],response:null}};json(res,path.split('/').length>4?row:{items:scenario==='empty'||!['workflow-intents','model-runs'].includes(kind)?[]:[row],next_cursor:''});return true;}
  if(path==='/api/configuration-catalog'){if(scenario==='loading')await new Promise(r=>setTimeout(r,2000));if(scenario==='failure'){json(res,{message:'隔离配置读取失败'},503);return true;}json(res,config);return true;}
  if(path.startsWith('/api/configuration-commands/')){json(res,receipts.get(url.searchParams.get('key')||body.key)||{status:'applied',applied_versions:config.versions});return true;}
  if((path==='/api/providers/endpoints'||path==='/api/providers/roles'||path==='/api/settings')&&method!=='GET'){const key=body.idempotencyKey;calls.push({path,method,body});if(path.endsWith('/endpoints')){config.endpoints=config.endpoints.filter(e=>e.id!==body.endpointId).concat({id:body.endpointId,kind:body.kind,base_url:body.baseUrl,secret_configured:false});config.bindings=config.bindings.filter(b=>b.endpoint_id!==body.endpointId);}else if(path.endsWith('/roles'))config.bindings=config.bindings.filter(b=>b.role!==body.role).concat({role:body.role,endpoint_id:body.endpointId,model_id:body.modelId,timeout_seconds:body.timeoutSeconds});else Object.assign(config.effective_values,body.values||{});const receipt={status:'applied',applied_versions:config.versions};receipts.set(key,receipt);json(res,receipt);return true;}
  if(!path.startsWith('/api/notifications')&&!path.startsWith('/api/pending'))return false;
  calls.push({path,method,body,query:Object.fromEntries(url.searchParams)});
  if(scenario==='loading')await new Promise(resolve=>setTimeout(resolve,2200));
  if(scenario==='failure'&&method==='GET'){json(res,{message:'隔离样本：通知来源读取失败'},503);return true;}
  if(path==='/api/notifications/unread-count'){json(res,{count:notices.filter(n=>!read.has(n.id)).length});return true;}
  if(path==='/api/notifications'&&method==='GET'){json(res,{items:scenario==='empty'?[]:notices.map(n=>({...n,read_at:read.has(n.id)?date:null})),as_of:date,next_cursor:''});return true;}
  if(method==='POST'&&path.includes('/read')){if(path.includes('read-all'))notices.forEach(n=>read.add(n.id));else read.add(decodeURIComponent(path.split('/')[3]));json(res,{});return true;}
  if(path==='/api/pending/count'){json(res,{count:scenario==='empty'?0:2});return true;}
  if(path==='/api/pending'){pendingReads++;json(res,{groups:['capability','persona_proposal','studio_apply','failed_task','owner_request'].filter(kind=>!url.searchParams.get('kind')||url.searchParams.get('kind')===kind).map(kind=>({kind,status:'ok',count:scenario==='empty'?0:kind==='persona_proposal'||kind==='failed_task'?1:0,items:scenario==='empty'?[]:kind==='persona_proposal'?[{id:'proposal-inbox',title:'审阅角色身份提议',fluctlight_id:fid,status:'pending',href:'/diag/pending',created_at:date}]:kind==='failed_task'?[{id:'task-fixture',title:'查看原任务与恢复方式',fluctlight_id:fid,status:'failed',href:'/diag/task/task-fixture',created_at:date}]:[],next_cursor:''}))});return true;}
  return false;
 }};
}
