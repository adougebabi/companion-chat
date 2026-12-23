import useOperationIssue from './useOperationIssue';
import {
  useEffect,
  useMemo,
  useSyncExternalStore,
  useId,
  useState,
  useRef,
} from "react";
import { Button } from "@/components/ui/button";
import { InlineForm } from "@/components/patterns";
import { toast } from "sonner";
import { createDomainCommand } from "@/state/domain-command.mjs";
import { useWorkspace, afterPaint } from "../page";
import WorkspaceDialog from "./WorkspaceDialog";
import { InlineFeedback } from "./Presentation";

import ConfirmationFrame from "./ConfirmationFrame";
import CommandSyncAction from './CommandSyncAction';
import {
  AlertDialogAction,
  AlertDialogCancel,
} from "@/components/ui/alert-dialog";
function InlineCommand({ title, children, footer, composer, className = "" }) {
  return (
    <section
      data-slot="workspace-command-inline"
      data-layout={composer ? "composer" : undefined}
      className={"replica-inline-command lp-stack " + className}
      aria-label={title}
    >
      {children}
      {footer && <div className="lp-action-row">{footer}</div>}
    </section>
  );
}
export default function WorkspaceCommandDialog({
  action,
  onClose,
  returnFocus,
}) {
  const w = useWorkspace(),
    owner = w.state.session.actorId,
    formId = useId(),
    inline = action.presentation === "inline",
    composer = inline && action.layout === "composer",
    Frame = inline ? InlineCommand : WorkspaceDialog;
  const model = useMemo(
    () =>
      createDomainCommand({
        ...action,
        owner,
        ownerCurrent: () => w.state.session?.actorId === owner,
      }),
    [owner, action.identity],
  );
  const state = useSyncExternalStore(
    model.subscribe,
    model.getSnapshot,
    model.getSnapshot,
  );
  const [discardOpen, setDiscardOpen] = useState(false),
    [editedError, setEditedError] = useState(""),
    reviewHeading=useRef(null);
  useEffect(()=>{if(state.review)void afterPaint(()=>{if(reviewHeading.current?.isConnected){reviewHeading.current.scrollIntoView({block:'nearest'});reviewHeading.current.focus({preventScroll:true});}});},[state.review]);
  const syncAvailable=action.readLatest&&(!action.canReviewLatest||action.canReviewLatest(state.draft));
  const recoveryMessage = state.readbackPending
    ? "原操作已有回执，请只读恢复页面结果。"
    : state.pending && !state.pending.rejection
      ? "上一次提交的结果尚未确认，请先核对或重试原提交。"
      : state.needsRebase || state.pending?.rejection
        ? "请先同步并核对最新资料，当前输入仍会保留。"
        : "";
  const visibleError = state.error && state.error !== editedError ? state.error : "";
  const recovering=!!(state.pending||state.review||state.readbackPending||state.needsRebase);
  useOperationIssue({needed:recovering||!!state.error,title:action.title+'：待核对',identity:'command:'+owner+':'+action.identity,persist:true,data:{pending:state.pending,latest:state.review?.object,draft:state.draft,accepted:state.accepted,error:state.error}});
  const editDraft = (values) => {
    if (!state.pending && !state.readbackPending && !state.needsRebase)
      setEditedError(state.error);
    model.edit(values);
  };
  const submitCommand = async (retry = false) => {
    setEditedError("");
    await model.submit(retry);
    if (model.live() && model.state.error) toast.error(model.state.error);
  };
  useEffect(() => {
    model.start();
    return () => model.dispose();
  }, [model]);
  useEffect(() => {
    if (state.finished && !action.keepOpen) {
      onClose();
      if (inline)
        void afterPaint(() => {
          const target = returnFocus?.();
          if (target?.isConnected) target.focus({ preventScroll: true });
        });
    }
  }, [state.finished]);
  const discardAndClose = () => {
    if (action.resetDraft) {
      model.edit(action.resetDraft(state.draft));
      return;
    }
    model.discardDraft();
    onClose();
    if (inline)
      void afterPaint(() => {
        const target = returnFocus?.();
        if (target?.isConnected) target.focus({ preventScroll: true });
      });
  };
  const dismiss = () => {
    if(recovering&&!inline&&!action.resetDraft){if(state.draft&&!model.persist())return;onClose();return;}
    let dirty = false;
    if (action.confirmDiscard) {
      try {
        dirty = action.isDirty
          ? action.isDirty(state.draft)
          : JSON.stringify(state.draft) !== JSON.stringify(action.initial);
      } catch {
        dirty = true;
      }
    }
    if (
      dirty &&
      !state.busy &&
      !state.pending &&
      !state.readbackPending &&
      !state.accepted
    ) {
      setDiscardOpen(true);
      return;
    }
    discardAndClose();
  };
  const submitButton = <Button
    type="submit"
    form={formId}
    disabled={state.busy || !!state.pending || state.readbackPending || state.needsRebase || state.finished || action.disabled || (action.canSubmit && !action.canSubmit(state.draft))}
  >{state.busy ? "正在处理…" : action.submitLabel || "确认提交"}</Button>;
  return (
    <>
      <Frame
        open
        wide={action.wide}
        className={action.className}
        {...(inline ? {composer} : {})}
        returnFocus={returnFocus}
        onOpenChange={(open) => {
          if (!open) dismiss();
        }}
        title={action.title}
        description={
          action.description ||
          "核对后提交；未确认的原请求和已接受的回执会保留。"
        }
        footer={(!composer || visibleError || recoveryMessage || state.review) &&
          <div className="replica-command-footer">
            {state.busy && !visibleError && (
              <InlineFeedback kind="progress">
                {action.busyMessage || "正在提交请求并确认最新状态，请稍候…"}
              </InlineFeedback>
            )}
            {(visibleError || recoveryMessage) && (
              <InlineFeedback kind={state.readbackPending||state.pending&&!state.pending.rejection?'action-required':state.needsRebase||state.pending?.rejection?'warning':'error'}>
                {visibleError || recoveryMessage}
              </InlineFeedback>
            )}
            <div className="replica-command-footer-actions">
              {state.pending && !state.pending.rejection && (
                <Button
                  variant="outline"
                  disabled={state.busy || action.disabled}
                  onClick={() => void submitCommand(true)}
                >
                  核对或重试原提交
                </Button>
              )}
              {syncAvailable&&(!composer||state.needsRebase||state.pending?.rejection)&&<CommandSyncAction state={state} onReview={model.reviewLatest} placement={state.needsRebase||state.pending?.rejection?'recovery':'footer'}/>}
              {state.readbackPending && (
                <Button
                  variant="outline"
                  disabled={state.busy}
                  onClick={() => void model.finishReadback()}
                >
                  只读恢复页面结果
                </Button>
              )}
              {!composer && <Button variant="outline" onClick={dismiss}>
                {action.cancelLabel || "取消"}
              </Button>}
              {!composer && submitButton}
            </div>
          </div>
        }
      >
        <div className="lp-stack">
          {state.notice && !visibleError && (
            <InlineFeedback kind="information">
              {state.notice}
            </InlineFeedback>
          )}
          {state.draft && (composer ? <InlineForm id={formId} actions={submitButton} onSubmit={event => {event.preventDefault(); void submitCommand();}}>
            {action.fields(state.draft, editDraft)}
          </InlineForm> :
            <form
              id={formId}
              className="lp-form"
              onSubmit={(event) => {
                event.preventDefault();
                void submitCommand();
              }}
            >
              {action.fields(state.draft, editDraft)}
            </form>
          )}
          {recovering&&<p className="text-sm text-muted-foreground">原提交、草稿与最新资料已保留。需要完整核对时，可先返回页面，再到管理中心的「诊断与任务 → 操作排查记录」查看；返回后仍可继续原操作。</p>}
          {state.pending&&action.pendingSummary?.(state.pending.value)}
          {state.review && (
            <section className="lp-stack">
              <h3 ref={reviewHeading} tabIndex={-1}>核对最新资料</h3>
              {action.reviewSummary ? <>
                {action.reviewSummary(state.review.object)}

              </> : null}
              <Button
                disabled={state.busy}
                onClick={() => model.confirmLatest()}
              >
                已核对，采用最新基线
              </Button>
            </section>
          )}
        </div>
      </Frame>
      {discardOpen && (
        <ConfirmationFrame
          title={action.discardTitle || "放弃这次资料修改？"}
          description="未保存的修改将被放弃，已经保存的资料保持不变。"
          onClose={() => setDiscardOpen(false)}
        >
          <AlertDialogCancel>继续编辑</AlertDialogCancel>
          <AlertDialogAction
            onClick={() => {
              setDiscardOpen(false);
              discardAndClose();
            }}
          >
            放弃修改
          </AlertDialogAction>
        </ConfirmationFrame>
      )}
    </>
  );
}
