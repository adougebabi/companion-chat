import {domainName,errorMessage,stateLabel} from '../v3/domain-presentation.mjs';
import {isInternalId} from '../v3/internal-id.mjs';
import {formatChineseInstant} from '../lib/instant.ts';
import {requestDecisionText} from '../v3/proto/components/request-failure.js';
const technical=/\b(?:\w*(?:Error|Exception)|[a-z\d]+(?:_[a-z\d]+)+|idempotency|correlation|metrics|revision|v\d+(?:\.\d+)*|[\w.-]+\.(?:internal|local)|localhost|\d{1,3}(?:\.\d{1,3}){3})\b|\b(?:stack|traceback)\s*[:：]|\b[a-z][a-z\d+.-]*:\/\/|\b[\w.-]+:\d{2,5}\b|(?:^|\n)\s*at\s+/i;
const text=value=>typeof value==='string'&&!isInternalId(value.trim())&&!technical.test(value)?value.trim():'';
const time=value=>typeof value==='string'&&Number.isFinite(Date.parse(value))?formatChineseInstant(value):'';
const names=items=>Array.isArray(items)?items.map(item=>text(item?.description)).filter(Boolean).join('、'):'';
export function requestRecordFacts(request,item){
 const payload=request.payload||{},result=request.result||{},facts=[],add=(label,value)=>{if(value)facts.push({label,value});};
 const inventory=['inventory_borrow','inventory_return','inventory_remove','inventory_outfit'].includes(request.kind);
 const object=[payload.target_name,payload.item_name,payload.outfit_name,payload.name,result.target_name,result.item_name,result.outfit_name,payload.activity,names(payload.items),inventory?'':payload.title,item?.name,item?.description].map(text).find(value=>value&&![request.id,payload.item_id,payload.outfit_id].includes(value));
 add('对象',object);add('提交内容',text(payload.text||payload.prompt));add('提交理由',text(payload.reason));
 for(const [key,label] of Object.entries({description:'描述',notes:'备注',expected_outcome:'预期结果',location:'地点',scene:'场景',desired_hair_color:'期望发色',desired_hair_length:'期望发长'}))add(label,text(payload[key]));
 add('期望时间',[time(payload.start_at),time(payload.end_at)].filter(Boolean).join(' 至 '));add('提交时间',time(request.created_at));
 add('完成时间',time(request.completed_at)||(['completed','failed','rejected','cancelled'].includes(request.status)?time(request.updated_at):''));
 const decision=text(requestDecisionText(request))||(request.status==='failed'?errorMessage({code:result.error_code},requestDecisionText({status:'failed',result:{error_code:result.error_code}})):'');
 add(request.status==='failed'?'失败原因':'处理结论',decision);if(request.status!=='failed'&&text(result.summary)!==decision)add('实际结果',text(result.summary));
 for(const effect of Array.isArray(result.effects)?result.effects:[]){const label={'wardrobe.wear':'换装后','wardrobe.borrow':'已借入','wardrobe.return':'已归还'}[effect.capability_name];if(!label||effect.status!=='completed')continue;if(label==='换装后')add('换装前',names(effect.output?.before_items));add(label,names(effect.output?.items));}
 return facts;
}
export const requestRecordKind=request=>({reflection_feedback:'反思反馈',diary_reply:'日记回复',memory_suggestion:'记忆建议'}[request.kind]||domainName(request.kind,'行动请求'));
export const requestRecordStatus=request=>request.status==='awaiting_goal'?'等待关联目标':stateLabel(request.status);
