import { useEffect, useRef, useState } from "react";
import useWorkspaceRead from "./useWorkspaceRead";

const transientPollCodes = new Set(["browser_request_timeout", "browser_network_error"]);

export function isTransientPollError(cause) {
  if (!cause || typeof cause !== "object") return false;
  if (transientPollCodes.has(cause.code)) return true;
  return cause.status === 408 || cause.status === 504;
}

/** Follows only an existing domain record. A read limit pauses observation, never marks failure. */
export default function useMediaFollow({
  identity,
  read,
  pending,
  enabled = true,
  guard,
}) {
  const automatic = useRef(false),
    latest = useRef(null),
    reads = useRef(0),
    consecutivePollErrors = useRef(0),
    loader = useRef(null),
    [paused, setPaused] = useState(false);
  const source = useWorkspaceRead({
    identity,
    characterScoped: false,
    enabled,
    read: async () => {
      const auto = automatic.current;
      try {
        const row = await read();
        consecutivePollErrors.current = 0;
        if (auto && guard && latest.current && !guard(latest.current, row))
          throw Error("原会话已经变化，请明确重新读取新的状态。");
        return { items: row ? [row] : [], next_cursor: "" };
      } catch (cause) {
        if (auto && latest.current && isTransientPollError(cause) && consecutivePollErrors.current < 3) {
          consecutivePollErrors.current += 1;
          return { items: [latest.current], next_cursor: "" };
        }
        throw cause;
      }
    },
  });
  latest.current = source.items[0];
  loader.current = source.load;
  const key = JSON.stringify(identity),
    isPending = !!source.items[0] && pending(source.items[0]);
  useEffect(() => {
    reads.current = 0;
    consecutivePollErrors.current = 0;
    setPaused(false);
  }, [key]);
  useEffect(() => {
    let alive = true,
      timer;
    const query = () => {
      if (!alive || document.hidden || reads.current >= 120) return;
      reads.current++;
      automatic.current = true;
      void loader.current().finally(() => {
        automatic.current = false;
      });
      if (reads.current >= 120) setPaused(true);
    };
    const visible = () => {
      clearTimeout(timer);
      if (!document.hidden && isPending && !source.error) query();
    };
    if (
      enabled &&
      isPending &&
      !source.busy &&
      !source.error &&
      !document.hidden &&
      reads.current < 120
    ) {
      const delay = 3000 * (consecutivePollErrors.current + 1);
      timer = setTimeout(query, delay);
    }
    document.addEventListener("visibilitychange", visible);
    return () => {
      alive = false;
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", visible);
    };
  }, [key, enabled, isPending, source.items[0], source.busy, source.error]);
  return {
    ...source,
    paused,
    load: () => {
      reads.current = 0;
      consecutivePollErrors.current = 0;
      setPaused(false);
      automatic.current = false;
      return source.load();
    },
  };
}
