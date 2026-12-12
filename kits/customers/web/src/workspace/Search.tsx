import { useEffect, useRef, useState } from "react";
import { useLingui } from "@lingui/react/macro";
import { File, Search as SearchIcon } from "lucide-react";
import { api, type SearchGroup } from "./api";
import { useWorkspace } from "./context";
import { go } from "./nav";

// Search is the window opened with Ctrl+K: pages at once, and what the
// kits find after two letters.
export function Search({ onClose }: { onClose: () => void }) {
  const { t } = useLingui();
  const { areas, can } = useWorkspace();
  const ref = useRef<HTMLDialogElement>(null);
  const [q, setQ] = useState("");
  const [groups, setGroups] = useState<SearchGroup[]>([]);
  const [asked, setAsked] = useState("");
  const [error, setError] = useState("");
  const [at, setAt] = useState(0);

  useEffect(() => {
    const d = ref.current;
    d?.showModal();
    return () => d?.close();
  }, []);

  const term = q.trim();
  useEffect(() => {
    setAt(0);
    if (term.length < 2) {
      setGroups([]);
      setAsked("");
      return;
    }
    const stop = new AbortController();
    const wait = window.setTimeout(() => {
      api.search(term, stop.signal).then(
        (g) => {
          setGroups(g);
          setAsked(term);
          setError("");
        },
        (e: Error) => stop.signal.aborted || setError(e.message),
      );
    }, 150);
    return () => {
      window.clearTimeout(wait);
      stop.abort();
    };
  }, [term]);

  const kinds = Object.assign({}, ...areas.map((a) => a.kinds ?? {})) as NonNullable<(typeof areas)[number]["kinds"]>;
  const pages = areas
    .flatMap((a) => a.menu ?? [])
    .filter((m) => can(m.perm))
    .map((m) => ({ title: t(m.label), detail: "", path: m.path, icon: m.icon }))
    .filter((m) => m.title.toLowerCase().includes(term.toLowerCase()));
  const lists = [
    ...groups.map((g) => ({ heading: kinds[g.kind] ? t(kinds[g.kind].label) : g.kind, items: g.hits.map((h) => ({ ...h, icon: kinds[g.kind]?.icon ?? File })) })),
    { heading: t`Pages`, items: pages },
  ].filter((l) => l.items.length > 0);
  const items = lists.flatMap((l) => l.items);
  const open = (path: string) => {
    onClose();
    go(path);
  };

  let n = -1;
  return (
    <dialog
      ref={ref}
      className="dialog wide"
      aria-label={t`Search`}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onMouseDown={(e) => e.target === ref.current && onClose()}
    >
      <div className="dialog-in">
        <div className="find">
          <SearchIcon className="ic" />
          <input
            autoFocus
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "ArrowDown") setAt((i) => Math.min(i + 1, items.length - 1));
              else if (e.key === "ArrowUp") setAt((i) => Math.max(i - 1, 0));
              else if (e.key === "Enter" && items[at]) open(items[at].path);
              else return;
              e.preventDefault();
            }}
            role="combobox"
            aria-expanded={items.length > 0}
            aria-controls="ws-found"
            aria-activedescendant={items[at] ? `ws-found-${at}` : undefined}
            aria-label={t`Search`}
            placeholder={t`Search everything`}
          />
        </div>
        <div className="found" id="ws-found" role="listbox" aria-label={t`Search`}>
          {lists.map((l) => (
            <div key={l.heading} role="group" aria-label={l.heading}>
              <div className="found-head">{l.heading}</div>
              {l.items.map((item) => {
                const i = ++n;
                return (
                  <div
                    key={item.path}
                    id={`ws-found-${i}`}
                    role="option"
                    aria-selected={i === at}
                    className={i === at ? "found-item on" : "found-item"}
                    onMouseMove={() => setAt(i)}
                    onClick={() => open(item.path)}
                  >
                    <item.icon className="ic" />
                    <span>{item.title}</span>
                    <span className="muted">{item.detail}</span>
                  </div>
                );
              })}
            </div>
          ))}
          {error && <p role="alert" className="found-none">{error}</p>}
          {!error && items.length === 0 && asked === term && term !== "" && <p className="found-none">{t`Nothing found`}</p>}
        </div>
      </div>
    </dialog>
  );
}
