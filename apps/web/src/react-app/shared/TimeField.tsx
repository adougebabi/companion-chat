import { useEffect, useId, useMemo, useRef, useState } from "react";
import { ClockIcon } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { cn } from "@/lib/utils";

const clockRe = /^(?:[01]\d|2[0-3]):[0-5]\d$/;

function useCompactViewport() {
  const [compact, setCompact] = useState(() =>
    typeof window !== "undefined" && typeof window.matchMedia === "function"
      ? window.matchMedia("(width < 640px)").matches
      : false,
  );
  useEffect(() => {
    if (typeof window === "undefined" || typeof window.matchMedia !== "function") return;
    const mq = window.matchMedia("(width < 640px)");
    const update = () => setCompact(mq.matches);
    update();
    mq.addEventListener?.("change", update);
    return () => mq.removeEventListener?.("change", update);
  }, []);
  return compact;
}

function parseClock(value: string): { hour: string; minute: string; valid: boolean } {
  const trimmed = String(value || "").trim();
  if (!clockRe.test(trimmed)) return { hour: "", minute: "", valid: false };
  const [hour, minute] = trimmed.split(":");
  return { hour, minute, valid: true };
}

const hours = Array.from({ length: 24 }, (_, i) => String(i).padStart(2, "0"));

function minuteOptions(stepMinutes: number, currentMinute: string) {
  const step = Math.max(1, Math.min(30, stepMinutes));
  const list: Array<{ value: string; custom: boolean }> = [];
  for (let m = 0; m < 60; m += step) {
    list.push({ value: String(m).padStart(2, "0"), custom: false });
  }
  if (currentMinute && !list.some((item) => item.value === currentMinute)) {
    list.push({ value: currentMinute, custom: true });
    list.sort((a, b) => Number(a.value) - Number(b.value));
  }
  return list;
}

