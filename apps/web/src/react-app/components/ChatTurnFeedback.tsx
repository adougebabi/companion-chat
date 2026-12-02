import useOperationIssue from '../shared/useOperationIssue';
import {RefreshCwIcon} from 'lucide-react';
import {useContext,useEffect,useRef,useState} from 'react';
import {DeveloperDetailsContext} from '../shared/JsonDetails';
import {Feedback} from "@/react-app/shared/Presentation";
import { RotateCcwIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent } from "@/components/ui/card";
import { DetailDrawer } from "../components";
import { Disclosure } from "../controls";
import { DetailFields } from "@/components/patterns";
import { chatFailureText, chatFailureStage } from "@/v3/chat-feedback.mjs";
import {errorMessage,stateLabel,feedbackDiagnostic} from '@/v3/domain-presentation.mjs';
import type { BrowserMessage } from "@fluctlight/browser-client";
import type { ConversationController } from "@/state/conversation";
export default function ChatTurnFeedback({
  message,
  messages,
  store,
}: {
  message: Readonly<
    Pick<BrowserMessage, "id" | "turnErrorCode" | "turnId" | "turnRetryable" | "turnReplyRetryable" | "turnStatus">
  >;
  messages: readonly Readonly<Pick<BrowserMessage, "kind" | "turnId">>[];
  store: ConversationController;
}) {
  const {visible:developerDetails}=useContext(DeveloperDetailsContext);
  const [checking,setChecking]=useState(false),[checkNote,setCheckNote]=useState<{text:string;version:number}|null>(null),[checkError,setCheckError]=useState(''),[checkFailure,setCheckFailure]=useState<any>(null),readBusy=useRef(false),readEpoch=useRef(0);
  useEffect(()=>{setCheckNote(null);setCheckError('');setChecking(false);setCheckFailure(null);readBusy.current=false;return()=>{readEpoch.current++;readBusy.current=false;};},[message.id]);
  useEffect(()=>{if(!checkNote)return;const timer=setTimeout(()=>setCheckNote(current=>current===checkNote?null:current),6000);return()=>clearTimeout(timer);},[checkNote]);
  async function readStatus(){if(readBusy.current||!message.turnId)return;readBusy.current=true;const token=++readEpoch.current;setChecking(true);setCheckNote(null);setCheckError('');setCheckFailure(null);try{const status=await store.refreshActiveTurn(true,message.turnId);if(token===readEpoch.current)setCheckNote({text:status?'已核对：'+stateLabel(status)+'，原消息已保留。':'暂未读到本条回应的新状态，原消息会保留。',version:token});}catch(cause){if(token===readEpoch.current){setCheckError(errorMessage(cause));setCheckFailure(feedbackDiagnostic(cause));}}finally{if(token===readEpoch.current){readBusy.current=false;setChecking(false);}}}
  const replied=messages.some(row=>row.kind==='assistant'&&row.turnId===message.turnId);
  const retrying=store.retrying&&(store.retryingTurnId||store.retryTurn?.turnId||store.activeTurnId)===message.turnId;
  const settling=message.turnRetryable===false&&message.turnErrorCode!=='agent_partial_committed';
  const reason = settling?message.turnStatus==='cancelled'
    ?'这次回应已停止，原消息已保留，暂时不能重试。'
    :chatFailureText(message.turnErrorCode||store.error, messages.some(row=>row.kind==='assistant'&&row.turnId===message.turnId))+' 当前暂时不能重试，可先重新核对状态。':
    message.turnReplyRetryable
      ? "图片任务已受理，可以单独重试文字回复。"
      : message.turnErrorCode === "agent_partial_committed"
      ? "部分操作已执行，不能直接重试。请先查看实际结果。"
      : chatFailureText(
          message.turnErrorCode || store.error,
          messages.some(
            (row) => row.kind === "assistant" && row.turnId === message.turnId,
          ),
        );
  useOperationIssue({needed:message.turnStatus==='failed'||!!checkFailure,title:'回应未完成',identity:'turn:'+message.turnId,persist:true,data:{turn_id:message.turnId,correlation_id:message.turnId?'turn:'+message.turnId:undefined,code:message.turnErrorCode,status:message.turnStatus,read_failure:checkFailure}});
  return (
    <><Feedback kind={retrying||checking?'progress':checkError?'warning':settling?'warning':message.turnErrorCode==='agent_partial_committed'?'warning':message.turnStatus==='cancelled'?'information':'error'} className="mt-2" onDismiss={retrying||checking?undefined:()=>store.dismissTurnFeedback(message.id)} actions={<div className="flex flex-wrap items-center gap-2">
      {(message.turnRetryable||message.turnReplyRetryable||message.turnId)?<Button
        variant="outline"
        className="w-fit max-[700px]:min-h-[44px]"
        disabled={store.sending || store.retrying||checking}
        onClick={() => {
          if (message.turnReplyRetryable) {
            setCheckError('');
            void store.retryReply(message.id).catch((cause) => setCheckError(errorMessage(cause)));
          } else if (message.turnRetryable) {
            void store.retryMessage(message.id);
          } else {
            void readStatus();
          }
        }}
      >
        {message.turnRetryable||message.turnReplyRetryable?<RotateCcwIcon size={14}/>:<RefreshCwIcon size={14}/>}
        {checking?'核对中…':retrying
          ? "重试中…"
          : message.turnReplyRetryable ? "仅重试回复" : message.turnRetryable
            ? "重试原回应"
            : "查看状态"}
      </Button>:null}

      </div>}>
      {!retrying&&reason}
      {!message.turnRetryable&&!message.turnId&&<p>这条历史回应暂时无法单独核对状态，原消息仍保留。</p>}
      {checking&&<p role="status">正在核对这次回应的实际状态…</p>}{checkNote&&<p role="status">{checkNote.text}</p>}{checkError&&<p>{checkError}</p>}
      {retrying && <p className="m-0 text-sm" role="status">正在提交重试请求并等待回复</p>}
    </Feedback>
    </>
  );
}
