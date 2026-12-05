import { useEffect, useState } from "react";
import { api, type Field } from "./api";

// A page-lifetime cache of each project's fields (those the user may see).
// invalidateFields drops it when someone changes field definitions.
const byProject = new Map<string, Field[]>();
const loading = new Set<string>();
const listeners = new Set<() => void>();
const notify = () => listeners.forEach((l) => l());

function request(projects: string[]) {
  for (const p of projects) {
    if (!p || byProject.has(p) || loading.has(p)) continue;
    loading.add(p);
    api
      .fields(p)
      .then(
        (fs) => byProject.set(p, fs),
        () => byProject.set(p, []), // hidden or gone: no fields
      )
      .finally(() => {
        loading.delete(p);
        notify();
      });
  }
}

export function invalidateFields() {
  byProject.clear();
  notify();
}

// useFields returns the fields of projects, by id, re-rendering as they
// load.
export function useFields(projects: string[]): Map<string, Field> {
  const [, setTick] = useState(0);
  const key = [...new Set(projects)].sort().join(",");
  useEffect(() => {
    const l = () => {
      setTick((n) => n + 1);
      request(key.split(","));
    };
    listeners.add(l);
    request(key.split(","));
    return () => {
      listeners.delete(l);
    };
  }, [key]);
  const out = new Map<string, Field>();
  for (const p of key.split(",")) for (const f of byProject.get(p) ?? []) out.set(f.id, f);
  return out;
}

// fieldsFor are a task's fields: its project's, for its type.
export function fieldsFor(all: Map<string, Field>, projectId: string, typeId: string): Field[] {
  return [...all.values()]
    .filter((f) => f.projectId === projectId && (!f.typeIds?.length || f.typeIds.includes(typeId)))
    .sort((a, b) => (a.position ?? 0) - (b.position ?? 0));
}
