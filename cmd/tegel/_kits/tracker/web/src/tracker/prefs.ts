import { useCallback, useEffect, useRef, useState } from "react";
import { api } from "./api";

// usePrefs keeps one view's preferences on the server, per user. It
// returns fallback until they load, and saves changes shortly after.
export function usePrefs<T>(view: string, fallback: T): [T, (next: T) => void] {
  const [value, setValue] = useState<T>(fallback);
  const timer = useRef<number | undefined>(undefined);
  const fallbackRef = useRef(fallback);
  useEffect(() => {
    let live = true;
    setValue(fallbackRef.current);
    api.prefs(view).then(
      (p) => live && p != null && setValue({ ...fallbackRef.current, ...(p as T) }),
      () => undefined, // keep the fallback
    );
    return () => {
      live = false;
    };
  }, [view]);
  const set = useCallback(
    (next: T) => {
      setValue(next);
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => void api.setPrefs(view, next).catch(() => undefined), 400);
    },
    [view],
  );
  return [value, set];
}
