import {createDomainCommand} from './domain-command.mjs';
import {studioDraftStorage} from '../v3/proto/components/studio-draft-storage.js';
import {zonedInput,zonedInputInstant} from '../v3/zoned-input.mjs';
import {canPromiseAction} from '../approved-ui/promise-presentation.mjs';

const operations=['reschedule','cancel','retry'];
const local=value=>{try{return value?zonedInput(value,'Asia/Shanghai'):'';}catch{return '';}};
const baseKey=(owner,fid,id)=>`fluctlight-studio:${owner}:promise:${JSON.stringify([fid,id])}`;
export const promiseCommandKey=(owner,fid,id)=>id?baseKey(owner,fid,id)+':command':'fluctlight:pending-promise:'+JSON.stringify([owner,fid]);

/** A pending mutation owns its operation as well as its frozen body. */
export function pendingPromiseOperation({owner,fid,id,requested,storage=studioDraftStorage}){
 if(!id)return 'propose';
 const key=promiseCommandKey(owner,fid,id);
 for(const suffix of ['',':outcome']){
  const raw=storage().getItem(key+suffix);if(!raw)continue;
  const row=JSON.parse(raw),value=suffix?row.accepted?.value:row.value;
  if(value&&operations.includes(value.operation))return value.operation;
 }
 return requested;
}

/** Presentation drafts and original command receipts; no cached business state. */
export function createPromiseCommand({owner,fid,mode,promise,client,life,ownerCurrent,canWrite=()=>true,onSaved=()=>{},storage=studioDraftStorage,now=()=>Date.now()}){
 const id=promise?.request_id||'',proposal=mode==='propose',key=promiseCommandKey(owner,fid,id);
 let original=null;
 if(proposal){try{const raw=storage().getItem(key);original=raw?JSON.parse(raw).value:null;}catch{/* The command owner reports unreadable bytes without replacing them. */}}
 const start=original?.startsAt||promise?.window_start||'',end=original?.dueAt||promise?.window_end||'';
 const initial={title:original?.title||promise?.title||'',startsLocal:local(start),dueLocal:local(end),originalStart:start,originalEnd:end,reason:original?.reason||'',revision:promise?.revision};
 const build=draft=>{
  const body={reason:draft.reason.trim()};
  if(proposal||mode==='reschedule'){
   body.dueAt=zonedInputInstant(draft.dueLocal,'Asia/Shanghai',draft.originalEnd);
   if(draft.startsLocal)body.startsAt=zonedInputInstant(draft.startsLocal,'Asia/Shanghai',draft.originalStart);
  }
  // Match the existing proposal channel's field order for unchanged drafts.
  if(proposal)return {title:draft.title.trim(),dueAt:body.dueAt,reason:body.reason,...(body.startsAt?{startsAt:body.startsAt}:{})};
  return {operation:mode,body:{expectedRevision:draft.revision,...body}};
 };
 const checkRecord=record=>{
  if(!record||record.request_id!==id||record.fluctlight_id&&record.fluctlight_id!==fid)throw Error('约定范围不匹配，未采用这次读取。');
  return record;
 };
 return createDomainCommand({
  owner,scope:['promise',fid,id||'new',mode],storage,commandKey:key,
  storageKey:baseKey(owner,fid,id||'new')+':'+mode,initial,ownerCurrent,
  validate:draft=>{
   if(!canWrite())throw Error('当前角色只供阅读，原输入保持。');
   if(!draft.reason.trim()||Array.from(draft.reason.trim()).length>500)throw Error('请填写原因，最多500个字。');
   if(proposal&&(!draft.title.trim()||Array.from(draft.title.trim()).length>2000))throw Error('请填写约定内容，最多2000个字。');
   if(!proposal&&(!Number.isSafeInteger(draft.revision)||draft.revision<0))throw Error('约定版本尚未完整读到，请重新读取。');
   const value=build(draft),body=proposal?value:value.body;
   if(proposal||mode==='reschedule'){
    const due=Date.parse(body.dueAt),start=body.startsAt?Date.parse(body.startsAt):null;
    if(!Number.isFinite(due)||due<=now()||start!==null&&(!Number.isFinite(start)||due<=start))throw Error('请选择未来的履行期限，结束时间须晚于开始。');
   }
  },
  build,
  execute:async(value,idempotencyKey)=>{
   if(!ownerCurrent()||!canWrite())throw Error('角色或登录范围已经变化，请回原范围核对。');
   const result=proposal?await client.proposePromise(fid,{...value,idempotencyKey})
    :value.operation==='reschedule'?await client.reschedulePromise(fid,id,{...value.body,idempotencyKey})
    :operations.includes(value.operation)?await client.promiseCommand(fid,id,value.operation,{...value.body,idempotencyKey})
    :(()=>{throw Error('原约定操作无法识别，未发起新提交。');})();
   if((proposal||value.operation==='reschedule')&&(!result?.request?.id||result.request.fluctlight_id!==fid))throw Error('提交回执范围尚未确认，原身份已保留。');
   if(!proposal&&result?.promise?.request_id&&result.promise.request_id!==id)throw Error('操作回执不属于原约定，原身份已保留。');
   return result;
  },
  readLatest:async draft=>{
   if(!proposal)return checkRecord(await life.readPromise(fid,id));
   if(!draft.lastAcceptedRequestId)throw Error('原提议回执尚未读到，请先核对原提交。');
   const record=await life.readPromise(fid,draft.lastAcceptedRequestId);
   if(record.request_id!==draft.lastAcceptedRequestId)throw Error('原提议读取范围不匹配。');
   return record;
  },
  adoptLatest:(draft,record)=>{
   if(proposal){if(record.request_id!==draft.lastAcceptedRequestId)throw Error('原提议读取范围不匹配。');return draft;}
   checkRecord(record);if(!canPromiseAction(record,mode))throw Error('这份约定的状态已变化，不能继续原操作；输入仍保留。');
   return {...draft,revision:record.revision};
  },
  afterAcknowledged:(draft,result)=>proposal?{...draft,lastAcceptedRequestId:result.request.id}:draft,
  onSaved:async(result,value)=>{
   const target=proposal?result.request.id:id,record=await life.readPromise(fid,target);
   if(!record||record.request_id!==target||record.fluctlight_id&&record.fluctlight_id!==fid)throw Error('回执已保存，约定读回范围尚未确认。');
   if(ownerCurrent())await onSaved({record,requestId:result.request?.id||'',operation:proposal?'propose':value.operation});
  },
  successMessage:'原操作已有回执，请查看真实处理结果。',
 });
}
