const labels={pending:'已提出，等待判断',processing:'正在判断',awaiting_goal:'等待目标规划',accepted:'已接受，履行待证据',fulfilled:'已履行，有评估证据',missed:'期限已过，尚无履约证据',cancelled:'已取消',paused:'已暂停',blocked:'暂时受阻',deferred:'暂缓决定',rejected:'未接受',failed:'处理失败',legacy_unlinked:'历史提议，执行关联未建立'};
const intentionLabels={candidate:'候选意向',qualified:'已具备执行条件',due:'待执行',in_progress:'正在执行',paused:'已暂停',completed:'意向已完成',expired:'已过期',cancelled:'已取消'};
const historyLabels={proposed:'提出约定',requested:'提出约定',accepted:'接受约定',rejected:'未接受约定',deferred:'暂缓决定',planning_requested:'请求目标规划',bound:'建立执行关联',scheduled:'关联日程',reschedule_requested:'提出改期',rescheduled:'调整时间窗',cancelled:'取消参与',retry_requested:'重新请求处理',fulfilled:'记录履约评估',missed:'记录逾期状态'};
export const promiseLabel=value=>labels[value]||'约定状态尚未确认';
export const intentionLabel=value=>intentionLabels[value]||'意向状态尚未确认';
export const promiseHistoryLabel=value=>historyLabels[value]||'约定变更';
const text=value=>typeof value==='string'?value.trim():'';
export const intentionText=value=>[value?.action,value?.action_intent,value?.description].map(text).find(Boolean)||'意向内容尚未读到';
export const promiseActivity=value=>text(value?.request?.activity);
export function promisePlace(value){const place=value?.request?.place;return [...new Set([text(place?.name),text(place?.text)].filter(Boolean))].join(' · ');}
export const promisePlaceMatched=value=>!!text(value?.request?.place?.id);
/** Internal English notes stay in the diagnostic download; people read the Chinese reasons. */
export const readableReason=value=>/[\u3400-\u9fff]/u.test(text(value))?text(value):'';
const dayFormat=new Intl.DateTimeFormat('zh-CN',{timeZone:'Asia/Shanghai',year:'numeric',month:'numeric',day:'numeric',weekday:'short'});
const timeFormat=new Intl.DateTimeFormat('zh-CN',{timeZone:'Asia/Shanghai',hour:'2-digit',minute:'2-digit',hourCycle:'h23'});
const dayKey=new Intl.DateTimeFormat('en-CA',{timeZone:'Asia/Shanghai',year:'numeric',month:'2-digit',day:'2-digit'});
const dayLabel=date=>{const v=Object.fromEntries(dayFormat.formatToParts(date).map(part=>[part.type,part.value]));return `${v.year}年${Number(v.month)}月${Number(v.day)}日 ${v.weekday}`;};
/** Beijing-time window such as "11月22日 周日 14:00–15:30", or "最迟 …" with only a deadline. */
export function promiseWindowLabel(start,end){
 const valid=value=>{if(!value)return null;const date=new Date(value);return Number.isFinite(date.getTime())?date:null;};
 const from=valid(start),to=valid(end);
 if(!start&&!end)return '未定时间';
 if(!to)return from?`${dayLabel(from)} ${timeFormat.format(from)} 起`:'';
 if(!from)return `最迟 ${dayLabel(to)} ${timeFormat.format(to)}`;
 if(dayKey.format(from)===dayKey.format(to))return `${dayLabel(from)} ${timeFormat.format(from)}–${timeFormat.format(to)}`;
 return `${dayLabel(from)} ${timeFormat.format(from)} — ${dayLabel(to)} ${timeFormat.format(to)}`;
}
export function promiseWindow(value){
 return promiseWindowLabel(value?.window_start||value?.request?.payload?.starts_at,value?.window_end||value?.request?.payload?.due_at);
}
export function canPromiseAction(value,operation){
 if(!value||value.legacy_unlinked||!Number.isSafeInteger(value.revision)||['fulfilled','cancelled'].includes(value.lifecycle))return false;
 if(operation==='cancel')return true;
 if(operation==='retry')return !value.intention_id&&['awaiting_goal','deferred','failed'].includes(value.lifecycle);
 if(operation==='reschedule')return !!value.intention_id&&!['completed','expired','cancelled','in_progress'].includes(value.intention?.status);
 if(operation==='arrange')return value.lifecycle==='accepted'&&['candidate','qualified','due'].includes(value.intention?.status)&&!(value.scheduled_items||[]).some(item=>item.valid);
 return false;
}
export function promiseSourceHref(path,returnTo){
 const local=/^#?\/(?!\/)/.test(returnTo||'')?returnTo:'';
 return '#'+path+(local?(path.includes('?')?'&':'?')+'returnTo='+encodeURIComponent(local):'');
}