export default function TimeField({
  value = "",
  onChange,
  onInput,
  id,
  name,
  disabled,
  readOnly,
  stepMinutes = 5,
  nextDay = false,
  placeholder = "选择时间",
  className,
  required,
  ...props
}: {
  value?: string;
  onChange?: (event: { target: { value: string }; currentTarget: null }) => void;
  onInput?: (event: { target: { value: string }; currentTarget: null }) => void;
  id?: string;
  name?: string;
  disabled?: boolean;
  readOnly?: boolean;
  stepMinutes?: number;
  nextDay?: boolean;
  placeholder?: string;
  className?: string;
  required?: boolean;
  "aria-label"?: string;
  "aria-invalid"?: boolean | "true" | "false";
  "aria-describedby"?: string;
  "aria-required"?: boolean | "true" | "false";
}) {
  const generatedId = useId();
  const controlId = id || generatedId;
  const compact = useCompactViewport();
  const [open, setOpen] = useState(false);
  const hourListRef = useRef<HTMLDivElement>(null);
  const minuteListRef = useRef<HTMLDivElement>(null);
  const parsed = parseClock(value);
  const [draftHour, setDraftHour] = useState(() => parsed.hour || "09");
  const [draftMinute, setDraftMinute] = useState(() => parsed.minute || "00");

  useEffect(() => {
    if (!open) return;
    const next = parseClock(value);
    setDraftHour(next.hour || "09");
    setDraftMinute(next.minute || "00");
    const scrollSelected = () => {
      for (const list of [hourListRef.current, minuteListRef.current]) {
        const selected = list?.querySelector<HTMLElement>('[aria-selected="true"]');
        if (selected && typeof selected.scrollIntoView === "function") {
          selected.scrollIntoView({ block: "center", inline: "nearest" });
        }
      }
    };
    const raf = typeof requestAnimationFrame === "function" ? requestAnimationFrame(scrollSelected) : 0;
    const timer = setTimeout(scrollSelected, 30);
    return () => {
      if (raf && typeof cancelAnimationFrame === "function") cancelAnimationFrame(raf);
      clearTimeout(timer);
    };
  }, [open, value]);

  const minutes = useMemo(
    () => minuteOptions(stepMinutes, parsed.valid ? parsed.minute : ""),
    [stepMinutes, parsed.valid, parsed.minute],
  );

  const commit = (h: string, m: string, closeAfter = false) => {
    const next = `${h}:${m}`;
    const event = { target: { value: next }, currentTarget: null };
    onChange?.(event);
    onInput?.(event);
    if (closeAfter) setOpen(false);
  };

  const label = props["aria-label"] || "选择时间";
  const picker = (
    <div className="grid gap-3 p-3" data-testid="time-picker-panel">
      <div className="grid grid-cols-2 gap-2">
        <div className="grid gap-1">
          <span className="px-2 text-xs font-medium text-muted-foreground">时</span>
          <div ref={hourListRef} className="max-h-56 overflow-y-auto rounded-md border border-border p-1" role="listbox" aria-label={`${label}小时`}>
            {hours.map((h) => (
              <button
                key={h}
                type="button"
                role="option"
                aria-selected={draftHour === h}
                className={cn(
                  "flex w-full items-center justify-between rounded px-2 py-1.5 text-sm min-h-[36px] sm:min-h-[32px]",
                  compact && "min-h-[44px]",
                  draftHour === h ? "bg-primary text-primary-foreground font-medium" : "hover:bg-muted",
                )}
                onClick={() => {
                  setDraftHour(h);
                  commit(h, draftMinute, false);
                }}
              >
                <span>{h} 时</span>
              </button>
            ))}
          </div>
        </div>
        <div className="grid gap-1">
          <span className="px-2 text-xs font-medium text-muted-foreground">分</span>
          <div ref={minuteListRef} className="max-h-56 overflow-y-auto rounded-md border border-border p-1" role="listbox" aria-label={`${label}分钟`}>
            {minutes.map(({ value: m, custom }) => (
              <button
                key={m}
                type="button"
                role="option"
                aria-selected={draftMinute === m}
                className={cn(
                  "flex w-full items-center justify-between gap-1 rounded px-2 py-1.5 text-sm min-h-[36px] sm:min-h-[32px]",
                  compact && "min-h-[44px]",
                  draftMinute === m ? "bg-primary text-primary-foreground font-medium" : "hover:bg-muted",
                )}
                onClick={() => {
                  setDraftMinute(m);
                  commit(draftHour, m, !compact);
                }}
              >
                <span>{m} 分</span>
                {custom && <span className="text-[11px] opacity-80">当前值</span>}
              </button>
            ))}
          </div>
        </div>
      </div>
      <div className="flex items-center justify-between gap-2 border-t border-border pt-2">
        <span className="text-xs text-muted-foreground">
          已选：{draftHour}:{draftMinute}{nextDay ? "（次日）" : ""}
        </span>
        <Button type="button" size="sm" onClick={() => commit(draftHour, draftMinute, true)}>
          完成
        </Button>
      </div>
    </div>
  );

  const trigger = (
    <Button
      {...props}
      id={controlId}
      type="button"
      variant="outline"
      role="combobox"
      aria-expanded={open}
      aria-required={required}
      disabled={disabled || readOnly}
      data-time-field=""
      className={cn("w-full min-w-0 justify-between gap-2 text-foreground", className)}
      onClick={compact ? () => setOpen(true) : undefined}
    >
      <span className="flex min-w-0 items-center gap-1.5 truncate">
        <span className="truncate">{parsed.valid ? value : placeholder}</span>
        {parsed.valid && nextDay && (
          <Badge variant="secondary" className="shrink-0 text-[10px]">
            次日
          </Badge>
        )}
      </span>
      <ClockIcon className="size-4 shrink-0" />
    </Button>
  );

  return (
    <span className="relative inline-flex w-full min-w-0">
      {compact ? (
        <>
          {trigger}
          <Sheet open={open} onOpenChange={setOpen}>
            <SheetContent side="bottom" className="max-h-[85dvh] rounded-t-2xl pb-6">
              <SheetHeader>
                <SheetTitle>{label}</SheetTitle>
              </SheetHeader>
              {picker}
            </SheetContent>
          </Sheet>
        </>
      ) : (
        <Popover open={open} onOpenChange={setOpen}>
          <PopoverTrigger asChild>{trigger}</PopoverTrigger>
          <PopoverContent className="w-64 p-0" align="start">
            {picker}
          </PopoverContent>
        </Popover>
      )}
      {name && <input type="hidden" name={name} value={value || ""} />}
    </span>
  );
}
