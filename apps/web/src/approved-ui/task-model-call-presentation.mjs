import {stateLabel} from '../v3/domain-presentation.mjs';
// Read-only projections. Never infer a physical call's sequence from list order.
const purposes = {
  admin_connection_test:'决策模型 · 连接测试',
  'life.world.event':'世界事件感知','life.world.changed':'世界日程关联整理','life.world.schedule_reconcile':'世界日程关联整理',
  world_event_generation:'世界随机事件生成',system_one_decision:'决策模型（System One）','media.subject_route':'决策模型 · 入镜范围决策','media.capture_plan':'决策模型 · 拍摄方式决策','media.view_plan':'决策模型 · 视图构图决策','world.event.admit':'决策模型 · 世界事件入库审核','tools.select':'决策模型 · 工具选择','context.select':'决策模型 · 上下文选择','runtime.wakeup':'决策模型 · 唤醒判断','runtime.reflection':'决策模型 · 反思判断','goal.completion_check':'决策模型 · 目标评估判断','goal.replenish_plan':'决策模型 · 目标补充判断','persona.switch':'决策模型 · 人格切换判断','reply.media_claim':'决策模型 · 回复发图判断','reply.outfit_claim':'决策模型 · 回复换装判断','reply.promise_claim':'决策模型 · 回复约定判断','reply.plan_claim':'决策模型 · 回复改安排判断','reply.affect':'决策模型 · 本轮情绪判断','reply.relationship':'决策模型 · 本轮关系判断','reply.goal_relevance':'决策模型 · 本轮目标相关判断',
  initialization:'人物初始化',persona_compilation:'人格资料整理',wardrobe_preparation:'初始穿搭准备',wardrobe_preparation_v1:'初始穿搭准备',
  schedule_generation:'日程生成',schedule_response:'日程生成',schedule_replan:'日程重排',schedule_replan_planner:'日程重排',schedule_replan_plan:'日程重排',
  conversation_cognition:'对话思考',conversation:'对话思考',fact_only_reply:'聊天回复',conversation_reply:'聊天回复',reply_action_consistency:'回复动作核验',reply_action_check:'回复动作核验',
  wake_up:'主动唤醒',native_cognition:'日常认知处理',daily_review:'每日回顾',reflection:'记忆与自我反思',reflection_proposal_v2:'记忆与自我反思',
  conversation_summary:'对话摘要',conversation_segment:'对话片段归纳',conversation_daily_memory:'每日记忆归纳',memory_retrieval:'记忆检索向量',embedding:'记忆检索向量',
  goal_planner:'目标规划',goal_evaluation:'目标评估',diary_material:'日记选材',diary_expression:'日记撰写',virtual_activity_result:'生活活动结果判断',
  npc_response:'NPC 独立回应',studio_assistant:'工作室创作助手',studio_text_preview:'工作室文本预览',persistent_switch:'人格切换判断',
  takeover_judge:'人格接管判断',takeover_reply:'人格接管回复',media_prompt:'媒体提示词准备',media_quality:'媒体质量检查',vision_understanding:'看图理解',
  visual_identity:'视觉身份准备',visual_identity_vision:'视觉身份检查',visual_identity_patch:'视觉身份修正',
};

export function callPurpose(call, fallback='模型调用') {
  if((call.metrics?.system_one_agent||call.metrics?.kev_agent)==='admin_connection_test')return {label:'决策模型 · 连接测试',code:'admin_connection_test',codes:['admin_connection_test','system_one_decision'],known:true};
  const points=call.metrics?.decision_points;
  if(Array.isArray(points)&&points.length>1)return {label:'决策模型 · 组合决策',code:'system_one_decision',codes:['system_one_decision',...points.filter(value=>typeof value==='string')],known:true};
  const codes=[call.metrics?.decision_point,call.metrics?.native_event_type,call.scenario,call.trigger_scenario,call.metrics?.scenario,call.metrics?.trigger_scenario,call.metrics?.context_projection?.schema,call.role,call.binding_role].filter(value=>typeof value==='string'&&value.trim());
  for(const sourceCode of codes){
    const code=sourceCode==='kev_decision'?'system_one_decision':sourceCode;
    if(Object.hasOwn(purposes,code))return {label:purposes[code],code,codes,known:true};
  }
  const specific=codes.find(code=>!['generic_llm','cognitive_assessment'].includes(code));
  if(specific)return {label:`${fallback} · ${specific}`,code:specific,codes,known:false};
  return {label:codes.length?'思考与通用分析':fallback,code:codes[0]||'',codes,known:false};
}

