import useOperationIssue from './useOperationIssue';
import {PageSection,DataState,RecordList,RecordListItem,DetailFields,FormSection,FormField} from '@/components/patterns';
import {Button} from '@/components/ui/button';
import {Textarea} from '../controls';
import DateTimeField from './DateTimeField';

import {userInstant} from '@/v3/presentation-time.mjs';
import {formatChineseDate,formatChineseInstant} from '@/lib/instant.ts';
import {promiseLabel,promiseWindow,promisePlace,promiseActivity,promiseHistoryLabel,intentionText,intentionLabel,promiseSourceHref,promisePlaceMatched,readableReason} from '@/approved-ui/promise-presentation.mjs';
import {requestDecisionText} from '@/v3/proto/components/request-failure.js';


function State({source,label,children,emptyTitle,emptyDescription,emptyAction}){
 useOperationIssue({needed:!!source.error&&!source.items.length,title:label+'读取失败',data:{failure:source.failure||source.error}});
 return <DataState label={label} loading={source.busy||(!source.ready&&!source.error)} error={source.error||undefined} hasData={source.items.length>0} empty={source.ready&&!source.items.length} emptyTitle={emptyTitle} emptyDescription={emptyDescription} emptyAction={emptyAction} onRetry={source.retry}>{children}</DataState>;
}
function More({source,label}){return source.cursor?<Button variant="outline" disabled={source.busy} onClick={source.more}>加载更多{label}</Button>:null;}
export function PromiseRecords({promises,intentions,fid,readonly=false,writeDisabled=readonly,onPropose,onOpen,returnTo}){
 return <div className="ui-stack" data-testid="promise-workspace">
  {readonly&&<p className="text-sm text-muted-foreground">当前角色只供阅读，约定和意向的历史仍可查看。</p>}
  <PageSection title="我们的约定" description="提出、接受、安排和履行分别记录；履行以实际证据与评估为依据。" actions={<div className="ui-actions"><Button variant="outline" disabled={promises.busy} onClick={promises.load}>刷新约定</Button><Button asChild variant="outline"><a href={'#/c/'+encodeURIComponent(fid)+'/chat'}>到聊天中约她</a></Button><Button disabled={writeDisabled} onClick={onPropose}>和她约定</Button></div>}>
   <State source={promises} label="约定" emptyTitle="还没有约定" emptyDescription="可以提出内容与履行期限，由她判断是否接受。" emptyAction={<Button disabled={writeDisabled} onClick={onPropose}>提出第一条约定</Button>}>
    <RecordList label="我们的约定">{promises.items.map(p=><RecordListItem key={p.request_id} title={p.title||'约定内容尚未读到'} status={promiseLabel(p.lifecycle)} meta={<div className="ui-stack">{promiseWindow(p)&&<p>{promiseWindow(p)}</p>}{promiseActivity(p)&&<p>活动：{promiseActivity(p)}</p>}{promisePlace(p)&&<p>地点：{promisePlace(p)}</p>}</div>} actions={<Button variant="outline" onClick={event=>onOpen(p.request_id,event)}>查看约定</Button>}/>)}</RecordList>
    <More source={promises} label="约定"/>
   </State>
  </PageSection>
  <PageSection title="她的意向" description="意向仍需实际执行；完成意向本身不代表约定已经履行。" actions={<Button variant="outline" disabled={intentions.busy} onClick={intentions.load}>刷新意向</Button>}>
   <State source={intentions} label="意向" emptyTitle="还没有读到意向" emptyDescription="已有的想法与计划会在这里显示，不会补造未确认的安排。">
    <RecordList label="她的意向">{intentions.items.map((item,index)=><RecordListItem key={item.id||index} title={intentionText(item)} status={intentionLabel(item.status)} meta={typeof item.confidence==='number'&&Number.isFinite(item.confidence)&&item.confidence>=0&&item.confidence<=1?'把握 '+Math.round(item.confidence*100)+'%':undefined} actions={item.goal_id?<Button asChild variant="link"><a href={promiseSourceHref('/c/'+encodeURIComponent(fid)+'/life/goal/'+encodeURIComponent(item.goal_id),returnTo)}>查看关联目标</a></Button>:undefined}/>)}</RecordList>
   </State>
  </PageSection>
 </div>;
}

