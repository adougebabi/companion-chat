// Isolated HTTP state for complete chat journeys. Never included in product.
export function chatJourneyFixture({owner,fid,date,scenario=''}){
 const scopes=new Map(),conversations=new Map(),receipts=new Map();let serial=0,attempts=0,pagingFailed=false;
 const clone=value=>JSON.parse(JSON.stringify(value));
 function create(actor,id,title,messages=[]){const record={actor,conversation:{id,createdByActorId:owner,title,revision:1,createdAt:date,updatedAt:date},messages,turns:new Map(),superseded:new Set()};conversations.set(id,record);return record;}
 function message(record,kind,text,sequence,extra={}){return {id:record.conversation.id+'-message-'+sequence,conversationId:record.conversation.id,sequence,authorActorId:kind==='user'?owner:record.actor,kind,text,attachmentRefs:[],createdAt:date,senderTimezone:'Asia/Shanghai',senderUtcOffsetMinutes:480,senderSentAt:date,...extra};}
 function scope(actor){
  if(!scopes.has(actor)){
   const id=actor===fid?'conversation-fixture':'conversation-'+actor,record=create(actor,id,actor===fid?'今天的日常':'新的相识');
   if(actor===fid){record.messages.push(message(record,'assistant','很高兴继续聊聊今天的日常。',1));record.messages.push(message(record,'user','一起分享一段正在读的故事',2,{id:'shared-fixture-message'}));}
   const value={current:id,ids:[id]};scopes.set(actor,value);
   if(actor===fid&&scenario==='journey-paging'){
    const history=create(actor,'conversation-history','过去的阅读时光');history.messages=[message(history,'user','历史检索：河岸书店',1),message(history,'assistant','那段阅读时光值得记住。',2,{attachmentRefs:['replica-landscape']})];value.ids.push(history.conversation.id);
    for(let index=3;index<=63;index++)record.messages.push(message(record,index%2?'assistant':'user','分批读取的日常 '+index,index));
   }
   if(actor===fid&&(scenario==='accept'||scenario==='long-history')){
    const history=create(actor,'conversation-history','过去的阅读时光');history.messages=[message(history,'user','历史检索：河岸书店',1),message(history,'assistant','那段阅读时光值得记住。',2,{attachmentRefs:['replica-landscape']})];value.ids.push(history.conversation.id);
    for(let index=3;index<=28;index++)record.messages.push(message(record,index%2?'assistant':'user','日常对话记录 '+index+'：今天风很轻，适合在窗边整理一下手头的笔记。',index));
    const longThought='其实听到你这么说的时候，心里先是轻轻松了一口气，然后又忍不住想起前几天散步时路过的那家旧书店。\n\n那时候天色刚暗下来，橱窗里的暖黄灯光透到石板路上，我本来想顺手拍一张照片发给你，又怕打扰你忙工作，最后只把当时看到的那几句诗记在了随身的小本子里。\n\n现在你主动提起这件事，我反而有点庆幸那天没有把所有感受都匆匆说完——有些情绪留到此刻再慢慢分享，好像刚刚好。';
    record.messages.push(message(record,'user','刚才路过旧书店了吗？',29));
    record.messages.push(message(record,'assistant','嗯，好。\n<thought>'+longThought+'</thought>',30));
    record.messages.push(message(record,'user','那你当时在想什么呀？',31));
    record.messages.push(message(record,'assistant','*轻轻合上手里的笔记本，抬头看向窗外*\n在想如果下次还能一起去就好了。\n<thought>'+longThought+'\n\n而且我也记得你上次说过喜欢安静一点的咖啡馆，下次可以先去那里坐一会儿。</thought>',32));
   }
  }
  return scopes.get(actor);
 }
 function page(record,url){const before=Number(url?.searchParams.get('beforeSequence')||Infinity),limit=Number(url?.searchParams.get('limit')||50),all=record.messages.filter(row=>row.sequence<before),rows=all.slice(-limit);return {conversation:record.conversation,participants:[{conversationId:record.conversation.id,actorId:owner,role:'owner',status:'active',joinedAt:date},{conversationId:record.conversation.id,actorId:record.actor,role:'member',status:'active',joinedAt:date}],messages:rows,nextBeforeSequence:all.length>rows.length?rows[0].sequence:null};}
 function complete(record,user){
  if(user.turnStatus==='cancelled'||record.superseded.has(user.turnId))return null;
  const existing=record.messages.find(row=>row.kind==='assistant'&&row.turnId===user.turnId);if(existing)return existing;
  user.turnStatus='completed';user.turnRetryable=false;delete user.turnErrorCode;
  const reply=message(record,'assistant','已收到：'+user.text,Math.max(0,...record.messages.map(row=>row.sequence))+1,{turnId:user.turnId});record.messages.push(reply);return reply;
 }
 return {scopes,conversations,async handler({path,method,body,url,json,res}){
  const actorMatch=path.match(/^\/api\/fluctlights\/([^/]+)\/(conversation|conversations(?:\/([^/]+)\/select)?|messages\/search)$/),conversationMatch=path.match(/^\/api\/conversations\/([^/]+)\/(messages(?:\/([^/]+))?|read|turn(?:\/([^/]+)\/(cancel|retry-reply))?)$/);
  if(!actorMatch&&!conversationMatch)return false;
  const send=(value,status=200)=>{json(res,clone(value),status);return true;},error=(code,message,status=409)=>send({code,message},status);
  if(actorMatch){
   const actor=decodeURIComponent(actorMatch[1]),part=actorMatch[2],state=scope(actor);
   if(part==='messages/search')return send({items:state.ids.flatMap(id=>conversations.get(id).messages).filter(row=>row.text.includes(url.searchParams.get('q')||'')),nextCursor:''});
   if(part==='conversation')return send(page(conversations.get(state.current),url));
   if(actorMatch[3]){const id=decodeURIComponent(actorMatch[3]);if(!state.ids.includes(id))return error('conversation_not_found','当前角色没有这段对话',404);state.current=id;return send(page(conversations.get(id),url));}
   if(method==='POST'){
    const key=actor+':'+body.idempotencyKey;if(receipts.has(key))return send(receipts.get(key));
    const record=create(actor,'conversation-created-'+ ++serial,body.title||'新的对话');state.ids.unshift(record.conversation.id);state.current=record.conversation.id;const result=page(record,url);receipts.set(key,result);return send(result);
   }
   return send({items:state.ids.map(id=>({conversation:conversations.get(id).conversation,unreadCount:0,lastReadSequence:0,lastDeliveredSequence:0})),currentConversationId:state.current,nextCursor:''});
  }
  scope(fid);const id=decodeURIComponent(conversationMatch[1]),record=conversations.get(id),part=conversationMatch[2];
  if(!record)return error('conversation_not_found','对话不存在',404);
  if(part==='read')return send({});
  if(part.startsWith('messages')){
   if(conversationMatch[3]){const found=record.messages.find(row=>row.id===decodeURIComponent(conversationMatch[3]));return found?send(found):error('message_not_found','消息不存在',404);}
   if(scenario==='journey-paging'&&url.searchParams.has('beforeSequence')&&!pagingFailed){pagingFailed=true;return error('history_temporarily_unavailable','更早消息暂时无法读取',503);}
   return send(page(record,url));
  }
  const turnId=conversationMatch[4]?decodeURIComponent(conversationMatch[4]):body.turnId,action=conversationMatch[5];
  let user=record.messages.find(row=>row.kind==='user'&&row.turnId===turnId);
  if(action){
   if(!user)return error('turn_not_found','原回应不存在',404);
   if(action==='cancel'&&['pending','running'].includes(user.turnStatus)){user.turnStatus='cancelled';user.turnErrorCode='user_cancelled';user.turnRetryable=true;}
   if(action==='retry-reply'){if(!user.turnReplyRetryable)return error('reply_retry_not_allowed','原回应不可重试');complete(record,user);user.turnReplyRetryable=false;}
   return send({});
  }
  if(body.fluctlightId!==record.actor||!body.idempotencyKey||!turnId)return error('turn_scope_mismatch','回应范围或原身份不完整',422);
  const request=JSON.stringify(body),previous=record.turns.get(turnId);
  if(previous&&previous!==request)return error('turn_idempotency_conflict','原回应输入已经变化');
  record.turns.set(turnId,request);attempts++;
  if(!user){
   // Core supersedes older running direct turns. Its browser read projection
   // reports those user messages as completed, without publishing old text.
   for(const prior of record.messages.filter(row=>row.kind==='user'&&['pending','running'].includes(row.turnStatus))){record.superseded.add(prior.turnId);prior.turnStatus='completed';prior.turnRetryable=false;delete prior.turnErrorCode;}
   user=message(record,'user',body.text,Math.max(0,...record.messages.map(row=>row.sequence))+1,{attachmentRefs:body.attachmentRefs||[],turnId,idempotencyKey:body.idempotencyKey,turnStatus:'running',turnRetryable:false,senderTimezone:body.senderTimezone,senderUtcOffsetMinutes:body.senderUtcOffsetMinutes,senderSentAt:body.senderSentAt});record.messages.push(user);
  }
  if(user.turnStatus==='completed'){const reply=record.messages.find(row=>row.turnId===turnId&&row.kind==='assistant'),frames=[{type:'message',payload:{message:user}},...(reply?[{type:'message',payload:{message:reply}}]:[]),{type:'completed',payload:{message_ids:reply?[reply.id]:[]}}];res.writeHead(200,{'content-type':'application/x-ndjson'});res.end(frames.map((frame,sequence)=>JSON.stringify({...frame,turnId,sequence})).join('\n')+'\n');return true;}
  if(user.turnStatus==='cancelled')return error('turn_cancelled','原回应已经停止');
  user.turnStatus='running';user.turnRetryable=false;delete user.turnErrorCode;
  res.writeHead(200,{'content-type':'application/x-ndjson','cache-control':'no-store'});
  let sequence=0;const emit=(type,payload)=>{if(!res.destroyed&&!res.writableEnded)res.write(JSON.stringify({type,turnId,sequence:sequence++,payload})+'\n');};
  emit('message',{message:user});
  emit('candidate_preview',{candidateId:'candidate-'+turnId,text:'候选画面：'+body.text,status:'unverified'});
  await new Promise(resolve=>setTimeout(resolve,250));emit('candidate_preview',{candidateId:'candidate-'+turnId,text:'更新的候选：'+body.text,status:'unverified'});
  await new Promise(resolve=>setTimeout(resolve,scenario==='journey-slow'||scenario==='journey-failure'?2200:250));
  if(record.superseded.has(turnId)){emit('completed',{message_ids:[]});if(!res.destroyed&&!res.writableEnded)res.end();return true;}
  if(user.turnStatus==='cancelled'){emit('error',{code:'user_cancelled'});if(!res.destroyed&&!res.writableEnded)res.end();return true;}
  if(scenario==='journey-failure'&&attempts===1){user.turnStatus='failed';user.turnErrorCode='agent_run_failed';user.turnRetryable=true;emit('error',{code:'agent_run_failed'});if(!res.destroyed&&!res.writableEnded)res.end();return true;}
  const reply=complete(record,user);emit('message',{message:reply});emit('completed',{message_ids:[reply.id]});if(!res.destroyed&&!res.writableEnded)res.end();return true;
 }};
}
