import {useEffect,useRef,useState,useSyncExternalStore} from 'react';
import {DetailSheet,EditSheet,DataState,DetailFields,FormSection,FormField} from '@/components/patterns';
import {Button} from '@/components/ui/button';
import {Feedback} from './Presentation';
import {useWorkspace} from '../page';
import useWorkspaceRead from './useWorkspaceRead';
import {PromiseRecords,PromiseRecordContent,PromiseFormFields} from './PromiseRecords';
import {createPromiseCommand,pendingPromiseOperation} from '@/state/promise-command.mjs';
import {canPromiseAction,promiseLabel,promiseWindow} from '@/approved-ui/promise-presentation.mjs';
import {errorMessage} from '@/v3/domain-presentation.mjs';
import {zonedInput,zonedInputInstant} from '@/v3/zoned-input.mjs';
import {closeOverlays} from '@/v3/proto/components/overlay.js';
import {Textarea} from '../controls';
import DateTimeField from './DateTimeField';
import RequestStatus from './RequestStatus';

const titles={propose:'和她约定',reschedule:'请求约定改期',cancel:'取消这次约定的参与',retry:'重新请求处理约定'};
const notes={propose:'提议需要她判断；受理不等于接受或履行。',reschedule:'请求调整这条约定的时间窗，实际接受后才更新；已经发生的安排与事实保持。',cancel:'撤回你的参与，保留已经发生的事实和历史；不会取消她的其他目标。',retry:'重新请求处理这份约定；她仍可拒绝或暂缓，等待规划不等于接受。'};
function restoreFocus(event,resolve){const target=resolve?.();if(target?.isConnected&&!target.matches(':disabled,[aria-disabled="true"]')){event.preventDefault();target.focus({preventScroll:true});}}
function CommandSheet({mode,promise,readonly,onClose,onReload,onSaved,onFinished,returnFocus}){
 const w=useWorkspace(),owner=w.state.session.actorId,fid=w.current.value.id,readOnly=useRef(readonly),ack=useRef(null);
 readOnly.current=readonly;
 const [command]=useState(()=>createPromiseCommand({owner,fid,mode,promise,client:w.client,life:w.services.lifeClient,ownerCurrent:()=>w.isCurrent(owner,fid),canWrite:()=>!readOnly.current,onSaved:async result=>{ack.current=result;await onSaved(result);}}));
 const state=useSyncExternalStore(command.subscribe,command.getSnapshot,command.getSnapshot),finished=useRef(false);
 useEffect(()=>{command.start();return()=>command.dispose();},[command]);
 useEffect(()=>{if(state.finished&&!finished.current){finished.current=true;onFinished(ack.current);}},[state.finished]);
 const locked=readonly||!state.draft||state.busy;
 return <EditSheet open title={titles[mode]} description={notes[mode]} onOpenChange={open=>{if(!open)onClose();}} onCloseAutoFocus={event=>restoreFocus(event,returnFocus)} busy={state.busy} error={state.error} submitLabel={mode==='propose'?'提出约定':mode==='reschedule'?'提出改期':'确认提交'} busyLabel="正在提交…" submitDisabled={locked||!!state.pending||state.readbackPending||state.needsRebase||state.finished} onSubmit={()=>void command.submit()}>
  {state.draft&&<PromiseFormFields mode={mode} draft={state.draft} onChange={command.edit}/>}
  {state.notice&&<Feedback kind="information">{state.notice}</Feedback>}
  {state.error&&!state.busy&&<Button type="button" variant="outline" onClick={onReload}>重新读取本机记录</Button>}
  {state.pending&&<Feedback kind={state.pending.rejection?'warning':'action-required'} title="继续原提交">
   <p>{state.pending.rejection?'原提交因版本变化未被接受。输入保持，先核对最新约定。':'原提交结果尚未确认；新输入保持，先用原身份核对。'}</p>
   {!state.pending.rejection&&<Button type="button" variant="outline" disabled={locked} onClick={()=>void command.submit(true)}>查询或重试原提交</Button>}
  </Feedback>}
  {state.readbackPending&&<Feedback kind="action-required"><p>原操作已有回执，只需重新读取结果，不会重复提交。</p><Button type="button" variant="outline" disabled={state.busy} onClick={()=>void command.finishReadback()}>重新读取已受理结果</Button></Feedback>}
  {(state.pending?.rejection||state.needsRebase)&&!state.readbackPending&&<Button type="button" variant="outline" disabled={state.busy} onClick={()=>void command.reviewLatest()}>{mode==='propose'?'核对原提议结果，保留新输入':'读取最新约定，保留输入'}</Button>}
  {state.review&&<Feedback kind="warning" title="核对最新约定"><DetailFields items={[{label:'当前状态',value:promiseLabel(state.review.object.lifecycle)},{label:'当前时间窗',value:promiseWindow(state.review.object)}]}/><Button type="button" variant="outline" onClick={command.confirmLatest}>采用这份约定，保留我的输入</Button></Feedback>}
 </EditSheet>;
}

