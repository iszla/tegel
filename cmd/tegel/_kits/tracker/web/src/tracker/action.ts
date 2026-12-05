import { useCallback, useState } from "react";

// useAction runs a server call and keeps its error for display.
export function useAction() {
  const [error, setError] = useState("");
  const run = useCallback(async (fn: () => Promise<unknown>) => {
    try {
      await fn();
      setError("");
      return true;
    } catch (e) {
      setError((e as Error).message);
      return false;
    }
  }, []);
  return { error, run };
}
