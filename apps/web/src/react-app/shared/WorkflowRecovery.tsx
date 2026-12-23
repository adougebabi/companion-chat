import {InlineFeedback as OperationStatus} from "@/react-app/shared/Presentation";
import {Feedback} from './Presentation';
import JsonDetails from './JsonDetails';
import {createPortal} from 'react-dom';
import {useCallback,useEffect,useId,useMemo,useRef,useState} from 'react';
import {Button} from '@/components/ui/button';
import {Card,CardHeader,CardTitle,CardContent} from '@/components/ui/card';
import {Badge} from '@/components/ui/badge';
import WorkspaceDialog from './WorkspaceDialog';
import {Label,Textarea,Disclosure,ChoiceSelect} from '../controls';
import {persistentCommand} from '@/v3/providers/persistent-command.mjs';
import {studioDraftStorage} from '@/v3/proto/components/studio-draft-storage.js';
import useOperationIssue from './useOperationIssue';
import {errorMessage,errorRecord,stateLabel} from '@/v3/domain-presentation.mjs';
import {userInstant} from '@/v3/presentation-time.mjs';
import {useWorkspace} from '../page';
import {taskEventTitle,taskRecoveryStrategy} from '@/approved-ui/task-presentation.mjs';
const actionNames:Record<string,string>={pause:'暂停',resume:'恢复',cancel:'请求取消',restart:'重试任务',reset:'从检查点重新执行'};
const commandStatus=(status:string)=>status==='sent'?'已发送到执行器':stateLabel(status);
const commandIdentity=(result:unknown)=>result&&typeof result==='object'&&'command_id'in result&&typeof result.command_id==='string'?result.command_id:'';
const successorTask=(result:unknown)=>result&&typeof result==='object'&&'status'in result&&result.status==='sent'&&'operation'in result&&result.operation==='restart'&&'successor_intent_id'in result&&typeof result.successor_intent_id==='string'&&result.successor_intent_id.trim()?result.successor_intent_id:'';
export default function WorkflowRecovery({workflowId,onChanged=()=>{},onSnapshot,hideRecoveryLink=false,domainRecovery,presentation='card',controlTarget,detailsTarget,showDetails=true,showTechnical=true,surface='business',onTaskOpen}:{workflowId:string;onChanged?:()=>unknown;onSnapshot?:(snapshot:any)=>void;hideRecoveryLink?:boolean;domainRecovery?:{href:string;label:string};presentation?:'card'|'task';controlTarget?:HTMLElement|null;detailsTarget?:HTMLElement|null;showDetails?:boolean;showTechnical?:boolean;surface?:'business'|'diagnostic';onTaskOpen?:(taskId:string)=>void}){
 const diagnostic=surface==='diagnostic';
 const w=useWorkspace(),owner=w.state.session.actorId,service=w.services.diagnosticsClient;
 const [snapshot,setSnapshot]=useState<any>(null),[reading,setReading]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState(''),[fresh,setFresh]=useState(false),[feedback,setFeedback]=useState(''),[selection,setSelection]=useState<any>(null),[reason,setReason]=useState(''),[pending,setPending]=useState<any>(null),[history,setHistory]=useState<any[]>([]),[cursor,setCursor]=useState(''),[historyRead,setHistoryRead]=useState(false),[historyBusy,setHistoryBusy]=useState(false),[point,setPoint]=useState<number|null>(null),[releaseReview,setReleaseReview]=useState<any>(null);
 const formId=useId(),actionTrigger=useRef<HTMLButtonElement|null>(null),[successor,setSuccessor]=useState('');
 const scopeRef=useRef(workflowId),acknowledged=useRef<{revision:number;runId:string;action:string;commandId:string}|null>(null);scopeRef.current=workflowId;
 const [readFailure,setReadFailure]=useState<any>(null);
 useOperationIssue({needed:!!readFailure,title:'任务恢复状态读取失败',identity:'workflow-read:'+workflowId,persist:true,data:{failure:readFailure}});
 const previousRun=useRef<string|undefined>(undefined),active=useRef(false),readEpoch=useRef(0),changed=useRef(onChanged),snapshotChanged=useRef(onSnapshot);changed.current=onChanged;snapshotChanged.current=onSnapshot;
 const live=useCallback(()=>active.current&&w.state.session?.actorId===owner&&scopeRef.current===workflowId,[w,owner,workflowId]);
 const command=useMemo(()=>persistentCommand({key:`fluctlight-studio:${owner}:workflow-control:${workflowId}:command`,storage:studioDraftStorage,execute:(value:any,key:string)=>{if(w.state.session?.actorId!==owner)throw Error('会话已切换，请回原账号核对');return service.control(workflowId,value.action,{...value.body,idempotencyKey:key});}}),[w,owner,workflowId,service]);
 const read=useCallback(async()=>{
  const token=++readEpoch.current;setFresh(false);setReading(true);
  try{
   const next=await service.workflow(workflowId);if(!live()||token!==readEpoch.current)return;
   const runId=next.runtime_state==='available'&&typeof next.runtime?.run_id==='string'&&next.runtime.run_id;
   if(runId&&previousRun.current!==runId){setHistory([]);setCursor('');setHistoryRead(false);setPoint(null);}if(runId)previousRun.current=runId;
   const knownSuccessor=(next.commands||[]).filter((entry:any)=>entry.status==='sent').map((entry:any)=>successorTask(entry.result)).find(Boolean);
   if(knownSuccessor)setSuccessor(knownSuccessor);
   setReadFailure(null);setSnapshot(next);snapshotChanged.current?.(next);setFresh(true);setError('');
   const original=acknowledged.current,accepted=original&&(next.commands||[]).find((entry:any)=>entry.id===original.commandId&&entry.status==='sent');
   // Signals change runtime control state without changing its run or the
   // original intent revision. A restart owns a separate successor task.
   const observed=original&&(next.intent?.revision>original.revision||runId&&runId!==original.runId||
    next.runtime_state==='available'&&(original.action==='pause'&&next.runtime?.control_state==='paused'||original.action==='resume'&&next.runtime?.control_state==='running'||original.action==='cancel'&&['canceled','cancelled','terminated','completed'].includes(next.runtime?.status))||
    original.action==='restart'&&!!successorTask(accepted?.result));
   if(observed){acknowledged.current=null;setFeedback('');}
   return next;
  }catch(cause){if(live()&&token===readEpoch.current){snapshotChanged.current?.(null);setReadFailure(errorRecord(cause));setError(errorMessage(cause));}}
  finally{if(live()&&token===readEpoch.current)setReading(false);}
 },[service,workflowId,live]);
 useEffect(()=>{active.current=true;acknowledged.current=null;setFeedback('');setSuccessor('');setPending(command.pending());if(diagnostic||presentation!=='task')void read();return()=>{active.current=false;readEpoch.current++;};},[command,read,diagnostic,presentation]);
 async function submit(retry=false){if(busy||!live()||!retry&&(!reason.trim()||command.pending()))return;setBusy(true);setError('');setFeedback('');
  try{const value=selection,submitted=retry?command.pending()?.value:{action:value.action,body:{sourceRunId:value.snapshot.runtime.run_id,expectedRevision:value.snapshot.intent.revision,reason:reason.trim(),...(value.action==='reset'?{historyPoint:point}:{})}};const result=await(retry?command.retry():command.submit(submitted));if(!live())return;acknowledged.current={revision:submitted.body.expectedRevision,runId:submitted.body.sourceRunId,action:submitted.action,commandId:commandIdentity(result)};const child=successorTask(result);if(child)setSuccessor(child);setSelection(null);setReason('');setFeedback('操作已提交，等待最新任务状态；受理不表示执行完成。');await read();try{await changed.current();}catch(cause){if(live())setError('操作已有回执；任务读回失败：'+errorMessage(cause));}}
  catch(cause){if(live())setError(errorMessage(cause));}finally{if(live()){setPending(command.pending());setBusy(false);}}}
 async function retryKnown(id:string){if(busy||!live())return;setBusy(true);try{await service.retryControl(workflowId,id);if(live()){await read();await changed.current();}}catch(cause){if(live())setError(errorMessage(cause));}finally{if(live())setBusy(false);}}
 async function readHistory(){if(!diagnostic||historyBusy||!snapshot?.runtime?.run_id||historyRead&&!cursor)return;const run=snapshot.runtime.run_id,token=readEpoch.current;setHistoryBusy(true);try{const page=await service.history(workflowId,run,cursor);if(!live()||token!==readEpoch.current)return;setHistory(values=>[...values,...page.items]);setCursor(page.next_cursor||'');setHistoryRead(true);}catch(cause){if(live())setError('执行历史读取失败：'+errorMessage(cause));}finally{if(live())setHistoryBusy(false);}}
 const recovery=snapshot?.recovery?.mode==='domain_recovery'?snapshot.recovery:domainRecovery?{...domainRecovery,mode:'domain_recovery'}:snapshot?.recovery;
 const allowed=(snapshot?.allowed_actions||[]).filter((action:string)=>Object.hasOwn(actionNames,action)&&(diagnostic||action!=='reset'));
 const describeRecovery=(value:any)=>taskRecoveryStrategy(diagnostic?value:{...value,allowed_actions:(value?.allowed_actions||[]).filter((action:string)=>action!=='reset')},recovery);
 const taskMode=presentation==='task',recoveryPath=String(recovery?.href||'').replace(/^#/,''),openTask=onTaskOpen||(diagnostic?(id:string)=>w.navigatePath('/diag/task/'+encodeURIComponent(id)):undefined);
 async function refreshTaskState(){const next=await read(),token=readEpoch.current;if(taskMode&&next&&live())try{await changed.current();}catch(cause){if(live()&&token===readEpoch.current)setError('任务状态已读回，详情读取失败：'+errorMessage(cause));}}
 const controls=<div className={taskMode?"replica-task-recovery-controls":"grid gap-4"}>
  {taskMode&&(!snapshot||error)&&<Button type="button" variant="outline" disabled={busy||reading} onClick={()=>void refreshTaskState()}>{!diagnostic&&!snapshot&&!error?"查看可用恢复操作":"重新读取恢复状态"}</Button>}
  {!diagnostic&&!snapshot&&domainRecovery&&<Button asChild variant="outline"><a href={domainRecovery.href}>{domainRecovery.label}</a></Button>}
  {(busy||reading)&&!selection&&<Feedback kind="progress">正在核对原任务及实际状态…</Feedback>}{error&&!selection&&!busy&&!reading&&<Feedback kind={pending?pending.rejection?"warning":"action-required":feedback?"action-required":snapshot?"warning":"error"} title={pending?"原任务操作仍需核对":feedback?"原操作已有回执":"任务状态暂未读全"} failure={readFailure?undefined:error}>{pending?'原输入和身份会保留，可核对下方原操作。':'原任务不会因读取失败而改变，可以重新读取恢复状态。'}</Feedback>}{feedback&&!error&&<OperationStatus kind="progress">{feedback}</OperationStatus>}
  {snapshot&&<>
  {!taskMode&&<div className="flex flex-wrap gap-3"><Badge variant="outline">任务：{stateLabel(snapshot.intent?.status)}</Badge><Badge variant="secondary">执行器：{snapshot.runtime_state==='available'?stateLabel(snapshot.runtime?.status):'暂未读到'}</Badge></div>}
  {!hideRecoveryLink&&recovery?.href&&(diagnostic||!recoveryPath.startsWith('/diag'))&&<Button type="button" variant={recovery.mode==='domain_recovery'?'default':'outline'} className="justify-start" onClick={()=>w.navigatePath(String(recovery.href).replace(/^#/,''))}>{domainRecovery&&String(domainRecovery.href).replace(/^#/,'')===String(recovery.href).replace(/^#/,'')?domainRecovery.label:recovery.label||'回到业务页面处理'}</Button>}
  {successor&&<Feedback kind="information"><p>新的尝试使用独立任务，原记录与实际结果分别保留。</p>{openTask&&<Button type="button" variant="outline" onClick={()=>openTask(successor)}>查看新任务</Button>}</Feedback>}
  {pending?<Feedback kind={pending.rejection?"warning":"action-required"}><p>原操作结果尚未确认，提交内容和身份已保留。</p>{pending.rejection?<Button type="button" variant="outline" disabled={busy} onClick={async event=>{actionTrigger.current=event.currentTarget;const value=await read();if(value&&live())setReleaseReview({value,key:pending.idempotencyKey});}}>核对新状态并审阅原提交</Button>:<Button type="button" disabled={busy} onClick={()=>void submit(true)}>核对或重试原提交</Button>}</Feedback>:<div className="flex flex-wrap gap-3">{allowed.map((action:string)=><Button key={action} type="button" variant={action==='restart'?'default':'outline'} disabled={busy||!fresh||!!acknowledged.current||!snapshot.runtime?.run_id||action==='reset'&&point===null} onClick={event=>{actionTrigger.current=event.currentTarget;setSelection({action,snapshot});setReason('');}}>{actionNames[action]}</Button>)}</div>}
  {!taskMode&&!allowed.length&&!pending&&<p className="text-sm text-muted-foreground">{recovery?.mode==='domain_recovery'?'此任务通过上方业务入口继续准备，原结果和失败记录会保留。':'当前执行状态没有可用的通用控制。请从原业务来源核对结果。'}</p>}
  </>}
 </div>;
 const facts=(!taskMode||showDetails)?<div className="grid gap-4">
 {snapshot&&<>
 {taskMode&&<><dl className="replica-task-times"><div><dt>执行方式</dt><dd>{snapshot.runtime_state==='available'?'后台工作流 · '+stateLabel(snapshot.runtime?.status):'后台工作流，执行器状态暂未读到'}</dd></div><div><dt>恢复策略</dt><dd>{describeRecovery(snapshot)}</dd></div></dl>{diagnostic&&showTechnical&&<><Button type="button" variant="ghost" className="self-start" disabled={busy||reading} onClick={()=>void refreshTaskState()}>重新读取恢复状态</Button>{!allowed.length&&!pending&&<p className="replica-inbox-caption">{recovery?.mode==='domain_recovery'?'通过关联业务入口处理，原结果和失败记录会保留。':'当前执行状态没有可用的通用控制。'}</p>}</>}</>}
  {diagnostic&&(!taskMode||showTechnical)&&<div><Disclosure title="执行历史与检查点"><div className="grid gap-3"><p className="text-sm text-muted-foreground">仅能选择当前执行历史中已完成的检查点。</p><Button type="button" variant="outline" disabled={historyBusy||!snapshot.runtime?.run_id||historyRead&&!cursor} onClick={()=>void readHistory()}>{historyBusy?'正在读取…':historyRead&&cursor?'读取更多历史':historyRead?'历史已读完':'读取执行历史'}</Button>{history.filter(row=>row.resettable).length>0&&allowed.includes('reset')&&<ChoiceSelect aria-label="重置检查点" value={point} onChange={(e:any)=>setPoint(e.target.value)}><option>请选择已完成检查点</option>{history.filter(row=>row.resettable).map((row,index)=><option key={row.id} value={Number(row.id)}>{taskMode?`检查点 ${index+1}`:`事件 ${row.id}`} · {userInstant(row.at)}</option>)}</ChoiceSelect>}{history.map((event:any)=><div key={event.id}><p>{taskMode?taskEventTitle({event_type:event.type}):`#${event.id} · ${event.type}`} · {userInstant(event.at)}</p>{taskMode?<JsonDetails value={event} title="事件详情" downloadOnly/>:<Disclosure title="事件详情"><pre className="approved-json">{JSON.stringify(event.details,null,2)}</pre></Disclosure>}</div>)}</div></Disclosure>
  <Disclosure title="管理命令与技术详情"><div className="grid gap-3">{(snapshot.commands||[]).map((entry:any)=><div key={entry.id}><p>{actionNames[entry.action]||(taskMode?'管理操作':entry.action)} · {commandStatus(entry.status)}</p><p>{taskMode?'操作原因已保留在原始记录中。':entry.reason}</p>{['prepared','unknown'].includes(entry.status)&&<Button type="button" variant="outline" disabled={busy} onClick={()=>void retryKnown(entry.id)}>核对原命令</Button>}{taskMode?<JsonDetails value={entry} title="原命令回执" downloadOnly/>:<Disclosure title="原命令回执"><pre className="approved-json">{JSON.stringify(entry,null,2)}</pre></Disclosure>}</div>)}{taskMode?<JsonDetails value={snapshot} title="完整恢复记录" downloadOnly/>:<pre className="approved-json">{JSON.stringify(snapshot,null,2)}</pre>}</div></Disclosure></div>}</>}
 </div>:null;
 const dialogs=<>
  <WorkspaceDialog className="replica-overlay" busy={busy} open={!!selection} onOpenChange={open=>{if(!open&&!busy)setSelection(null);}} returnFocus={()=>actionTrigger.current} title={actionNames[selection?.action]||'任务操作'} description={describeRecovery(selection?.snapshot)} footer={<><Button type="button" variant="outline" disabled={busy} onClick={()=>setSelection(null)}>取消</Button><Button type="submit" form={formId} disabled={busy||!reason.trim()||!!pending}>确认{actionNames[selection?.action]}</Button></>}>
    <form id={formId} className="grid gap-4" onSubmit={event=>{event.preventDefault();void submit();}}>{busy&&<Feedback kind="progress">正在提交原任务操作，实际执行状态会另行读回。</Feedback>}{error&&!busy&&<Feedback kind={pending?pending.rejection?"warning":"action-required":"error"}>{error}</Feedback>}<Label htmlFor="workflow-reason">操作原因<Textarea id="workflow-reason" required value={reason} onChange={event=>setReason(event.target.value)}/></Label></form>
  </WorkspaceDialog>
  <WorkspaceDialog className="replica-overlay" open={!!releaseReview} onOpenChange={open=>!open&&setReleaseReview(null)} returnFocus={()=>actionTrigger.current} title="核对原操作与最新状态" description="只有已明确拒绝的原操作可以解除；解除后需重新选择操作并确认。"><p>最新任务：{stateLabel(releaseReview?.value.intent?.status)}</p><Button type="button" onClick={()=>{if(live()&&command.pending()?.idempotencyKey===releaseReview?.key){command.releaseRejected();setPending(command.pending());setReleaseReview(null);}}}>已核对，解除被拒绝的原提交</Button></WorkspaceDialog>
 </>;
 if(taskMode)return <>{controlTarget?createPortal(controls,controlTarget):controls}{detailsTarget?createPortal(facts,detailsTarget):facts}{dialogs}</>;
 return <Card className="min-w-0"><CardHeader><div className="flex flex-wrap items-center justify-between gap-3"><CardTitle>任务恢复</CardTitle><Button type="button" variant="outline" disabled={busy||reading} onClick={()=>void read()}>重新读取恢复状态</Button></div></CardHeader><CardContent className="grid gap-4">{controls}{facts}{dialogs}</CardContent></Card>;
}
