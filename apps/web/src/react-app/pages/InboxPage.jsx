import TaskDetailPage from './TaskDetailPage';
import {useEffect,useRef,useState} from 'react';
import {ArrowRight,CheckCheck,ChevronRight,Leaf,ShieldCheck,Clock3,RefreshCw,MessageCircle,Image,BookOpen,Target,Users,CalendarDays,Package,TriangleAlert} from 'lucide-react';
import {Button} from '@/components/ui/button';
import {Tabs,TabsTrigger,TabsContent} from '@/components/ui/tabs';
import {ResponsiveTabsList,RecordList,RecordListItem} from '@/components/patterns';
import {Surface,ChoiceSelect,Badge} from '../controls';
import {useWorkspace} from '../page';
import useWorkspaceRead from '../shared/useWorkspaceRead';
import useManagementView from '../shared/useManagementView';
import {useIsMobile} from '../hooks/use-mobile';
import WorkspacePageHeader from '../shared/WorkspacePageHeader';
import WorkspaceDialog from '../shared/WorkspaceDialog';
import {EmptyState,InlineFeedback,Feedback,ReaderFeedback} from '../shared/Presentation';
import LoadingState from '../shared/LoadingState';
import JsonDetails from '../shared/JsonDetails';
import {notificationPath} from '@/approved-ui/presentation.mjs';
import {pendingCategory,pendingSummary,pendingRecordPresentation} from '@/v3/pending-presentation.mjs';
import {inboxViewFromHash,inboxViewPath,pendingInboxPath,inboxSourcePath} from '@/approved-ui/inbox-location.mjs';
import {readNotificationPreviews} from '@/approved-ui/notification-previews.mjs';
import {notificationTitle} from '@/approved-ui/notification-title.mjs';
import {noticeBodyText,noticeSummaryText} from '@/lib/public-body.mjs';
import {userInstant} from '@/v3/presentation-time.mjs';
import {errorMessage,stateLabel,domainName} from '@/v3/domain-presentation.mjs';
const kinds={capability:'能力请求',persona_proposal:'人格与身份提议',studio_apply:'待应用定义',failed_task:'服务异常',owner_request:'正在处理的请求'};
const sourceIcons={'conversation.reply.published':MessageCircle,'moment.published':MessageCircle,'moment.comment.created':MessageCircle,'moment.reaction.created':MessageCircle,'capability.requested':ShieldCheck,'owner.request.settled':CalendarDays,'media.asset.ready':Image,'world.npc.encountered':Users,'diary.generated':BookOpen,'goal.evaluated':Target};
const pendingIcons={capability:ShieldCheck,persona_proposal:ShieldCheck,studio_apply:Package,failed_task:TriangleAlert,owner_request:Clock3};
function NoticeIcon({kind}){const Icon=Object.hasOwn(sourceIcons,kind)?sourceIcons[kind]:Leaf;return <Icon size={19}/>;}
function noticeSource(row,previews){return {body:previews[row.id]??row.body,reply:row.source_kind==='conversation.reply.published'||Object.hasOwn(previews,row.id)};}
function noticeBody(row,previews){const {body,reply}=noticeSource(row,previews);return noticeBodyText(body,reply);}
function noticeSummary(row,previews){const {body,reply}=noticeSource(row,previews);return noticeSummaryText(body,reply);}
function noticeTime(row){
 return [row.source_occurred_at,row.occurred_at,row.created_at].find(value=>typeof value==='string'&&Number.isFinite(Date.parse(value)));
}
const taskSourcePattern=/^\/diag\/task\/([^/?]+)(?:\?.*)?$/;
const sourceReturnPath=(path,returnTo='#/inbox')=>inboxSourcePath(path,returnTo);

