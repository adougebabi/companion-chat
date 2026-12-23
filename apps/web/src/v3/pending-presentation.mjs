import {domainName,stateLabel} from './domain-presentation.mjs';
import {isInternalId} from './internal-id.mjs';
import {formatChineseInstant as userInstant} from '../lib/instant.ts';
import {inboxSourcePath} from '../approved-ui/inbox-location.mjs';

const sources={capability:'能力请求',persona_proposal:'人格与身份提议',studio_apply:'待应用定义',failed_task:'失败任务',owner_request:'正在处理的请求'};
const titles={'daily_review.current_day':'日常回顾','schedule.current_day':'当日日程规划','reflection.current_window':'当前阶段反思','visual_identity.prepare':'视觉身份准备'};
/** Reading projection only. The complete item remains the diagnostic source. */
export function pendingRecordPresentation(item,kind,characterName='',returnTo='#/inbox'){
 const candidate=typeof characterName==='string'?characterName.trim():'',role=candidate&&candidate!==item.fluctlight_id&&!isInternalId(candidate)?candidate:'';
 const title=item.title?(Object.hasOwn(titles,item.title)?titles[item.title]:domainName(item.title,'待处理任务')):'';
 const status=item.status?stateLabel(item.status):'';
 const path=inboxSourcePath(item.href,returnTo);
 return {
  title:typeof title==='string'?title:'待处理任务',status:typeof status==='string'?status:'',
  source:Object.hasOwn(sources,kind)?'来源：'+sources[kind]:'',
  role:item.fluctlight_id?(role?'角色：'+role:''):'系统任务',
  time:typeof item.created_at==='string'&&Number.isFinite(Date.parse(item.created_at))?userInstant(item.created_at):'',
  href:path?'#'+path:'',service:kind==='failed_task',
 };
}

const attentionKinds=['capability','persona_proposal','studio_apply'];
export function pendingSummary(groups){
 const rows=Array.isArray(groups)?groups:[];
 const count=kinds=>rows.filter(g=>kinds.includes(g.kind)&&g.status==='ok').reduce((sum,g)=>sum+g.count,0);
 const known=kinds=>kinds.every(kind=>rows.some(g=>g.kind===kind&&g.status==='ok'));
 return {attention:count(attentionKinds),attentionKnown:known(attentionKinds),progress:count(['owner_request']),progressKnown:known(['owner_request']),service:count(['failed_task']),serviceKnown:known(['failed_task'])};
}
export const pendingCategory=kind=>attentionKinds.includes(kind)?'attention':kind==='owner_request'?'progress':'service';
