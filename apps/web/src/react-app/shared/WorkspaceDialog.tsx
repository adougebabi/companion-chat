import { useRef, type ReactNode } from "react";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog";
export default function WorkspaceDialog({
  open,
  onOpenChange,
  title,
  description,
  children,
  footer,
  headerAction,
  wide = false,
  returnFocus,
  busy = false,
  className = "",
  testId,
  mobileMode = "page",
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description?: ReactNode;
  children: ReactNode;
  footer?: ReactNode;
  /** One optional icon action beside Close; overlay.css owns both hit areas. */
  headerAction?: ReactNode;
  wide?: boolean;
  returnFocus?: () => HTMLElement | null;
  busy?: boolean;
  className?: string;
  testId?:string;
  mobileMode?: "page" | "sheet" | "dialog";
}) {
  const titleRef = useRef<HTMLHeadingElement>(null);
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        data-testid={testId}
        data-workspace-dialog=""
        data-mobile-mode={mobileMode}
        data-has-header-action={headerAction ? "" : undefined}
        onOpenAutoFocus={(event) => {
          if (window.matchMedia('(width < 640px)').matches) {
            event.preventDefault();
            titleRef.current?.focus();
          }
        }}
        showCloseButton={!busy}
        onEscapeKeyDown={(event) => {
          if (busy) event.preventDefault();
        }}
        onInteractOutside={(event) => {
          if (busy) event.preventDefault();
        }}
        onCloseAutoFocus={(event) => {
          const source = returnFocus?.();
          // A trigger disabled by the action it opened (e.g. a submitted
          // command awaiting readback) cannot take focus; stay inside the
          // dialog that still contains it rather than escaping behind it.
          const target =
            source?.isConnected &&
            !source.matches(':disabled,[aria-disabled="true"]')
              ? source
              : (source?.isConnected
                  ? source.closest<HTMLElement>('[role="dialog"][data-state="open"]')
                  : null) ||
                [...document.querySelectorAll<HTMLElement>('[role="dialog"][data-state="open"]')]
                  .filter((dialog) => dialog !== event.currentTarget)
                  .pop() ||
                document.querySelector<HTMLElement>(".replica-page-heading h1");
          if (target?.isConnected) {
            event.preventDefault();
            target.focus({ preventScroll: true });
          }
        }}
        className={
          "react-workspace replica-dialog" +
          (wide ? " replica-dialog-wide" : "") +
          " " +
          className
        }
      >
        <DialogHeader className="text-center sm:text-left">
          <DialogTitle ref={titleRef} tabIndex={-1} className="outline-none">{title}</DialogTitle>
          <DialogDescription>
            {description || "查看详细信息与相关操作。"}
          </DialogDescription>
        </DialogHeader>
        {headerAction && <div data-workspace-dialog-part="header-action">{headerAction}</div>}
        <div className="replica-dialog-body">{children}</div>
        {footer && <DialogFooter>{footer}</DialogFooter>}
      </DialogContent>
    </Dialog>
  );
}
