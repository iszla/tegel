import { useEffect, useState } from "react";
import { api, type Person } from "./api";

// A page-lifetime cache of names, filled in batches.
const known = new Map<string, Person>();
const listeners = new Set<() => void>();
let pending = new Set<string>();
let timer: number | undefined;

function request(ids: string[]) {
  for (const id of ids) if (id && !known.has(id)) pending.add(id);
  if (pending.size === 0 || timer !== undefined) return;
  timer = window.setTimeout(async () => {
    const batch = [...pending];
    pending = new Set();
    timer = undefined;
    try {
      for (const p of await api.people("", batch)) known.set(p.id, p);
    } finally {
      for (const id of batch) if (!known.has(id)) known.set(id, { id, name: id });
      listeners.forEach((l) => l());
    }
  }, 10);
}

export function remember(people: Person[]) {
  for (const p of people) known.set(p.id, p);
}

// useNames returns a name lookup for ids, re-rendering as names arrive.
export function useNames(ids: string[]): (id: string) => string {
  const [, setTick] = useState(0);
  const key = ids.join(",");
  useEffect(() => {
    const l = () => setTick((n) => n + 1);
    listeners.add(l);
    request(key.split(","));
    return () => {
      listeners.delete(l);
    };
  }, [key]);
  return (id) => known.get(id)?.name ?? (id ? "…" : "");
}