const ZONE='Asia/Shanghai',local=value=>{try{return value?zonedInput(value,ZONE):'';}catch{return '';}};
/** Arranges an accepted promise into one day's schedule; the original receipt owns any retry. */
function ArrangeSheet({fid,life,promise:p,readonly,live,onClose,onSubmitted,returnFocus}){
 const [startAt,setStartAt]=useState(()=>local(p.window_start)),[endAt,setEndAt]=useState(''),[reason,setReason]=useState(''),[busy,setBusy]=useState(false),[error,setError]=useState(''),[pending,setPending]=useState(null);
 const day=startAt.slice(0,10);
 useEffect(()=>{if(!day)return setPending(null);try{setPending(life.schedulePending(fid,day,p.request_id));}catch(cause){setError(errorMessage(cause));}},[day]);
 async function run(task){setBusy(true);setError('');try{await task();}catch(cause){if(live())setError(errorMessage(cause));}finally{if(live())setBusy(false);}}
 function submit(){
  if(readonly||pending)return;
  const text=reason.trim();if(!text)return setError('请填写安排说明。');
  return run(async()=>{
   const start=startAt?zonedInputInstant(startAt,ZONE,p.window_start):'',end=endAt?zonedInputInstant(endAt,ZONE):'';
   if(!start||!end)throw Error('请选择开始和结束时间。');
   if(Date.parse(end)<=Date.parse(start))throw Error('结束时间需要晚于开始时间。');
   // The chosen day's own schedule and life versions are read before the command is captured.
   const latest=await life.schedules(fid,{from:day,to:day});if(!live())return;
   if(typeof latest?.context_revision!=='string'||!latest.context_revision)throw Error('生活版本尚未完整读到，请重新读取后再安排。');
   const row=latest.days?.find(item=>item.local_date===day);if(!row)throw Error('没有读到所选日期，不能提交安排。');
   const request=await life.submitSchedule(fid,{localDate:day,expectedRevision:row.schedule?.revision||0,expectedLifeContextRevision:latest.context_revision,reason:text,promiseId:p.request_id,expectedPromiseRevision:p.revision,startAt:start,endAt:end});
   if(live())onSubmitted(request);
  });
 }
 const retryOriginal=()=>run(async()=>{const request=await life.retrySchedule(fid,day,p.request_id);if(live())onSubmitted(request);});
 return <EditSheet open title="为约定安排时间" description="只安排已经接受的约定；排进日程不代表已经赴约。" onOpenChange={open=>{if(!open&&!busy)onClose();}} onCloseAutoFocus={event=>restoreFocus(event,returnFocus)} busy={busy} error={error} submitLabel="请求安排" busyLabel="正在提交…" submitDisabled={readonly||!!pending} onSubmit={()=>void submit()}>
  {pending&&<Feedback kind="action-required" title="继续原提交"><p>这一天上次的安排请求还没有确认回执。先查询原提交，不会重复安排。</p><Button type="button" variant="outline" disabled={busy} onClick={()=>void retryOriginal()}>查询或重试原提交</Button></Feedback>}
  <FormSection title="时间（北京时间）" description="选择约定希望时段内的未来时间。">
   <FormField label="开始时间" required>{attrs=><DateTimeField displayFormat="chinese" {...attrs} aria-label="开始时间" value={startAt} disabled={busy||!!pending} onChange={event=>setStartAt(event.target.value)}/>}</FormField>
   <FormField label="结束时间" required>{attrs=><DateTimeField displayFormat="chinese" {...attrs} aria-label="结束时间" value={endAt} disabled={busy||!!pending} onChange={event=>setEndAt(event.target.value)}/>}</FormField>
  </FormSection>
  <FormField label="安排说明" required>{attrs=><Textarea {...attrs} maxLength={500} value={reason} disabled={busy||!!pending} onChange={event=>setReason(event.target.value)}/>}</FormField>
 </EditSheet>;
}