export function callPurposeSearchQuery(value) {
  const text=value.trim();
  if(!text)return {};
  const aliases={...purposes,generic_llm:'思考与通用分析',cognitive_assessment:'思考与通用分析'};
  const codes=Object.keys(aliases).filter(code=>aliases[code]===text);
  return codes.length>1?{qAny:JSON.stringify(codes)}:{q:codes[0]||text};
}

export function recordedCallValue(call, key) {
  return call[key] ?? call.metrics?.[key];
}

export function callValueLabel(value, missing) {
  if (value === undefined || value === null || value === '') return missing;
  return typeof value === 'string' ? value : JSON.stringify(value);
}

export function callDurationLabel(call, {includeSource=true}={}) {
  const latency = recordedCallValue(call, 'latency_ms');
  if (typeof latency === 'number' && Number.isFinite(latency) && latency >= 0)
    return duration(latency) + (includeSource?'（记录耗时）':'');
  const instant = value => typeof value === 'string' && /^\d{4}-\d{2}-\d{2}T/.test(value) ? Date.parse(value) : NaN;
  const start = instant(recordedCallValue(call, 'started_at'));
  const end = instant(recordedCallValue(call, 'completed_at'));
  if (Number.isFinite(start) && Number.isFinite(end) && end >= start)
    return duration(end - start) + (includeSource?'（起止时间）':'');
  return '耗时未记录';
}

function duration(ms) {
  return ms < 1000 ? `${ms} 毫秒` : `${ms / 1000} 秒`;
}

export function callStageLabel(call) {
  const stage = recordedCallValue(call, 'stage');
  const labels = {tool_request:'工具请求',tool_response:'工具响应',final_response:'最终响应',pending:'等待中',failed:'失败',cancelled:'已取消',timeout:'超时',unknown:'阶段未知'};
  if(stage==null||stage==='')return '阶段未记录';
  if(typeof stage!=='string'||Object.hasOwn(Object.prototype,stage))return '阶段待确认';
  return Object.hasOwn(labels,stage)?labels[stage]:stateLabel(stage,'阶段待确认');
}

/** Display groups only: a run association does not prove a task or Loop finished. */
export function modelCallGroups(records) {
  const groups=new Map(),text=value=>typeof value==='string'&&value.trim()?value:'';
  records.forEach((record,index)=>{
    const call=record.data||{},metrics=call.metrics||{};
    const run=text(metrics.run_id)||text(call.logical_run_id),role=text(call.role)||text(call.binding_role);
    const systemOne=['system_one','kev'].includes(metrics.source)||['system_one_decision','kev_decision'].includes(call.role)||['system_one','kev'].includes(call.binding_role);
    // Parent correlation may include cognition, Writer, System One and multiple attempts.
    // Keep their explicit role/source/subject boundaries, and keep missing IDs separate.
    const associated=record.kind==='model-runs'&&!!run&&!!role&&!systemOne;
    const key=associated
      ?JSON.stringify(['run',run,call.fluctlight_id||metrics.fluctlight_id||'',call.world_id||metrics.world_id||'',call.role||'',call.binding_role||'',call.agent_id||metrics.agent_id||'',call.scenario||metrics.scenario||'',metrics.source||call.source||''])
      :JSON.stringify(['record',record.kind,record.ref||record.id||index]);
    if(!groups.has(key))groups.set(key,{key,associated,records:[]});
    groups.get(key).records.push(record);
  });
  return [...groups.values()].map(group=>{
    const instant=record=>Date.parse(record.data?.started_at||record.occurred_at||record.data?.created_at||'');
    const ordered=group.records.map((record,index)=>({record,index})).sort((a,b)=>{
      const left=instant(a.record),right=instant(b.record);
      if(Number.isFinite(left)!==Number.isFinite(right))return Number.isFinite(left)?-1:1;
      if(Number.isFinite(left)&&left!==right)return left-right;
      const first=recordedCallValue(a.record.data||{},'sequence'),second=recordedCallValue(b.record.data||{},'sequence');
      return Number.isFinite(left)&&Number.isFinite(right)&&Number.isInteger(first)&&Number.isInteger(second)&&first!==second?first-second:a.index-b.index;
    }).map(({record})=>record);
    const failed=ordered.filter(record=>['failed','error','dead_letter','timeout'].includes(record.data?.status)).length;
    const pending=ordered.filter(record=>['pending','queued','started','running'].includes(record.data?.status)).length;
    const sequences=ordered.map(record=>recordedCallValue(record.data||{},'sequence')).filter(Number.isInteger);
    return {...group,records:ordered,failed,pending,repeatedSequence:new Set(sequences).size<sequences.length,summary:[`已读取 ${ordered.length} 次调用`,failed?`${failed} 次失败`:'',pending?`${pending} 次处理中`:''].filter(Boolean).join(' · '),missingTime:ordered.some(record=>!Number.isFinite(instant(record)))};
  });
}