export function PromiseRecordContent({promise:p,history,fid,returnTo}){
 useOperationIssue({needed:p.lifecycle==='failed',title:'约定处理未完成',identity:'promise:'+p.request_id,persist:true,data:{request_id:p.request_id,record:p}});
 const fields=[{label:'约定内容',value:p.title},{label:'状态',value:promiseLabel(p.lifecycle)},...(promiseWindow(p)?[{label:'时间窗',value:promiseWindow(p)}]:[]),...(promiseActivity(p)?[{label:'活动',value:promiseActivity(p)}]:[]),...(promisePlace(p)?[{label:'地点',value:promisePlace(p)+(promisePlaceMatched(p)?'（世界里的地点）':'（没有对应到世界里的地点）')}]:[])];
 const decision=requestDecisionText(p.request||{});
 return <div className="ui-stack">
  <DetailFields items={fields}/>
  {p.legacy_unlinked&&<p>这条历史提议尚未建立完整执行关联；保留原请求结果，不补造履约历史。</p>}
  {decision&&<p>{decision}</p>}
  <div className="ui-actions">
   {p.goal_id&&<Button asChild variant="outline"><a href={promiseSourceHref('/c/'+encodeURIComponent(fid)+'/life/goal/'+encodeURIComponent(p.goal_id),returnTo)}>查看目标与证据</a></Button>}

  </div>
  {p.intention&&<PageSection title="关联意向"><p>{intentionText(p.intention)}</p><p className="text-sm text-muted-foreground">{intentionLabel(p.intention.status)}</p></PageSection>}
  {!!p.scheduled_items?.length&&<PageSection title="关联日程"><RecordList label="约定的关联日程">{p.scheduled_items.map((item,index)=><RecordListItem key={item.schedule_item_id||index} title={item.local_date?formatChineseDate(item.local_date):'日期尚未读到'} meta={[item.start_at&&formatChineseInstant(item.start_at),item.end_at&&formatChineseInstant(item.end_at)].filter(Boolean).join(' — ')} status={item.valid?'当前关联有效':'保留的历史安排'} actions={item.local_date?<Button asChild variant="link"><a href={promiseSourceHref('/c/'+encodeURIComponent(fid)+'/life/schedule?tab=timeline&date='+encodeURIComponent(item.local_date),returnTo)}>查看已关联日程</a></Button>:undefined}><p className="text-sm text-muted-foreground">{item.valid?'排入日程不代表执行或履约。':'这项约定已结束或改变时段，此处保留原安排记录。'}</p></RecordListItem>)}</RecordList></PageSection>}
  <PageSection title="修订历史">
   <State source={history} label="约定历史" emptyTitle="尚无可读取的修订历史" emptyDescription={p.legacy_unlinked?'历史提议保留原请求结果，没有补造修订历史。':undefined}>
    <RecordList label="约定修订历史">{history.items.map((row,index)=><RecordListItem key={row.id||index} title={promiseHistoryLabel(row.operation)} meta={row.occurred_at?formatChineseInstant(row.occurred_at):undefined}>{readableReason(row.reason)&&<p>{readableReason(row.reason)}</p>}</RecordListItem>)}</RecordList><More source={history} label="约定历史"/>
   </State>
  </PageSection>

 </div>;
}

export function PromiseFormFields({mode,draft,onChange}){
 const time=mode==='propose'||mode==='reschedule';
 return <>
  {mode==='propose'?<FormSection title="约定内容"><FormField label="约定内容" required>{attrs=><Textarea {...attrs} name="title" value={draft.title} onChange={event=>onChange({title:event.target.value})}/>}</FormField></FormSection>:draft.title&&<p>{draft.title}</p>}
  {time&&<FormSection title="履行时间窗" description="按北京时间填写；最早开始可留空，最迟履行期限需要在未来。">
   <FormField label="最早开始（可选）">{attrs=><DateTimeField {...attrs} displayFormat="chinese" aria-label="最早开始（可选）" value={draft.startsLocal} onChange={event=>onChange({startsLocal:event.target.value})}/>}</FormField>
   <FormField label="最迟履行期限" required>{attrs=><DateTimeField {...attrs} displayFormat="chinese" aria-label="最迟履行期限" value={draft.dueLocal} onChange={event=>onChange({dueLocal:event.target.value})}/>}</FormField>
  </FormSection>}
  <FormSection title={mode==='propose'?'提出原因':'想对她说的话'}><FormField label={mode==='propose'?'提出原因':'理由'} required>{attrs=><Textarea {...attrs} name="reason" value={draft.reason} onChange={event=>onChange({reason:event.target.value})}/>}</FormField></FormSection>
 </>;
}
