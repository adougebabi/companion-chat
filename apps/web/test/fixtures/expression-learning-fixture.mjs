// Isolated, stateful expression APIs. Extraction is deterministic test data;
// candidates still require the same separate owner review as the real API.
export function expressionLearningFixture({owner,fid,date,scenario='normal'}){
 const states=new Map(),receipts=new Map(),extractions=new Map();let serial=0;
 const clone=value=>structuredClone(value);
 function state(id){
  if(!states.has(id))states.set(id,{settings:{learning_enabled:false,use_enabled:false,revision:0},sources:id===fid?[{id:'shared-fixture-message',conversation_id:'conversation-fixture',text:'一起分享一段正在读的故事',created_at:date}]:[],items:[]});
  return states.get(id);
 }
 return {state,handler({path,method,body={},url,json,res}){
  const match=path.match(/^\/api\/fluctlights\/([^/]+)\/expression-learning(?:\/(.*))?$/);if(!match)return false;
  const actor=decodeURIComponent(match[1]),part=match[2]||'',s=state(actor);
  const send=(value,status=200)=>{json(res,clone(value),status);return true;},error=(code,status=409)=>send({code,message:code},status);
  if(method==='GET'){
   if(!part)return send({settings:s.settings,items:s.items});
   if(part==='sources')return send({items:s.sources,next_cursor:''});
   if(part.startsWith('sources/')){const source=s.sources.find(row=>row.id===decodeURIComponent(part.slice(8)));return source?send(source):error('expression_source_unavailable',404);}
   if(part==='extractions/by-key')return send(extractions.get(actor+':'+url.searchParams.get('key'))||{status:'not_found',no_effect:false});
   return false;
  }
  const review=part.match(/^candidates\/([^/]+)\/(enable|disable|revoke)$/);
  const fields=part==='settings'&&method==='PUT'?['learningEnabled','useEnabled','expectedRevision','idempotencyKey']:part==='extractions'&&method==='POST'?['sourceMessageId','idempotencyKey']:review&&method==='POST'?['expectedRevision','reason','idempotencyKey',...(review[2]==='enable'?['triggerText']:[])]:null;
  if(!fields)return false;
  const text=(value,max)=>typeof value==='string'&&value.trim().length>0&&[...value].length<=max;
  if(!text(body.idempotencyKey,256)||Object.keys(body).some(key=>!fields.includes(key)))return error('invalid_request',400);
  const key=owner+':'+body.idempotencyKey,fingerprint=JSON.stringify({path,body}),previous=receipts.get(key);
  if(previous)return previous.fingerprint===fingerprint?send({...previous.result,_replay:true}):error('idempotency_conflict');
  function commit(result){receipts.set(key,{fingerprint,result:clone(result)});return send(result);}
  if(part==='settings'){
   if(typeof body.learningEnabled!=='boolean'||typeof body.useEnabled!=='boolean'||!Number.isSafeInteger(body.expectedRevision)||body.expectedRevision<0)return error('invalid_request',400);
   if(body.expectedRevision!==s.settings.revision)return error('revision_conflict');
   s.settings={learning_enabled:body.learningEnabled,use_enabled:body.useEnabled,revision:s.settings.revision+1};return commit(s.settings);
  }
  if(part==='extractions'){
   if(!text(body.sourceMessageId,128))return error('invalid_request',400);
   if(!s.settings.learning_enabled)return error('expression_learning_disabled');
   const source=s.sources.find(row=>row.id===body.sourceMessageId);if(!source)return error('expression_source_unavailable',404);
   let candidate=s.items.find(row=>row.source_message_id===source.id);
   if(!candidate){candidate={id:'expression-candidate-'+ ++serial,source_message_id:source.id,source_conversation_id:source.conversation_id,source_actor_id:owner,source_text:source.text,source_valid:scenario!=='source-invalid',excerpt:'一起分享',situation:'邀请对方交流阅读感受',trigger_text:'',status:'pending',revision:1,reviews:[]};s.items.push(candidate);}
   const result={status:'completed',candidate_ids:[candidate.id]};extractions.set(actor+':'+body.idempotencyKey,{status:'completed',no_effect:false,result:clone(result)});return commit(result);
  }
  if(!Number.isSafeInteger(body.expectedRevision)||body.expectedRevision<1||!text(body.reason,1024)||review[2]==='enable'&&!text(body.triggerText,256))return error('invalid_request',400);
  const candidate=s.items.find(row=>row.id===decodeURIComponent(review[1]));if(!candidate)return error('expression_candidate_not_found',404);
  if(candidate.revision!==body.expectedRevision)return error('revision_conflict');
  const action=review[2];if(candidate.status==='revoked'||action==='disable'&&candidate.status!=='enabled'||action==='enable'&&candidate.status==='enabled')return error('expression_candidate_transition_invalid');
  if(action==='enable'&&!candidate.source_valid)return error('expression_source_changed');
  candidate.status={enable:'enabled',disable:'disabled',revoke:'revoked'}[action];candidate.revision++;
  if(action==='enable')candidate.trigger_text=body.triggerText.trim();
  candidate.reviews.push({revision:candidate.revision,action,reason:body.reason.trim(),created_at:date});
  return commit({id:candidate.id,status:candidate.status,revision:candidate.revision,action});
 }};
}
