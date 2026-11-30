// Simulated maintenance only. Artifacts and isolated targets are immutable
// copies of the supplied in-memory workspace; no database/container is used.
import {createHash} from 'node:crypto';
import {isDeepStrictEqual} from 'node:util';
const clone=value=>structuredClone(value);
function plain(value){if(value instanceof Map)return [...value].map(([key,row])=>[key,plain(row)]);if(value instanceof Uint8Array)return {bytes:value.byteLength,sha256:createHash('sha256').update(value).digest('hex')};if(Array.isArray(value))return value.map(plain);if(value&&typeof value==='object')return Object.fromEntries(Object.entries(value).map(([key,row])=>[key,plain(row)]));return value;}
const digest=value=>createHash('sha256').update(JSON.stringify(plain(value))).digest('hex');
export function businessBackupJourneyFixture({owner,date,workspaceSnapshot,scenario='normal'}){
 const jobs=new Map(),artifacts=new Map(),targets=new Map(),reserved=new Set(),receipts=new Map(),reads=new Map(),hold=new Set(['backup-queued']);let serial=0,seeded=false;
 const make=(id,kind,status)=>({id,kind,source_backup_id:null,target_name:null,status,revision:2,attempt:1,reason:'隔离维护样本',stage:status==='completed'?'backup_verified':'awaiting_maintenance_operator',result:{},steps:[],error_code:status==='failed'?'fixture_operator_failed':null,created_at:date,started_at:status==='queued'?null:date,finished_at:['completed','failed'].includes(status)?date:null});
 function artifact(job){const snapshot=clone(workspaceSnapshot()),id='fixture-artifact-'+job.id+'-'+job.attempt,value={id,source_job_id:job.id,snapshot,checksum:digest(snapshot)};artifacts.set(id,value);job.result={restorable:true,artifact_id:id,manifest:{checksum:value.checksum,format:'isolated-workspace-fixture.v1'},isolated_fixture:true};return value;}
 function seed(){if(seeded)return;seeded=true;for(const status of ['completed','failed','queued'])jobs.set('backup-'+status,make('backup-'+status,'backup',status));artifact(jobs.get('backup-completed'));
  const failed=make('restore-failed','restore','failed');failed.source_backup_id='backup-completed';failed.target_name='fluctlight_restore_failed01';jobs.set(failed.id,failed);reserved.add(failed.target_name);targets.set(failed.target_name,{job_id:failed.id,complete:false,contents:{fixture_partial:true}});
 }
 function observe(job){
  if(hold.has(job.id)||!['queued','running'].includes(job.status))return;
  const count=(reads.get(job.id)||0)+1;reads.set(job.id,count);if(count<2)return;
  if(count===2){job.status='running';job.stage=job.kind==='backup'?'checking_source':'restoring_isolated_target';job.started_at=date;job.revision++;job.steps.push({stage:job.stage,status:'completed',at:date});return;}
  const source=job.kind==='restore'?jobs.get(job.source_backup_id):null,stored=source&&artifacts.get(source.result.artifact_id);
  if(job.kind==='restore'&&(!stored||scenario==='restore-failure-once'&&job.attempt===1)){
   job.status='failed';job.stage='isolated_restore_failed';job.error_code='fixture_restore_failed';targets.set(job.target_name,{job_id:job.id,complete:false,contents:{fixture_partial:true}});
  }else{
   if(job.kind==='backup')artifact(job);
   else{const contents=clone(stored.snapshot);targets.set(job.target_name,{job_id:job.id,complete:true,contents,checksum:digest(contents)});job.result={restore_comparison_verified:targets.get(job.target_name).checksum===stored.checksum,source_backup_id:source.id,artifact_id:stored.id,target_name:job.target_name,isolated_fixture:true};source.result.restore_comparison_verified=true;source.result.last_restore_job_id=job.id;source.revision++;}
   job.status='completed';job.stage=job.kind==='backup'?'backup_verified':'isolated_restore_verified';job.error_code=null;
  }
  job.finished_at=date;job.revision++;job.steps.push({stage:job.stage,status:job.status,at:date});
 }
 return {jobs,artifacts,targets,receipts,handler({path,method,body={},url,json,res}){
  if(!path.startsWith('/api/ops/backups')&&path!=='/fixture/backups/status')return false;seed();const send=(value,status=200)=>{json(res,clone(value),status);return true;},error=(code,message,status=409)=>send({code,message},status);
  if(path==='/fixture/backups/status')return send({jobs:[...jobs.values()],artifacts:[...artifacts.values()],targets:[...targets]});
  const match=path.match(/^\/api\/ops\/backups(?:\/([^/]+)(?:\/(cancel|retry|restore))?)?$/);if(!match)return false;const id=match[1]?decodeURIComponent(match[1]):'',action=match[2]||'create';
  if(method==='GET'){if(!id)return send({items:[...jobs.values()],next_cursor:'',strategy:'isolated-fixture-artifact',execution:'simulated-maintenance',maintenance_required:true});const job=jobs.get(id);if(!job)return error('not_found','原维护任务不存在',404);observe(job);return send(job);}
  if(method!=='POST')return false;
  const key=owner+':'+body.idempotencyKey,prior=receipts.get(key),fingerprint={path,body};if(prior)return isDeepStrictEqual(prior.fingerprint,fingerprint)?send(prior.value):error('idempotency_conflict','原维护身份已用于不同输入');
  if(!body.idempotencyKey||!body.reason?.trim())return error('invalid_request','请填写维护理由并保留原身份',422);
  const accepted=value=>{receipts.set(key,{fingerprint:clone(fingerprint),value:clone(value)});return send(value);};
  const source=id&&jobs.get(id);if(id&&!source)return error('not_found','原维护任务不存在',404);if(source&&(!Number.isSafeInteger(body.expectedRevision)||body.expectedRevision!==source.revision))return error('revision_conflict','维护任务版本已经变化，请先核对');
  const targetValid=()=>typeof body.targetName==='string'&&/^fluctlight_restore_[a-z0-9]{8,32}$/.test(body.targetName)&&!reserved.has(body.targetName);
  if(action==='create'&&!id){const job=make('backup-created-'+ ++serial,'backup','queued');Object.assign(job,{revision:1,reason:body.reason});jobs.set(job.id,job);return accepted({id:job.id,kind:job.kind,status:job.status,revision:job.revision,stage:job.stage,accepted:true});}
  if(action==='restore'){
   if(source.kind!=='backup'||source.status!=='completed'||!source.result.restorable||!artifacts.has(source.result.artifact_id))return error('invalid_request','只有完整核验的原备份能创建隔离恢复',422);if(body.confirm!==true||!targetValid())return error('invalid_request','必须明确指定全新的隔离目标',422);
   const job=make('restore-created-'+ ++serial,'restore','queued');Object.assign(job,{revision:1,source_backup_id:source.id,target_name:body.targetName,reason:body.reason});reserved.add(body.targetName);jobs.set(job.id,job);return accepted({id:job.id,kind:job.kind,status:job.status,revision:job.revision,stage:job.stage,accepted:true});
  }
  if(action==='cancel'){
   if(source.status!=='queued')return error('invalid_request','只能取消尚未开始的维护任务',422);source.status='cancelled';source.revision++;source.finished_at=date;source.reason=body.reason;return accepted({id:source.id,kind:source.kind,status:source.status,revision:source.revision});
  }
  if(action==='retry'){
   if(source.status!=='failed')return error('invalid_request','只能明确重试已失败的维护任务',422);if(source.kind==='restore'){if(!targetValid())return error('invalid_request','失败恢复必须使用全新的隔离目标，旧目标保留',422);reserved.add(body.targetName);source.target_name=body.targetName;}else if(body.targetName!==undefined)return error('invalid_request','备份重试不接受隔离目标',422);
   source.status='queued';source.revision++;source.attempt++;source.started_at=source.finished_at=null;source.stage='awaiting_maintenance_operator';source.error_code=null;source.reason=body.reason;reads.delete(source.id);return accepted({id:source.id,kind:source.kind,status:source.status,revision:source.revision});
  }
  return false;
 }};
}
