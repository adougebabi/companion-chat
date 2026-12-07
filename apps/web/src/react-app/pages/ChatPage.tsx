import useOperationIssue from '../shared/useOperationIssue';
import {DeveloperDetailsContext} from '../shared/JsonDetails';
import { DetailSheet } from '@/components/patterns';
import { useIsMobile } from '../hooks/use-mobile';
import {MessageScrollerProvider,MessageScroller,MessageScrollerViewport,MessageScrollerContent,MessageScrollerItem,MessageScrollerButton} from '@/components/ui/message-scroller';
import {Message,MessageContent,MessageHeader} from '@/components/ui/message';
import {Bubble,BubbleContent} from '@/components/ui/bubble';
import {AttachmentGroup} from '@/components/ui/attachment';
import ChatAttachment from '../shared/ChatAttachment';
import ChatReplyExpression from '../shared/ChatReplyExpression';
import WorkspaceDialog from '../shared/WorkspaceDialog';
import MediaPreview from '../shared/MediaPreview';
import {Marker,MarkerContent} from '@/components/ui/marker';
import {Skeleton} from '@/components/ui/skeleton';
import {Spinner} from '@/components/ui/spinner';
import {ImageIcon, ImageOff} from 'lucide-react';
import WorkspacePageHeader from '../shared/WorkspacePageHeader';
import WorkspaceMomentArt from '../shared/WorkspaceMomentArt';
import WearingSummary from '../shared/WearingSummary';
import { nowEmptyText, nowStateSummary, nowStateText } from '../shared/NowState';
import {scheduleItemDisplay} from '../shared/schedule-presentation.mjs';
import {nextScheduleItem,type scheduleProjection} from '@/approved-ui/presentation.mjs';
import {readErrorCause,serviceUnavailableNotice,settingsHref} from '@/approved-ui/service-unavailable.mjs';
import {Alert,AlertTitle,AlertDescription} from '@/components/ui/alert';
import {currentReadError} from '@/approved-ui/read-feedback.mjs';
import ConversationHistory from '../shared/ConversationHistory';
import {Surface} from '../controls';
import {Select,SelectContent,SelectItem,SelectTrigger,SelectValue} from '@/components/ui/select';
import {SidebarProvider,Sidebar,SidebarContent} from '@/components/ui/sidebar';
import {Feedback} from "@/react-app/shared/Presentation";
import {ArrowUpRightIcon as ExternalLinkIcon,MoreHorizontalIcon as MoreActionsIcon} from "lucide-react";
import ChatTurnFeedback from "../components/ChatTurnFeedback";
import PersonaPreparationFeedback from '../shared/PersonaPreparationFeedback';
import {
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import {
  HistoryIcon,SlidersHorizontalIcon,MapPinIcon,CheckCheckIcon,
  SendIcon, SquareIcon,
  ShieldCheckIcon,
  ChevronRightIcon,
  LeafIcon, XIcon, ListTreeIcon,
} from "lucide-react";
import { useWorkspace } from "../page";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { Badge } from "@/components/ui/badge";
import CharacterAvatar from "../shared/CharacterAvatar";
import { DetailDrawer } from "../components";
import {
  chatWaitingPresentation,
  chatDiagnosticTurn,
  chatFailureText,
} from "@/v3/chat-feedback.mjs";
import { userInstant } from "@/v3/presentation-time.mjs";
import {approvedRoute} from "@/approved-ui/routing.mjs";
import DomainPage from "./DomainPage";
import type { ConversationController } from "@/state/conversation";
import {chatMessageText} from '@/lib/reply-body.mjs';
const chatEndThreshold=80;
function messageDay(value:string|undefined){const at=Date.parse(value||'');return Number.isFinite(at)?new Intl.DateTimeFormat('zh-CN',{timeZone:'Asia/Shanghai',dateStyle:'long'}).format(new Date(at)):'日期未记录';}
export default function ChatPage({
  preview,
  onGo,
  onPreviewChange,
  historyRoute,
  route,
}: {
  preview: boolean;
  historyRoute?: any;
  route?: any;
  onPreviewChange?: (open:boolean)=>void;
  onGo: (page: string) => void;
}) {
  const {visible:developerDetails}=useContext(DeveloperDetailsContext);
  const workspace = useWorkspace(),
    store: ConversationController = workspace.conversation();
  const snapshot = useSyncExternalStore(
    store.subscribe,
    store.getSnapshot,
    store.getSnapshot,
  );
  useSyncExternalStore(
    workspace.subscribe,
    workspace.getSnapshot,
    workspace.getSnapshot,
  );
  const character = workspace.current.value,
    scope = workspace.currentScope();
  const archived = ["retired", "archived", "已退休", "已归档"].includes(character.status) ||
    ["retired", "archived"].includes(character.detail?.status);
  const storageKey = "fluctlight:approved-chat-draft:" + scope;
  const readDraft = (key:string) => {
    try {
      return sessionStorage.getItem(key) || "";
    } catch {
      return "";
    }
  };
  // Workspace subscribers can render once with a new role before the parent
  // replaces this keyed page. Never persist the preceding role's hook value
  // under that new role's storage key during that render.
  const [draftState, setDraftState] = useState(() => ({key:storageKey,text:readDraft(storageKey)}));
  const draft = draftState.key === storageKey ? draftState.text : readDraft(storageKey);
  const setDraft = (value:string|((current:string)=>string)) => setDraftState(current=>({
    key:storageKey,
    text:typeof value==='function'?value(current.key===storageKey?current.text:readDraft(storageKey)):value,
  }));
  const [now, setNow] = useState(Date.now);
  const [historyOpen,setHistoryOpen]=useState(false);
  const mobile = useIsMobile(), [mobileMenu,setMobileMenu] = useState(false), [mobileNow,setMobileNow] = useState(false);
  const [menuBody,setMenuBody]=useState<HTMLDivElement|null>(null);
  const [chatHeading,setChatHeading]=useState<HTMLElement|null>(null);
  const [promptOffer,setPromptOffer]=useState('');
  const [readFailure,setReadFailure]=useState(''),[readLoading,setReadLoading]=useState(true);
  const [dismissedError,setDismissedError]=useState('');
  const [readCause,setReadCause]=useState<ReturnType<typeof readErrorCause>|null>(null);
  const conversationUnavailable=!!readCause;
  const readNotice=readCause?serviceUnavailableNotice(readCause):null;
  function failConversationRead(cause:unknown){setReadCause(readErrorCause(cause));}
  const draftRevision=useRef(0),submittedDraftRevision=useRef<number|null>(null);
  const editDraft=(value:string|((current:string)=>string))=>{draftRevision.current++;setDraft(value);};
  const latestDraft = useRef(draft);
  latestDraft.current = draft;
  const incomingPrompt=route?.query?.get('say')||'';
  useEffect(()=>{
    setPromptOffer('');
    if(!incomingPrompt.trim()||(route?.fid&&route.fid!==character.id))return;
    const current=latestDraft.current;
    if(!current.trim()||current.trim()===incomingPrompt.trim())editDraft(incomingPrompt);
    else setPromptOffer(incomingPrompt);
  },[incomingPrompt,route?.fid,character.id,scope]);
  const pageActive=useRef(false),historyFocus=useRef<HTMLButtonElement>(null);
  const composing = useRef(false),
    attachmentFocus = useRef<HTMLButtonElement>(null);
  const [attachment,setAttachment]=useState<string|null>(null);
  function closeHistory(){
    setHistoryOpen(false);
    if(historyRoute){
      const target=historyRoute.query.get('returnTo');
      workspace.navigatePath(/^#?\/(?!\/)/.test(target||'')?target.replace(/^#/,''):'/c/'+encodeURIComponent(character.id)+'/chat');
    }
  }
  const busy =
    snapshot.sending || store.hasPendingTurn || store.hasSettlingTurn;
  const canQueueFollowUp = (snapshot.sending || store.hasPendingTurn) && !store.queuedMessageId && !store.hasSettlingTurn;
  const sendBusy = busy && !canQueueFollowUp;
  const sameDraftPending = submittedDraftRevision.current === draftRevision.current;
  const preparationBlocked=!!character.detail?.persona_preparation&&character.detail.persona_preparation.status!=='ready';
  useEffect(()=>{
    // The workspace records detail failures locally; they do not invalidate messages.
    if(/persona_preparation_(?:failed|pending)/.test(snapshot.error||''))void workspace.detail().catch(()=>{});
  },[workspace,scope,snapshot.error]);
  useEffect(() => {
    try {
      sessionStorage.setItem(storageKey, draft);
    } catch {
      /* Mounted draft remains available. */
    }
  }, [draft, storageKey]);
  useEffect(() => {
    pageActive.current=true;
    let active = true,
      polling = false,
      lastIdleRead = 0,
      lastSummaryRead = 0;
    const live = () => active && workspace.currentScope() === scope;
    setReadLoading(true);setReadFailure('');setReadCause(null);
    void workspace.openConversation(character.id, live)
      .catch((cause: unknown) => { if(live())failConversationRead(cause); })
      .finally(()=>{if(live())setReadLoading(false);});
    const timer = setInterval(async () => {
      if (!live() || document.hidden || polling) return;
      setNow(Date.now());
      polling = true;
      try {
        if (store.hasPendingTurn || store.hasSettlingTurn || (!store.sending && store.hasGeneratingMedia))
          await store.refreshActiveTurn(true);
        else if (
          !store.sending &&
          !composing.current &&
          !latestDraft.current.trim() &&
          Date.now() - lastIdleRead > 10000
        ) {
          lastIdleRead = Date.now();
          await store.refreshActiveTurn(true);
          if (live() && Date.now() - lastSummaryRead > 30000) {
            lastSummaryRead = Date.now();
            // Each reader owns its local error. Neither may lock the composer.
            await Promise.allSettled([workspace.detail(),workspace.loadWardrobe()]);
          }
        }
      } catch (error) {
        if (live())
          failConversationRead(error);
      } finally {
        polling = false;
      }
    }, 2000);
    return () => {
      active = false;pageActive.current=false;
      clearInterval(timer);
      if (store.fluctlightId === character.id) store.invalidateRequest();
    };
  }, [workspace, store, scope, character.id]);
  const messages =
    snapshot.fluctlightId === character.id
      ? snapshot.messages.filter(
          (message) =>
            message.kind !== "system",
        )
      : [];
  const candidatePreview = snapshot.candidatePreview;
  const lastUserMessage = messages.findLast((message) => message.kind === "user");
  const latestTurnFailed = Boolean(
    lastUserMessage &&
      ["failed", "cancelled"].includes(lastUserMessage.turnStatus || "") &&
      !messages.some(
        (message) =>
          message.kind === "assistant" &&
          lastUserMessage.turnId &&
          message.turnId === lastUserMessage.turnId,
      ),
  );
  const pendingMedia =
    snapshot.fluctlightId === character.id &&
    Array.isArray(snapshot.pendingMedia) &&
    !latestTurnFailed
      ? snapshot.pendingMedia
      : [];
  const visibleCandidate = candidatePreview && candidatePreview.fluctlightId === character.id &&
    candidatePreview.conversationId === snapshot.conversation?.id &&
    candidatePreview.turnId === snapshot.activeTurnId ? candidatePreview : null;
  async function send() {
    const submitted = latestDraft.current,
      text = submitted.trim(), revision = draftRevision.current;
    if (archived || !text || submittedDraftRevision.current === revision || sendBusy || readLoading || conversationUnavailable || preparationBlocked || snapshot.fluctlightId!==character.id || !snapshot.conversation) return;
    setDismissedError('');
    submittedDraftRevision.current=revision;
    try { await store.send(text, false, null, () => {
      if (
        pageActive.current && workspace.currentScope() === scope &&
        draftRevision.current === revision && latestDraft.current === submitted
      ) {
        try {
          sessionStorage.removeItem(storageKey);
          editDraft("");
        } catch {
          setReadFailure("本机草稿暂未清除，请确认消息状态后再处理草稿。");
        }
      }
    }); } finally { if(submittedDraftRevision.current===revision)submittedDraftRevision.current=null; }
  }
  const turn=chatDiagnosticTurn(store);

  const pending = messages.findLast(
    (message) =>
      message.kind === "user" &&
      ["pending", "running"].includes(message.turnStatus || ""),
  );
  const currentTurnId=snapshot.activeTurnId||pending?.turnId;
  const hasVisibleReply=messages.some(message=>message.kind==='assistant'&&
    (message.id.startsWith('stream-')||!!currentTurnId&&message.turnId===currentTurnId));
  const showCandidate=developerDetails&&!!visibleCandidate&&!hasVisibleReply;
  const retryFeedbackVisible=snapshot.retrying&&messages.some(message=>
    message.turnId===(snapshot.retryingTurnId||snapshot.retryTurn?.turnId||snapshot.activeTurnId)&&
    ['failed','cancelled'].includes(message.turnStatus||'')&&!store.isTurnFeedbackDismissed(message.id));
  const waiting = chatWaitingPresentation(
    store,
    snapshot.attemptStartedAt ??
      (pending?.createdAt ? Date.parse(pending.createdAt) : now),
    now,
    character.name,
  );
  const viewportRef=useRef<HTMLDivElement>(null);
  const followingLatest=useRef(true);
  const conversationId=snapshot.conversation?.id;
  const lastConversation=useRef(conversationId);
  const lastMessage=messages.at(-1);
  const candidateText=showCandidate?visibleCandidate?.text:undefined;
  const waitingVisible=(snapshot.sending||store.hasPendingTurn)&&!hasVisibleReply&&!showCandidate&&!retryFeedbackVisible;
  const waitingLabel=waitingVisible?waiting.label:undefined;
  const waitingDetail=waitingVisible?waiting.detail:undefined;
  // Follow changes to the conversation. Opening a disclosure only changes the reader's layout.
  useLayoutEffect(()=>{
    const viewport=viewportRef.current;
    if(viewport&&(followingLatest.current||lastConversation.current!==conversationId)){
      viewport.scrollTop=viewport.scrollHeight;
      followingLatest.current=true;
    }
    lastConversation.current=conversationId;
  },[conversationId,lastMessage?.id,lastMessage?.text,lastMessage?.turnStatus,candidateText,waitingLabel,waitingDetail]);
  const error =
    snapshot.fluctlightId === character.id && snapshot.error&&snapshot.error!==snapshot.recoveryStorageError
      ? chatFailureText(
          snapshot.error,
          messages.some(
            (message) =>
              message.kind === "assistant" && message.turnId === turn,
          ),
        )
      : readFailure;
  const latestUserMessage=messages.findLast(message=>message.kind==='user');

  const messageOwnsError=!!turn&&messages.some(message=>message.turnId===turn&&['failed','cancelled'].includes(message.turnStatus||''))||!!latestUserMessage&&['failed','cancelled'].includes(latestUserMessage.turnStatus||'')&&
    /^(?:回复未完成[:：]|本次生成已执行部分操作|回复已取消|正在结束本次生成)/.test(snapshot.error||'');
  useOperationIssue({needed:(!messageOwnsError&&(!!error||!!readNotice))||!!snapshot.recoveryStorageError,title:'对话暂未完成',identity:'chat:'+scope,persist:true,data:{error,read_notice:readNotice,recovery_error:snapshot.recoveryStorageError,turn_id:turn,correlation_id:turn?'turn:'+turn:undefined}});
  async function reread(){
    setReadLoading(true);setReadFailure('');
    const live=()=>pageActive.current&&workspace.currentScope()===scope;
    try{
      if(!store.conversation||store.fluctlightId!==character.id)await workspace.openConversation(character.id,live);
      else await store.refreshActiveTurn(true);
      if(live())setReadCause(null);
    }
    catch(cause){if(live())failConversationRead(cause);}
    finally{if(live())setReadLoading(false);}
  }
  const scheduleItems: ReturnType<typeof scheduleProjection>[] = character.schedule;
  const schedule = nextScheduleItem(scheduleItems.filter(item=>!scheduleItemDisplay(item).unplanned),now);
  const scheduleRecords = scheduleItems
    .filter(item=>item===schedule||scheduleItemDisplay(item).unplanned)
    .map(item=>item._source)
    .filter(Boolean);
  const diagnosticSchedule = scheduleRecords.length>1?scheduleRecords:scheduleRecords[0];
  const {activity,location:momentLocation,mood}=nowStateSummary(character);
  const worldId=character.detail?.context?.world_id;
  const hasWorld=typeof worldId==='string'&&!!worldId.trim();
  const previewContent=<><Surface className="replica-moment-card">
    {!mobile&&<div className="replica-section-heading"><h2>{character.name}的此刻</h2><Badge variant="outline">实时预览</Badge></div>}
    {currentReadError(workspace.state,'detail',scope)&&<Feedback kind="warning">角色资料暂未读全，可稍后再试。</Feedback>}
    <WorkspaceMomentArt/>
    <div className="companion-moment-copy">
      {momentLocation&&<span className="companion-moment-location"><MapPinIcon size={13}/>{momentLocation}</span>}
      {activity&&<h3>{activity}</h3>}
      {mood&&<p>{mood}</p>}
      {!activity&&!momentLocation&&!mood&&<p>{nowEmptyText}</p>}
      {hasWorld&&<Button variant="link" onClick={()=>onGo('世界')}>看看这个世界<ChevronRightIcon size={13}/></Button>}
    </div>
    <div className="companion-mini-section"><span>今天的穿着</span><WearingSummary character={character} error={currentReadError(workspace.state,'wardrobe',scope)} loading={workspace.state.loading.wardrobe}/><Button variant="link" onClick={()=>onGo('衣柜')}>去衣柜看看<ChevronRightIcon size={13}/></Button></div>
    <div className="companion-mini-section">
      <div className="companion-row-between"><span>接下来的安排</span><Button variant="link" onClick={()=>onGo('日程')}>查看全部<ChevronRightIcon size={12}/></Button></div>
      {schedule ? <div className="companion-next-schedule">
        <time dateTime={schedule._source?.start_at} title={userInstant(schedule._source?.start_at)}>{schedule.time}</time>
        <div>
          <p>{nowStateText(schedule.text,'活动')}</p>
          <small>{schedule._source?.action_status==='in_progress'?'正在进行':'日程安排'}</small>
        </div>
      </div> : <p className="replica-caption">还没有读到接下来的安排。</p>}
    </div>

    </Surface><div className="companion-soft-note"><LeafIcon size={17}/><p>生活在继续，故事也在慢慢生长。<br/>这里是 {character.name} 的小小世界。</p></div></>;
  return (
    <div className="replica-chat companion-page">
      <WorkspacePageHeader eyebrow="日常交流" title="从一句话，慢慢走近。" description="分享今天的小事，也留一点安静相处的时间。" actions={<><Button ref={mobile ? undefined : historyFocus} variant="outline" onClick={()=>setHistoryOpen(true)}><HistoryIcon size={15}/>会话历史</Button><Button data-testid="chat-preview-toggle" variant="outline" onClick={()=>onPreviewChange?.(!preview)}><SlidersHorizontalIcon size={15}/>{preview?'收起此刻':'展开此刻'}</Button></>}/>
      <div className={`companion-chat-layout ${preview ? "" : "without-preview"}`}>

      <Surface as="section" className="companion-chat-panel">
        <header ref={setChatHeading} className="companion-chat-heading">
          <CharacterAvatar
            name={character.name}
            initial={character.initial}
            color={character.color}
            src={character._directory?.avatar}
          />
          <div className="companion-chat-person">
            <strong className="line-clamp-2" title={character.name}>{character.name}</strong>
            <span>
              <i className="online-dot" />{" "}
              {archived ? "已归档" : character.status === "正常"
                ? "生活进行中"
                : character.status || "状态未读取"}
              {character.job && <span> · {character.job}</span>}
            </span>
          </div>
          <Select value={character.id} onValueChange={id=>{workspace.select(id);onGo("聊天");}}>
            <SelectTrigger className="companion-select" aria-label="切换聊天角色"><SelectValue>{character.name}</SelectValue></SelectTrigger>
            <SelectContent matchBoundaryWidth align="start" collisionBoundary={chatHeading?.closest('.companion-chat-panel')} collisionPadding={0}>
              {(workspace.state.characters||[]).map((value:any)=><SelectItem key={value.id} value={value.id}>{value.name}</SelectItem>)}
            </SelectContent>
          </Select>
          <span className="companion-private">
            <ShieldCheckIcon size={13} />
            只属于你们的对话
          </span>
          <div className="mobile-chat-actions"><Button ref={mobile ? historyFocus : undefined} variant="ghost" size="icon" aria-label="会话历史" onClick={() => setHistoryOpen(true)}><HistoryIcon/></Button><Button variant="ghost" size="icon" aria-label="会话菜单" onClick={() => setMobileMenu(true)}><MoreActionsIcon/></Button></div>
        </header>
        <Button variant="ghost" className="mobile-moment-peek" onClick={() => setMobileNow(true)}><span><LeafIcon/><span>{activity || mood || nowEmptyText}</span></span><small>此刻<ChevronRightIcon/></small></Button>
        {archived&&<div className="shrink-0 px-[22px] py-3 max-sm:px-[var(--mobile-card-pad)]"><Alert data-testid="chat-archived" className="min-w-0 gap-3 p-4">
          <AlertTitle>角色已归档</AlertTitle>
          <AlertDescription>可以查看历史对话，已归档角色不能发送新消息。</AlertDescription>
          <Button asChild variant="outline"><a href="#/library">返回角色库</a></Button>
        </Alert></div>}
        {!archived&&<PersonaPreparationFeedback key={scope} character={character}/>}
        <MessageScrollerProvider defaultScrollPosition="end" scrollEdgeThreshold={chatEndThreshold}>
          <MessageScroller className="replica-chat-scroller">
            <MessageScrollerViewport aria-label="聊天消息" className="companion-message-list" ref={viewportRef}
              onScroll={event=>{
                const el=event.currentTarget;
                followingLatest.current=el.scrollHeight-el.clientHeight-el.scrollTop<=chatEndThreshold;
              }}>
              <MessageScrollerContent className="replica-chat-messages">

                {snapshot.fluctlightId===character.id&&(snapshot.nextBeforeSequence||snapshot.historyLoading||snapshot.historyError)&&<MessageScrollerItem messageId="older-history">
                  <div className="flex flex-col items-center gap-2">
                    <Button variant="outline" className="min-h-10" disabled={snapshot.historyLoading||snapshot.loading||readLoading} onClick={()=>void store.loadOlder()}>
                      {snapshot.historyLoading?<><Spinner/>正在读取更早消息…</>:snapshot.historyError?'重试加载更早消息':'加载更早消息'}
                    </Button>
                    {snapshot.historyError&&<p role="alert">{snapshot.historyError}</p>}
                  </div>
                </MessageScrollerItem>}
                {(snapshot.loading||readLoading)&&<MessageScrollerItem messageId="loading" role="status" aria-live="polite" data-feedback-kind="progress"><Spinner/>正在读取对话…</MessageScrollerItem>}
                {!snapshot.loading&&!readLoading&&!messages.length&&!error&&!readNotice&&!busy&&<MessageScrollerItem messageId="intro"><div className="replica-chat-empty"><LeafIcon size={24}/><p>{archived?"还没有历史对话。":"从一句问候开始，让陪伴慢慢发生。"}</p></div></MessageScrollerItem>}
          {messages.map((message,index) => {
            const mine = message.kind === "user",
              failed =
                mine &&
                ["failed", "cancelled"].includes(message.turnStatus || "");
            const day=messageDay(message.createdAt),previous=messages[index-1],newDay=!previous||day!==messageDay(previous.createdAt);
            return (
              <MessageScrollerItem key={message.id} messageId={message.id}>{newDay&&<Marker className="companion-date-divider"><MarkerContent>{day}</MarkerContent></Marker>}<Message align={mine?"end":"start"} className={"companion-message"+(mine?" is-mine":"")}>
                <CharacterAvatar
                  className={mine?"companion-self-avatar":"replica-message-avatar"}
                  name={mine ? "我" : character.name}
                  initial={mine ? "我" : character.initial}
                  color={mine ? "#e9eae6" : character.color}
                  src={mine ? undefined : character._directory?.avatar}
                />
                <MessageContent className="companion-message-body">
                  <MessageHeader className="companion-message-meta">
                    <span>{mine ? "我" : character.name}</span>
                    <ControlHint text={userInstant(message.createdAt)}><time
                      dateTime={message.createdAt}
                      aria-label={userInstant(message.createdAt)}
                    >
                      {workspace.clock(message.createdAt, "Asia/Shanghai")}
                    </time></ControlHint>

                  </MessageHeader>
                  {(()=>{
                    const attachments=!!message.attachmentRefs?.length&&<AttachmentGroup className="companion-message-attachments">{message.attachmentRefs.map(id=><ChatAttachment key={id} src={workspace.services.mediaClient.url(id)} alt={character.name+' 的附件'} onOpen={source=>{attachmentFocus.current=source;setAttachment(id);}}/>)}</AttachmentGroup>;
                    return mine?<Bubble className="replica-message-bubble" variant="tinted" align="end">
                      <BubbleContent className="companion-bubble">
                        {chatMessageText(message)}
                        {attachments}
                      </BubbleContent>
                    </Bubble>:<ChatReplyExpression text={chatMessageText(message)} attachments={attachments||undefined}/>;
                  })()}
                  {mine&&message.turnStatus==='completed'&&<div className="companion-message-state"><CheckCheckIcon size={12}/>已送达</div>}
                  {failed && !store.isTurnFeedbackDismissed(message.id) && (
                    <ChatTurnFeedback
                      message={archived ? {...message,turnRetryable:false} : message}
                      messages={messages}
                      store={store}
                    />
                  )}
                </MessageContent>
              </Message></MessageScrollerItem>
            );
          })}
          {pendingMedia.map((item) => (
            <MessageScrollerItem key={item.id} messageId={item.id}>
              <Message align="start" className="companion-message">
                <CharacterAvatar
                  className="replica-message-avatar"
                  name={character.name}
                  initial={character.initial}
                  color={character.color}
                  src={character._directory?.avatar}
                />
                <MessageContent className="companion-message-body">
                  <MessageHeader className="companion-message-meta">
                    <span>{character.name}</span>
                    <ControlHint text={userInstant(item.createdAt)}>
                      <time dateTime={item.createdAt} aria-label={userInstant(item.createdAt)}>
                        {workspace.clock(item.createdAt, "Asia/Shanghai")}
                      </time>
                    </ControlHint>
                  </MessageHeader>
                  {item.status === "failed" ? (
                    <div
                      className="companion-message-image-failed"
                      data-pending-media="failed"
                      role="alert"
                    >
                      <ImageOff size={15} aria-hidden="true" />
                      <span>图片生成失败，未能送达</span>
                    </div>
                  ) : (
                    <div
                      className="companion-message-image"
                      data-pending-media="generating"
                    >
                      <div
                        className="companion-message-image-preview companion-message-image-placeholder"
                        data-state="processing"
                        role="status"
                        aria-label="正在生成图片"
                      >
                        <Skeleton className="companion-message-image-skeleton" />
                        <ImageIcon
                          size={24}
                          className="companion-message-image-skeleton-icon"
                          aria-hidden="true"
                        />
                      </div>
                    </div>
                  )}
                </MessageContent>
              </Message>
            </MessageScrollerItem>
          ))}
          {showCandidate && visibleCandidate && <MessageScrollerItem messageId={visibleCandidate.candidateId}>
            <section className="companion-message-body" aria-label="生成预览" data-candidate-preview>
              <p className="companion-message-meta">生成预览 · 尚未核验</p>
              <p className="whitespace-pre-wrap break-words">{visibleCandidate.text}</p>
            </section>
          </MessageScrollerItem>}
          {waitingVisible && (
            <MessageScrollerItem messageId="waiting"><Message><MessageContent role="status" className="companion-typing"><div className="replica-typing-dots" aria-hidden="true"><i/><i/><i/></div><div>
              {waiting.label}</div>
              {waiting.detail && <small>{waiting.detail}</small>}
              {developerDetails&&waiting.showDiagnostics && (
                null
              )}
            </MessageContent></Message></MessageScrollerItem>
          )}
          {readNotice && <MessageScrollerItem messageId="read-error">
            <Alert data-testid="chat-read-error" className="min-w-0 gap-3 p-4">
              <AlertTitle>{readNotice.kind==='model'?'聊天模型尚未配置或暂时不可用':'暂时无法读取对话'}</AlertTitle>
              <AlertDescription>{readNotice.kind==='unknown'?'对话暂时无法读取，暂时无法确认具体原因。请到管理中心检查服务状态，或稍后重新读取。':readNotice.reason}</AlertDescription>
              <div className="flex min-w-0 flex-col gap-2 sm:flex-row">
                <Button asChild><a href={settingsHref('模型用途')}>去配置模型</a></Button>
                <Button variant="outline" disabled={snapshot.loading||readLoading} onClick={()=>void reread()}>重新读取</Button>
              </div>
              <div></div>
            </Alert>
          </MessageScrollerItem>}
          {error && !readNotice && !messageOwnsError && dismissedError!==JSON.stringify([scope,turn,error]) && (
            <MessageScrollerItem messageId="error"><Feedback kind="error" onDismiss={()=>setDismissedError(JSON.stringify([scope,turn,error]))} actions={<>
              <Button variant="outline" disabled={snapshot.loading||readLoading} onClick={()=>void reread()}>重新读取</Button>

            </>}>{error}</Feedback></MessageScrollerItem>
          )}
              </MessageScrollerContent>
            </MessageScrollerViewport>
          </MessageScroller>
        <div className="companion-composer">
          {snapshot.recoveryStorageError&&<Feedback kind="action-required" actions={<Button type="button" variant="outline" onClick={()=>store.rereadLocalRecovery()}>重新读取本机原请求记录</Button>}>{snapshot.recoveryStorageError}</Feedback>}
          {promptOffer&&<div className="companion-prefill-note"><span>已保留你的草稿，还有一条来自其他页面的请求。</span><Button variant="link" onClick={()=>{editDraft(current=>current.trim()?current+'\n\n'+promptOffer:promptOffer);setPromptOffer('');}}>加入草稿</Button><Button variant="ghost" size="icon" aria-label="放下这条请求" onClick={()=>setPromptOffer('')}><XIcon size={12}/></Button></div>}
          <Textarea
            aria-label="聊天消息"
            disabled={archived || readLoading || conversationUnavailable}
            placeholder={archived?"角色已归档，仅可查看历史对话":conversationUnavailable?"对话暂不可用，请检查模型配置后重新读取":"说点什么，分享你的今天…"}
            value={draft}
            onChange={(event) => editDraft(event.target.value)}
            onCompositionStart={() => (composing.current = true)}
            onCompositionEnd={() => (composing.current = false)}
            onKeyDown={(event) => {
              if (
                !mobile && event.key === "Enter" &&
                !event.shiftKey &&
                !event.ctrlKey &&
                !event.altKey &&
                !event.metaKey &&
                !event.nativeEvent.isComposing &&
                !composing.current &&
                event.keyCode !== 229
              ) {
                event.preventDefault();
                void send();
              }
            }}
          />
          <div className="companion-composer-bottom">
            <span>{archived?"角色已归档，不能发送新消息":conversationUnavailable?"对话恢复后才可发送，草稿已保留":mobile?"回车键换行，点按按钮发送":<>回车键发送 <i/> 换行：同时按住上档键和回车键</>}</span>
            {/* Docked beside send so it never covers message text (T-332) and never forms an empty row (T-369). */}
            <MessageScrollerButton aria-label="回到最新消息" className="companion-scroll-bottom-button"/>
            {!archived&&store.canCancel&&<Button type="button" variant="ghost" size={mobile?"icon":"default"} aria-label="停止本次生成" title="停止本次生成" onClick={()=>void store.cancel()}>{mobile?<SquareIcon aria-hidden="true"/>:"停止本次生成"}</Button>}
            <Button
              className="touch-target"
              aria-label={canQueueFollowUp ? "追加消息" : "发送消息"}
              disabled={archived || !draft.trim() || sameDraftPending || sendBusy || readLoading || conversationUnavailable || preparationBlocked || !snapshot.conversation || !!snapshot.recoveryStorageError}
              onClick={() => void send()}
            >
              <span>{canQueueFollowUp ? "追加消息" : snapshot.sending || store.hasPendingTurn ? "回应中" : store.hasSettlingTurn ? "等待结束" : "发送"}</span>
              <SendIcon size={14} />
            </Button>
          </div>
        </div>
        </MessageScrollerProvider>
      </Surface>
      {preview&&!mobile&&<aside className="companion-moment-preview"><SidebarProvider keyboardShortcut={false} open={preview} onOpenChange={onPreviewChange} className="contents min-h-0"><Sidebar side="right" data-side="right" collapsible="none" className="replica-chat-preview"><SidebarContent className="replica-chat-preview-content">{previewContent}</SidebarContent></Sidebar></SidebarProvider></aside>}
      </div>
      <DetailSheet open={mobileNow && mobile} onOpenChange={setMobileNow} title={character.name + '的此刻'}>{previewContent}</DetailSheet>
      <DetailSheet bodyRef={setMenuBody} mobileMode="sheet" open={mobileMenu && mobile} onOpenChange={setMobileMenu} title="会话菜单">
        <div className="ui-stack"><Select value={character.id} onValueChange={id => {setMobileMenu(false);workspace.select(id);onGo('聊天');}}><SelectTrigger aria-label="切换聊天角色"><SelectValue>{character.name}</SelectValue></SelectTrigger><SelectContent position="popper" side="bottom" align="start" collisionBoundary={menuBody} collisionPadding={4}>{workspace.state.characters.map((c:any) => <SelectItem key={c.id} value={c.id}>{c.name}</SelectItem>)}</SelectContent></Select>
          <Button variant="outline" onClick={() => {setMobileMenu(false);setHistoryOpen(true);}}><HistoryIcon/>会话历史</Button>
          <Button variant="outline" onClick={() => {setMobileMenu(false);onGo('角色详情');}}>角色档案</Button>
          <Button variant="outline" onClick={() => {setMobileMenu(false);onGo('此刻');}}>走进生活</Button>
        </div>
      </DetailSheet>
      {(historyOpen||historyRoute)&&<ConversationHistory key={historyRoute?historyRoute.path+'?'+historyRoute.query:'inline'} initialQuery={historyRoute?.query.get('q')||''} initialConversationId={historyRoute?.query.get('conversation')||''} initialMessageId={historyRoute?.query.get('message')||''} returnFocus={()=>historyFocus.current} busy={busy||archived} onClose={closeHistory}/>}
      {attachment&&<WorkspaceDialog open onOpenChange={open=>{if(!open)setAttachment(null);}} title="对话附件" description={character.name+' 的历史对话图片'} returnFocus={()=>attachmentFocus.current}><MediaPreview src={workspace.services.mediaClient.url(attachment)} alt={character.name+' 的附件'}/></WorkspaceDialog>}


    </div>
  );
}
import ControlHint from '../shared/ControlHint';