export default function SchedulePromises({query,readonly=false,onNavigate}){
 const w=useWorkspace(),owner=w.state.session.actorId,fid=w.current.value.id,life=w.services.lifeClient;
 const [id,setId]=useState(query.get('promiseId')||''),[form,setForm]=useState(null),[progress,setProgress]=useState(null),[actionError,setActionError]=useState(''),[arranging,setArranging]=useState(false),[scheduleProgress,setScheduleProgress]=useState(null);
 const detailTrigger=useRef(null),formTrigger=useRef(null),detailClose=useRef(null),board=useRef(null),mounted=useRef(false);
 const live=()=>mounted.current&&w.isCurrent(owner,fid);
 const promises=useWorkspaceRead({identity:['promises'],keyOf:p=>p.request_id,read:async cursor=>{
  const page=await life.promises(fid,cursor);if(!Array.isArray(page?.items)||page.items.some(p=>typeof p.request_id!=='string'||!p.request_id||p.fluctlight_id&&p.fluctlight_id!==fid))throw Error('约定目录范围尚未完整确认。');return page;
 }});
 const intentions=useWorkspaceRead({identity:['promise-intentions'],keyOf:p=>p.id,read:async()=>{
  const detail=await life.detail(fid);if(detail.id&&detail.id!==fid)throw Error('意向资料范围不匹配。');
  if(!Array.isArray(detail.intentions))throw Error('意向尚未完整返回。');
  return {items:detail.intentions,next_cursor:'',status:detail.status};
 }});
 const detail=useWorkspaceRead({identity:['promise',id],enabled:!!id,keyOf:p=>p.request_id,read:async()=>{const record=await life.readPromise(fid,id);if(record.request_id!==id||record.fluctlight_id&&record.fluctlight_id!==fid)throw Error('约定读取范围不匹配。');return {items:[record],next_cursor:''};}});
 const history=useWorkspaceRead({identity:['promise-history',id],enabled:!!id,keyOf:r=>r.id||JSON.stringify([r.request_id,r.revision,r.operation,r.occurred_at]),read:async cursor=>{
  const page=await life.promiseHistory(fid,id,cursor);if(!Array.isArray(page?.items)||page.items.some(row=>row.request_id&&row.request_id!==id||row.fluctlight_id&&row.fluctlight_id!==fid))throw Error('约定历史范围尚未完整确认。');return page;
 }});
 const readOnly=readonly||['retired','archived','已退休','已归档'].includes(intentions.extra.status),writeDisabled=readOnly||!intentions.ready,p=detail.items[0];
 useEffect(()=>{mounted.current=true;return()=>{mounted.current=false;closeOverlays();};},[]);
 useEffect(()=>{setId(query.get('promiseId')||'');},[query.toString()]);
 function select(next,event){setId(next);setActionError('');if(next)detailTrigger.current=event?.currentTarget||document.activeElement;const params=new URLSearchParams(query);params.set('tab','promises');if(next)params.set('promiseId',next);else params.delete('promiseId');onNavigate(params);}
 function edit(mode,promise,event){
  if(writeDisabled)return;setActionError('');
  try{const actual=pendingPromiseOperation({owner,fid,id:promise?.request_id||'',requested:mode});formTrigger.current=event?.currentTarget||document.activeElement;setForm({mode:actual,promise});}catch(cause){setActionError(errorMessage(cause,'本机原提交暂时无法读取，未发起新操作。'));}
 }
 async function saved({record}){if(!live())return;if(id===record.request_id)detail.adopt({items:[record],next_cursor:''});await Promise.all([promises.load(),history.load(),intentions.load()]);}
 function finished(result){setForm(null);if(result?.requestId)setProgress({id:result.requestId});}
 function arrangeTime(event){
  if(!live()||writeDisabled||!canPromiseAction(p,'arrange'))return;
  setActionError('');
  try{const original=pendingPromiseOperation({owner,fid,id:p.request_id,requested:'arrange'});if(original!=='arrange'){edit(original,p,event);return;}formTrigger.current=event.currentTarget;setArranging(true);}
  catch(cause){setActionError(errorMessage(cause,'本机原提交暂时无法读取，未发起新操作。'));}
 }
 function arranged(request){setArranging(false);setScheduleProgress({id:request.request_id});}
 const returnTo=typeof window!=='undefined'?window.location.hash:'';
 const back=query.get('returnTo'),backHref=/^#?\/(?!\/)/.test(back||'')?'#'+back.replace(/^#/,''):'';
 return <>
  {backHref&&<Button asChild variant="link" className="justify-start px-0"><a href={backHref}>返回来源页</a></Button>}
  <div ref={board}><PromiseRecords promises={promises} intentions={intentions} fid={fid} readonly={readOnly} writeDisabled={writeDisabled} onPropose={event=>edit('propose',null,event)} onOpen={select} returnTo={returnTo}/></div>
  {actionError&&!id&&<Feedback kind="error">{actionError}</Feedback>}
  <DetailSheet open={!!id} onOpenChange={open=>{if(!open)select('');}} title="约定与履行证据" onCloseAutoFocus={event=>restoreFocus(event,()=>detailTrigger.current?.isConnected?detailTrigger.current:board.current?.querySelector('button:not(:disabled)'))} footer={<Button ref={detailClose} variant="outline" onClick={()=>select('')}>关闭</Button>}>
   {actionError&&<Feedback kind="error">{actionError}</Feedback>}
   <DataState label="约定详情" loading={detail.busy||(!detail.ready&&!detail.error)} error={detail.error||undefined} hasData={!!p} onRetry={detail.retry}>
    {p&&<>
     <div className="ui-actions"><Button variant="outline" disabled={detail.busy} onClick={detail.load}>重新读取</Button>{canPromiseAction(p,'arrange')&&<Button variant="outline" disabled={writeDisabled} onClick={arrangeTime}>为约定安排时间</Button>}{['reschedule','retry','cancel'].filter(mode=>canPromiseAction(p,mode)).map(mode=><Button key={mode} variant={mode==='cancel'?'destructive':'outline'} disabled={writeDisabled} onClick={event=>edit(mode,p,event)}>{({reschedule:'请求改期',retry:'重新请求处理',cancel:'取消我的参与'})[mode]}</Button>)}</div>
     <PromiseRecordContent promise={p} history={history} fid={fid} returnTo={returnTo}/>
    </>}
   </DataState>
  </DetailSheet>
  {form&&<CommandSheet key={JSON.stringify([form.mode,form.promise?.request_id,form.readRevision||0])} mode={form.mode} promise={form.promise} readonly={writeDisabled} onClose={()=>setForm(null)} onReload={()=>setForm(old=>({...old,readRevision:(old.readRevision||0)+1}))} onSaved={saved} onFinished={finished} returnFocus={()=>formTrigger.current?.isConnected?formTrigger.current:detailClose.current}/>}
  {arranging&&p&&<ArrangeSheet key={p.request_id} fid={fid} life={life} promise={p} readonly={writeDisabled} live={live} onClose={()=>setArranging(false)} onSubmitted={arranged} returnFocus={()=>formTrigger.current?.isConnected?formTrigger.current:detailClose.current}/>}
  <DetailSheet open={!!scheduleProgress} onOpenChange={open=>{if(!open)setScheduleProgress(null);}} title="日程安排进度" description="跟进原请求，关闭不会取消后台处理。" onCloseAutoFocus={event=>restoreFocus(event,()=>formTrigger.current?.isConnected?formTrigger.current:detailClose.current)} footer={<Button variant="outline" onClick={()=>setScheduleProgress(null)}>关闭</Button>}>
   {scheduleProgress&&<RequestStatus fid={fid} requestId={scheduleProgress.id} kind="schedule" onTerminal={()=>{void detail.load();void history.load();void promises.load();}}/>}
  </DetailSheet>
  <DetailSheet open={!!progress} onOpenChange={open=>{if(!open)setProgress(null);}} title="处理进度" onCloseAutoFocus={event=>restoreFocus(event,()=>formTrigger.current?.isConnected?formTrigger.current:detailClose.current)} footer={<Button variant="outline" onClick={()=>setProgress(null)}>关闭</Button>}>
   {progress&&<RequestStatus fid={fid} requestId={progress.id} onTerminal={()=>{void promises.load();void detail.load();void history.load();void intentions.load();}}/>}
  </DetailSheet>
 </>;
}