function NoticeDetail({row,previews,read}){
 const body=noticeBody(row,previews),occurredAt=noticeTime(row);
 return <>
  {body&&<p className="replica-inbox-body">{body}</p>}
  <p className="replica-inbox-caption">
   {occurredAt&&<>发生时间：<time dateTime={occurredAt}>{userInstant(occurredAt)}</time> · </>}
   {read?'已读':'未读'}
   {row.quiet === true && ' · 静默通知'}
  </p>
  <JsonDetails value={row} title="原始通知记录（诊断）" downloadOnly/>
 </>;
}
function PendingGroup({group,fid,onOpen,returnTo,onReadGroup}){
 const w=useWorkspace(),source=useRef(group),Icon=Object.hasOwn(pendingIcons,group.kind)?pendingIcons[group.kind]:ShieldCheck;
 const report=useRef(onReadGroup);report.current=onReadGroup;
 const rows=useWorkspaceRead({identity:['pending',fid,group.kind],characterScoped:false,read:async cursor=>{
  const current=source.current;
  const g=current&&!cursor?current:(await w.services.operationsClient.pending(fid,group.kind,cursor)).groups.find(g=>g.kind===group.kind);
  source.current=null;
  if(!g||g.status!=='ok')throw Error(g?.message||'该来源尚未完整读到');
  return {items:g.items||[],next_cursor:g.next_cursor,group:{kind:g.kind,status:g.status,count:g.count}};
 }});
 useEffect(()=>{if(rows.ready&&rows.extra.group)report.current?.(rows.extra.group);},[rows.ready,rows.extra.group]);
 const label=Object.hasOwn(kinds,group.kind)?kinds[group.kind]:'待处理来源',status=rows.ready?rows.extra.group||group:group;
 const visit=(event,href)=>{if(event.defaultPrevented||event.button!==0||event.metaKey||event.ctrlKey||event.shiftKey||event.altKey)return;event.preventDefault();onOpen(href,event.currentTarget);};
 return <section className="replica-pending-group" data-pending-kind={group.kind}><h3>{label} <Badge variant="secondary">{status.status==='ok'?status.count:'尚未读全'}</Badge></h3><RecordList label={label}>{rows.items.map((row,index)=>{
  const item=pendingRecordPresentation(row,group.kind,w.state.characters.find(c=>c.id===row.fluctlight_id)?.name,returnTo);
  const metadata=[item.source,item.role,item.time&&<time key="time">{item.time}</time>].filter(Boolean);
  return <RecordListItem key={(row.id||row.source_id||'record')+':'+index}
    title={item.title&&(item.href?<Button asChild variant="link" className="h-auto min-w-0 max-w-full justify-start whitespace-normal px-0 text-left"><a href={item.href} onClick={event=>visit(event,item.href)}><Icon size={17} aria-hidden="true"/><span className="min-w-0 [overflow-wrap:anywhere]">{item.title}</span></a></Button>:item.title)}
    meta={metadata.length?<>{metadata.map((value,index)=><span key={index}>{index>0?' · ':''}{value}</span>)}</>:undefined}
    status={item.status||undefined}
    actions={item.href&&<Button asChild variant="outline"><a href={item.href} onClick={event=>visit(event,item.href)}>打开来源</a></Button>}>
    {item.service&&<p className="replica-inbox-caption">后台服务未完成这项工作，可在服务状态中查看恢复方式。</p>}
    <JsonDetails value={row} title="原始事项记录（诊断）" downloadOnly/>
  </RecordListItem>;
 })}</RecordList><ReadFeedback source={rows}/>{rows.ready&&!rows.items.length&&<p className="replica-inbox-caption">当前没有这类事项。</p>}{rows.cursor&&<Button variant="ghost" disabled={rows.busy} onClick={rows.more}>读取更多{label}</Button>}</section>;
}
function ReadFeedback({source}){return <>{source.busy&&!source.ready&&<LoadingState label="正在读取…"/>}<ReaderFeedback source={source} label="通知来源"/></>;}
export default function InboxPage(){
 const mobile=useIsMobile();
 const [taskControlTarget,setTaskControlTarget]=useState(null);
 const w=useWorkspace(),api=w.services.operationsClient,owner=w.state.session?.actorId;
 const [preferences,setPreferences]=useManagementView('inbox',{mode:'all',fid:''});
 const [routeView,setRouteView]=useState(()=>inboxViewFromHash(location.hash));
 const view={...preferences,...routeView},mode=['all','unread','pending'].includes(view.mode)?view.mode:'all',fid=view.fid||'';
 useEffect(()=>{const sync=()=>setRouteView(inboxViewFromHash(location.hash));window.addEventListener('hashchange',sync);return()=>window.removeEventListener('hashchange',sync);},[owner]);
 useEffect(()=>{if(Object.keys(routeView).length)setPreferences(routeView);},[owner,routeView.mode,routeView.fid]);
 function changeView(patch){
  setPreferences(patch);
  if(Object.keys(routeView).length){const next={mode,fid,...patch};setRouteView(next);w.navigatePath(inboxViewPath(next,new URLSearchParams(location.hash.split('?')[1]||'')));}
 }
 const setMode=mode=>changeView({mode}),setFid=fid=>changeView({fid}),returnTo=mode==='pending'?'#'+pendingInboxPath(fid):'#/inbox';
 const [taskId,setTaskId]=useState(null),[selected,setSelected]=useState(null),[busy,setBusy]=useState(false),[message,setMessage]=useState(null),[previews,setPreviews]=useState({}),[readIds,setReadIds]=useState([]),[pendingVersion,setPendingVersion]=useState(0);
 const [taskQuery,setTaskQuery]=useState(null);
 const trigger=useRef(null),active=useRef(true),scope=useRef(owner);scope.current=owner;
 const live=()=>active.current&&w.state.session?.actorId===owner&&scope.current===owner;
 useEffect(()=>{active.current=true;return()=>{active.current=false;};},[owner]);
 const notices=useWorkspaceRead({identity:['inbox-notices',fid],characterScoped:false,read:cursor=>api.notifications(cursor,false,fid)});
 const pending=useWorkspaceRead({identity:['inbox-pending',fid,pendingVersion],characterScoped:false,read:async()=>{const value=await api.pending(fid);return {items:value.groups.map(g=>({...g,id:g.kind})),next_cursor:''};}});
 const groups=pending.items,summary=pendingSummary(groups);
 function readGroup(group){
  if(!live()||pending.busy||pending.error)return;
  const previous=groups.find(value=>value.kind===group.kind);
  if(!previous||previous.status===group.status&&previous.count===group.count)return;
  pending.adopt({items:groups.map(value=>value.kind===group.kind?{...value,status:group.status,count:group.count}:value),next_cursor:'',...pending.extra});
 }
 useEffect(()=>{let current=true;void readNotificationPreviews(w.client,notices.items,()=>current&&live()).then(value=>{if(current&&live())setPreviews(value);});return()=>{current=false;};},[notices.items,owner]);
 const isRead=row=>!!row.read_at||readIds.includes(row.id);
 const rows=notices.items.filter(row=>(mode!=='unread'||!isRead(row))&&(!fid||row.fluctlight_id===fid));
 const scopedNotices=notices.items.filter(row=>!fid||row.fluctlight_id===fid);
 const unread=scopedNotices.filter(row=>!isRead(row)).length;
 const unreadTotal=!fid&&w.state.notificationCount?w.state.notificationCount.count:notices.ready?unread+(notices.cursor?'+':''):'待读取';
 const canMarkAll=w.state.notificationCount?w.state.notificationCount.count>0:unread>0;
 async function mark(row){try{await w.markNotificationRead(row.id);if(live()){setReadIds(old=>[...new Set([...old,row.id])]);setMessage(null);}}catch(cause){if(live())setMessage({kind:'error',text:'通知可继续查看，已读状态暂未确认。',detail:errorMessage(cause),action:()=>void mark(row),actionLabel:'重新标记这条通知'});}}
 function open(row,event){trigger.current=event.currentTarget;setSelected(row);if(!isRead(row))void mark(row);}
 function goSource(href,sourceTrigger){const path=notificationPath(href),task=path?.match(taskSourcePattern);if(task){try{if(sourceTrigger)trigger.current=sourceTrigger;const query=new URLSearchParams(path.split('?')[1]||'');query.set('returnTo',returnTo);setTaskQuery(query);setTaskId(decodeURIComponent(task[1]));}catch{setMessage({kind:'warning',text:'任务来源暂时无法解析，原通知会保留。',action:()=>void notices.load(),actionLabel:'重新读取通知来源'});}return;}if(path)w.navigatePath(sourceReturnPath(path,returnTo));else setMessage({kind:'warning',text:'这项记录没有可访问的来源链接。',action:()=>void notices.load(),actionLabel:'重新读取通知来源'});}
 async function markAll(){if(busy||!notices.extra.as_of)return;setBusy(true);setMessage(null);const ids=notices.items.map(row=>row.id),before=notices.extra.as_of;try{await w.markAllNotificationsRead(before);if(live()){setReadIds(old=>[...new Set([...old,...ids])]);setMessage(null);await notices.load();}}catch(cause){if(live())setMessage({kind:'error',text:'批量已读状态暂未确认，通知内容仍可查看。',detail:errorMessage(cause),action:()=>void notices.load(),actionLabel:'重新读取通知'});}finally{if(live())setBusy(false);}}
 const sourcePath=notificationPath(selected?.link);
 return <Tabs value={mode} onValueChange={setMode} className="replica-inbox"><WorkspacePageHeader eyebrow="通知与待处理" title="有些事，想让你知道。" description="新的近况、需要决定的事，以及可以继续的准备。" actions={<Button variant="outline" disabled={busy||!canMarkAll||!notices.extra.as_of} onClick={markAll}><CheckCheck size={15}/>{busy?'正在确认已读…':'全部标为已读'}</Button>}/>
 <div className="replica-inbox-toolbar"><ResponsiveTabsList value={mode} variant="line" aria-label="通知分类" className={mobile?"col-span-2 w-full min-w-0":"min-w-0"}><TabsTrigger value="all">全部通知 <Badge variant="secondary">{scopedNotices.length}{notices.cursor?"+":""}</Badge></TabsTrigger><TabsTrigger value="unread">未读 <Badge variant="secondary">{unreadTotal}</Badge></TabsTrigger><TabsTrigger value="pending">待处理 <Badge variant="secondary" aria-label={summary.attentionKnown?`${summary.attention}项需要你决定`:"待处理来源尚未读全"}>{summary.attentionKnown?summary.attention:"…"}</Badge></TabsTrigger></ResponsiveTabsList><ChoiceSelect size="default" className="data-[size=default]:h-9" aria-label="通知角色范围" value={fid} onChange={e=>setFid(e.target.value)}><option value="">所有角色</option>{w.state.characters.map(c=><option value={c.id} key={c.id}>{c.name}</option>)}</ChoiceSelect><Button variant="ghost" size="icon" aria-label="重新读取通知" onClick={()=>{void notices.load();void w.refreshNotificationCount();}} disabled={notices.busy}><RefreshCw size={15}/></Button></div>
 {w.state.notificationCountError&&<Feedback kind="warning" actions={<Button variant="outline" disabled={w.state.notificationCountLoading} onClick={()=>void w.refreshNotificationCount()}>重新读取未读计数</Button>} details={<pre>{w.state.notificationCountError}</pre>}>未读计数暂未更新，保留上次已确认的数量。</Feedback>}
 {message&&<Feedback kind={message.kind} actions={message.action&&<Button variant="outline" onClick={message.action}>{message.actionLabel}</Button>} details={message.detail&&<pre>{message.detail}</pre>}>{message.text}</Feedback>}
 <TabsContent value={mode}><div className="replica-inbox-layout" data-mode={mode}>{mode!=="pending"&&<Surface className="replica-notice-panel"><ReadFeedback source={notices}/>{rows.map(row=>{
  const occurredAt=noticeTime(row);
  return <article className={'replica-notice'+(!isRead(row)?' unread':'')} key={row.id}><button className="replica-notice-main" onClick={event=>open(row,event)}><span className="replica-notice-icon" data-source-kind={row.source_kind}><NoticeIcon kind={row.source_kind}/></span><div><div className="replica-notice-title"><h3>{notificationTitle(row,w.state.characters)}</h3>{!isRead(row)&&<span className="replica-unread-dot"/>}</div><p className="replica-notice-summary">{noticeSummary(row,previews)}</p><small>{w.state.characters.find(c=>c.id===row.fluctlight_id)?.name||'工作区'}{occurredAt&&<> · <time dateTime={occurredAt}>{userInstant(occurredAt)}</time></>}</small></div><ChevronRight size={15}/></button><div className="replica-notice-actions">{isRead(row)?<span>已读</span>:<Button variant="ghost" size="sm" onClick={()=>void mark(row)}>标为已读</Button>}</div></article>;
 })}{notices.ready&&!rows.length&&<EmptyState variant="page"><h3>{mode==='unread'?'未读已经看完了':'暂时没有通知'}</h3><p>生活中的新近况，会继续出现在这里。</p>{mode==='unread'&&<Button variant="outline" onClick={()=>setMode('all')}>查看全部通知</Button>}</EmptyState>}{notices.cursor&&<Button variant="ghost" disabled={notices.busy} onClick={notices.more}>读取更多通知</Button>}<p className="replica-inbox-caption">显示已读取的通知；全部标为已读会标记本次服务端读取时点之前的全部工作区通知，包含其他角色。</p></Surface>}
 <aside className="replica-inbox-aside"><Surface><div className="replica-inbox-section-heading"><h2>需要你决定</h2><Badge variant="secondary">{summary.attentionKnown?summary.attention:'尚未读全'}</Badge></div><ReadFeedback source={pending}/>{pending.ready&&!summary.attentionKnown&&<p role="status" className="replica-inbox-caption">需要你决定的事项暂未完整读到</p>}{groups.filter(g=>pendingCategory(g.kind)==='attention'&&(g.status!=='ok'||g.count>0)).map(g=><PendingGroup key={fid+':'+pendingVersion+':'+g.kind} group={g} fid={fid} onOpen={goSource} returnTo={returnTo} onReadGroup={readGroup}/>)}{summary.attentionKnown&&!summary.attention&&<div className="replica-pending-empty"><CheckCheck size={18}/><div><h3>眼下都安排好了</h3><p>没有等待你处理的事项。</p></div></div>}<p className="replica-inbox-caption">标为已读不会代替处理。完成对应事项后，它才会从这里移出。</p><Button variant="ghost" onClick={()=>setPendingVersion(v=>v+1)}>重新读取待处理来源</Button></Surface>{['progress','service'].filter(category=>groups.some(g=>pendingCategory(g.kind)===category&&(g.status!=='ok'||g.count>0))).map(category=><Surface key={category}><h2>{category==='progress'?'正在处理的请求':'服务状态'}</h2>{category==='service'&&<p className="replica-inbox-caption">后台运行异常由服务处理，可查看原任务与恢复方式。</p>}{groups.filter(g=>pendingCategory(g.kind)===category&&(g.status!=='ok'||g.count>0)).map(g=><PendingGroup key={fid+':'+pendingVersion+':'+g.kind} group={g} fid={fid} onOpen={goSource} returnTo={returnTo} onReadGroup={readGroup}/>)}</Surface>)}{w.current.value.id&&<Surface className="replica-inbox-note"><span className="replica-eyebrow">回到日常</span><h3>也可以先去看看她。</h3><p>日常会继续。需要恢复的原任务，会好好留在这里。</p><Button variant="outline" onClick={()=>w.navigate('聊天')}>和{w.current.value.name}聊聊 <ArrowRight size={13}/></Button></Surface>}</aside></div></TabsContent>
 <WorkspaceDialog open={!!selected||!!taskId} onOpenChange={open=>{if(!open){setTaskId(null);setSelected(null);}}} title={taskId?'任务记录':notificationTitle(selected,w.state.characters)} description={taskId?'从通知查看实际任务，已读与业务处理分别记录。':'通知内容与正式来源。已读和处理结果分别记录。'} returnFocus={()=>trigger.current} footer={taskId?<><div ref={setTaskControlTarget} className="replica-task-footer-target"/><Button variant="outline" onClick={()=>setTaskId(null)}>{selected?'返回通知详情':'返回通知'}</Button></>:<><Button variant="outline" onClick={()=>setSelected(null)}>返回通知</Button>{sourcePath&&(taskSourcePattern.test(sourcePath)
   ? <Button onClick={()=>goSource(sourcePath)}>查看原始来源 <ArrowRight size={14}/></Button>
   : <Button asChild><a href={'#'+sourceReturnPath(sourcePath,returnTo)}>查看原始来源 <ArrowRight size={14}/></a></Button>
  )}</>}>
  {taskId?<TaskDetailPage key={taskId} embedded controlTarget={taskControlTarget} route={{feature:{params:{taskId}},query:taskQuery||new URLSearchParams({returnTo})}}/>:selected&&<NoticeDetail row={selected} previews={previews} read={isRead(selected)}/>}
 </WorkspaceDialog>
 </Tabs>;
}
