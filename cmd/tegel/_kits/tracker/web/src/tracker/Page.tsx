import { useEffect, useState, type ComponentType } from "react";
import { useLingui } from "@lingui/react/macro";
import { ExternalLink, X } from "lucide-react";
import { link } from "../workspace";
import { Tracker } from "./catalog";
import { CreateTask, Shortcuts } from "./CreateTask";
import { closePeek, go, href, pageKey, peeked } from "./nav";
import { TaskDetail } from "./TaskDetail";

type Params = { params: Record<string, string> };

// page makes a page of the workspace from one of the tracker's screens. A
// screen that peeks shows the task in the address, ?task=BE-12, in a panel.
export function page(Screen: ComponentType<Params>, { peeks = false } = {}): ComponentType<Params> {
  return function TrackerPage({ params }: Params) {
    // Each navigation remounts the screen, which reads its filters from the
    // address. Opening or closing the task panel isn't a new visit.
    const [visit, setVisit] = useState(0);
    const [peek, setPeek] = useState(peeked);
    useEffect(() => {
      let at = pageKey();
      const on = () => {
        setPeek(peeked());
        if (pageKey() === at) return;
        at = pageKey();
        setVisit((v) => v + 1);
      };
      window.addEventListener("popstate", on);
      return () => window.removeEventListener("popstate", on);
    }, []);
    return (
      <Tracker>
        <Screen key={visit} params={params} />
        {peeks && peek && <Peek taskKey={peek} />}
        <Keys />
      </Tracker>
    );
  };
}

// Keys are the tracker's shortcuts: c, ?, and g followed by a letter. They
// do nothing while somebody is typing.
function Keys() {
  const [overlay, setOverlay] = useState<"" | "create" | "shortcuts">("");
  useEffect(() => {
    let g = 0;
    const places: Record<string, string> = {
      h: link(""),
      l: href({ name: "list" }),
      b: href({ name: "boards" }),
      p: href({ name: "planning" }),
      r: href({ name: "roadmap" }),
      w: href({ name: "week" }),
    };
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement;
      if (e.metaKey || e.ctrlKey || e.altKey || t.closest("input, textarea, select, [contenteditable], .overlay, dialog, [role=dialog]")) return;
      if (Date.now() - g < 1000) {
        g = 0;
        if (places[e.key]) go(places[e.key]);
        return;
      }
      if (e.key === "g") g = Date.now();
      else if (e.key === "c") (e.preventDefault(), setOverlay("create"));
      else if (e.key === "?") setOverlay("shortcuts");
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  if (overlay === "create") return <CreateTask onClose={() => setOverlay("")} />;
  if (overlay === "shortcuts") return <Shortcuts onClose={() => setOverlay("")} />;
  return null;
}

// Peek is the task panel over the list or board. Escape closes it.
function Peek({ taskKey }: { taskKey: string }) {
  const { t } = useLingui();
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !(e.target as HTMLElement).closest("input, textarea, select, .menu, .overlay")) closePeek();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  return (
    <div className="peek">
      <div className="scrim peek-scrim" onClick={closePeek} />
      <aside className="panel" aria-label={t`Task ${taskKey}`}>
        <div className="panel-top">
          <span className="key">{taskKey}</span>
          <div className="actions">
            <a href={href({ name: "task", key: taskKey })} className="btn btn-ghost btn-icon" aria-label={t`Open as full page`} title={t`Open as full page`}>
              <ExternalLink className="ic" />
            </a>
            <button type="button" className="btn btn-ghost btn-icon" aria-label={t`Close`} title={t`Close (Esc)`} onClick={closePeek}>
              <X className="ic" />
            </button>
          </div>
        </div>
        <div className="panel-body">
          <TaskDetail key={taskKey} taskKey={taskKey} mode="panel" />
        </div>
      </aside>
    </div>
  );
}
