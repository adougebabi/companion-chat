import {useEffect} from 'react';
import {diagnosticKindLabel} from '../shared/RecordView';
import * as domainServices from '@/v3/proto/services.js';
import {readDiagnosticObject} from '@/approved-ui/diagnostic-object-read.mjs';
import {Button} from '@/components/ui/button';
import {DataState,DetailFields,PageContainer} from '@/components/patterns';
import {useWorkspace} from '../page';
import useWorkspaceRead from '../shared/useWorkspaceRead';
import DiagnosticRecordView from '../shared/DiagnosticRecordView';
import {notificationPath} from '@/approved-ui/presentation.mjs';
import {domainName,stateLabel} from '@/v3/domain-presentation.mjs';
import {inventoryClient} from '@/v3/proto/services.js';
import {requestRecordFacts,requestRecordKind,requestRecordStatus} from '@/approved-ui/request-record-presentation.mjs';

export default function DiagnosticRecordPage({route}:{route:any}){
 const w=useWorkspace(),params=route.feature.params,requestId=params.requestId,kind=requestId?'owner-request':params.kind,ref=requestId||params.recordRef,business=kind?.startsWith('business-'),fid=route.query.get('fid')||'',cursor=route.query.get('cursor')||'',revision=route.query.get('revision')||'';
 const source=useWorkspaceRead({identity:['diagnostic-record',kind,ref,fid,cursor,revision],characterScoped:false,keyOf:()=>ref,read:async()=>{
  const owner=w.state.session?.actorId;
  const value=business?await readDiagnosticObject(domainServices,kind.slice('business-'.length),{fid,ref,cursor,revision}):requestId?await w.services.operationsClient.request(requestId):await w.services.diagnosticsClient.record(kind,ref);
  if(w.state.session?.actorId!==owner)throw new DOMException('账号已切换','AbortError');
  if(requestId&&value.id&&value.id!==requestId)throw Error('请求记录范围不匹配。');
  let item;
  if(requestId&&value.fluctlight_id){const method=({wardrobe_wear:'read',item_use:'read',item_photo:'read',inventory_outfit:'outfit'} as Record<string,string>)[value.kind],id=method==='outfit'?value.payload?.outfit_id:value.payload?.item_id;if(method&&id)try{item=await (inventoryClient as any)[method](value.fluctlight_id,id);}catch{/* The recorded request remains readable. */}}
  return {items:[value],next_cursor:'',facts:requestId?requestRecordFacts(value,item):[]};
 }});
 const record:any=source.items[0],data=requestId?record:business?record:record?.data;
 const owner=w.state.session?.actorId, roleId=record?.fluctlight_id;
 useEffect(()=>{
  if(!requestId||!owner)return;
  w.state.pageHeading={route:route.path,owner,recordFid:roleId||null,title:'请求处理详情'};
  return ()=>{if(w.state.pageHeading?.route===route.path&&w.state.pageHeading.owner===owner)w.state.pageHeading=null;};
 },[w,owner,route.path,requestId,roleId]);
 const returnPath=notificationPath(route.query.get('returnTo'));
 const back=returnPath||(business?'/diag/lookup':requestId?'/inbox':'/diag/'+(kind==='workflow-intents'?'workflows':encodeURIComponent(kind)));
 const workflows=new Map<string,any>();for(const item of record?.related_workflows||[])if(item.workflow_id)workflows.set(JSON.stringify([item.workflow_id,item.intent_id]),item);
 const tasks=requestId&&Array.isArray(record?.tasks)?record.tasks:[];
 return <PageContainer width="wide" eyebrow="诊断与任务" title={requestId?'请求处理详情':'完整诊断记录'} description="业务处理结果与执行记录分别核对。" actions={<><Button asChild variant="outline"><a href={'#'+back}>返回{returnPath?'来源页面':requestId?'收件箱':'分区'}</a></Button><Button variant="outline" disabled={source.busy} onClick={()=>void source.load()}>重新读取实际状态</Button></>}>
  <DataState label="记录" loading={source.busy&&!source.ready} error={source.error||undefined} hasData={!!record} onRetry={source.retry}>
   {record&&<div className="ui-stack"><div data-diagnostic-summary className="ui-stack"><DetailFields items={requestId?[{label:'请求类型',value:requestRecordKind(record)},{label:'状态',value:requestRecordStatus(record)},...((source.extra as any).facts||[])]:[{label:'记录类型',value:diagnosticKindLabel(kind)},{label:'状态',value:stateLabel(data?.status)},{label:'说明',value:data?.summary||data?.message}]}/>
    {(tasks.some((task:any)=>task.task_id)||workflows.size>0||(kind==='media-prompts'&&['failed','submission_unknown'].includes(data?.status))||(record.related_has_more&&data?.correlation_id)||(kind==='audit'&&data?.record_id)||(requestId&&record.status==='failed'&&record.result?.error_code==='owner_life_assessment_failed'))&&<div className="ui-actions">{tasks.filter((task:any)=>task.task_id).map((task:any)=><Button asChild variant="outline" key={task.task_id}><a href={'#/diag/task/'+encodeURIComponent(task.task_id)}>{domainName(task.kind,'关联任务')} · {stateLabel(task.status)}</a></Button>)}{[...workflows.values()].map(item=><Button asChild variant="outline" key={JSON.stringify([item.workflow_id,item.intent_id])}><a href={'#/diag/workflow/'+encodeURIComponent(item.workflow_id)}>查看关联执行与恢复</a></Button>)}
    {kind==='media-prompts'&&['failed','submission_unknown'].includes(data?.status)&&(data.execution?.intent_id?<Button asChild variant="outline"><a data-media-original-task href={'#/diag/task/'+encodeURIComponent(data.execution.intent_id)}>查看原任务并核对恢复</a></Button>:<p role="status">当前媒体执行任务尚未读到，请重新读取实际状态后核对原任务。</p>)}
    {record.related_has_more&&data?.correlation_id&&<Button asChild variant="outline"><a href={'#/diag/links?correlationId='+encodeURIComponent(data.correlation_id)}>查看其余实际执行器关联</a></Button>}
    {kind==='audit'&&data?.record_id&&<Button asChild variant="outline"><a href={'#/data/revisions?objectId='+encodeURIComponent(data.record_id)}>查看目标对象与修订</a></Button>}
    {requestId&&record.status==='failed'&&record.result?.error_code==='owner_life_assessment_failed'&&<Button asChild variant="outline"><a href={'#/diag/events?eventType=owner.life.request.assessment_failed&q='+encodeURIComponent(record.id)}>查看本次判断失败原因</a></Button>}</div>}
    </div>{business&&record.next_cursor&&<Button variant="outline" onClick={()=>{const query=new URLSearchParams(route.query);query.set('cursor',record.next_cursor);w.navigatePath('/diag/record/'+encodeURIComponent(kind)+'/'+encodeURIComponent(ref)+'?'+query);}}>读取下一批完整记录</Button>}<DiagnosticRecordView key={kind+':'+ref} record={record}/><p className="text-sm text-muted-foreground">诊断状态与业务结果分别判断。物理模型完成不代表后续工具或业务结算成功。</p>
   </div>}
  </DataState>
 </PageContainer>;
}
