import { useEffect, useState, type ReactNode } from "react";
import { Columns3, Inbox as InboxIcon, ListTodo, Menu, Monitor, Moon, Search, SlidersHorizontal, Sun, X } from "lucide-react";
import { api, type Board } from "./api";
import { useCatalog } from "./catalog";
import { href, type Route } from "./nav";
import { usePrefs } from "./prefs";
import { useUnread } from "./Inbox";

type Theme = "system" | "light" | "dark";
const nextTheme: Record<Theme, Theme> = { system: "light", light: "dark", dark: "system" };
const themeLabel: Record<Theme, string> = { system: "Theme: system", light: "Theme: light", dark: "Theme: dark" };

// Shell is the frame around every signed-in screen: the sidebar (projects,
// their boards, admin, the user) and the top bar (breadcrumb, search). On
// phones the sidebar is a drawer opened from the top bar.
export function Shell({ route, crumbs, onSearch, children }: { route: Route; crumbs: ReactNode; onSearch: () => void; children: ReactNode }) {
  const { me, projects } = useCatalog();
  const [prefs, setPrefs] = usePrefs<{ theme: Theme }>("app", { theme: "system" });
  const [boards, setBoards] = useState<Board[]>([]);
  const [drawer, setDrawer] = useState(false);
  const unread = useUnread(me.id);
  useEffect(() => {
    api.boards().then(setBoards, () => undefined);
  }, []);
  useEffect(() => setDrawer(false), [route]);

  const project = route.name === "list" ? new URLSearchParams(window.location.search).get("project") : null;
  const on = (yes: boolean) => (yes ? "side-item on" : "side-item");
  const theme = prefs.theme;
  const ThemeIcon = theme === "dark" ? Moon : theme === "light" ? Sun : Monitor;

  return (
    <div className="t-app" data-theme={theme === "system" ? undefined : theme}>
      <div className="shell">
        <nav className={drawer ? "side open" : "side"} aria-label="Tracker">
          <div className="tenant">
            <span className="logo" aria-hidden="true">
              T
            </span>
            Tracker
            <button type="button" className="btn btn-icon btn-ghost drawer-close" aria-label="Close menu" onClick={() => setDrawer(false)}>
              <X className="ic" />
            </button>
          </div>
          <a href={href({ name: "inbox" })} className={on(route.name === "inbox")}>
            <InboxIcon className="ic" />
            Inbox
            {unread > 0 && (
              <span className="side-count" aria-label={`${unread} unread`}>
                {unread}
              </span>
            )}
          </a>
          <a href={href({ name: "list" })} className={on(route.name === "list" && !project)}>
            <ListTodo className="ic" />
            All tasks
          </a>
          <a href={href({ name: "boards" })} className={on(route.name === "boards")}>
            <Columns3 className="ic" />
            Boards
          </a>
          <button type="button" className="side-item" onClick={onSearch}>
            <Search className="ic" />
            Search
            <span className="kbd" style={{ marginLeft: "auto" }}>
              Ctrl K
            </span>
          </button>
          {projects.length > 0 && <div className="side-head">Projects</div>}
          {projects.map((p) => {
            const board = boards.find((b) => b.projectId === p.id);
            return (
              <div key={p.id}>
                <a href={`${href({ name: "list" })}?project=${encodeURIComponent(p.id)}`} className={on(project === p.id)}>
                  <span className="proj" style={{ background: projectColour(p.id) }}>
                    {p.key.slice(0, 3)}
                  </span>
                  {p.name}
                </a>
                {board && (
                  <a href={href({ name: "board", id: board.id })} className={on(route.name === "board" && route.id === board.id) + " side-sub"}>
                    Board
                  </a>
                )}
              </div>
            );
          })}
          <div className="side-foot">
            {(me.admin || me.canCreateProjects) && (
              <a href={href({ name: "admin" })} className={on(route.name === "admin")}>
                <SlidersHorizontal className="ic" />
                Admin
              </a>
            )}
            <div className="side-item">
              <span className={`av ${avatarClass(me.id)}`}>{initials(me.name || me.id)}</span>
              <span className="side-name">{me.name || me.id}</span>
              <button
                type="button"
                className="btn btn-icon btn-ghost"
                style={{ marginLeft: "auto", width: 28, height: 28 }}
                aria-label={themeLabel[theme]}
                title={themeLabel[theme]}
                onClick={() => setPrefs({ theme: nextTheme[theme] })}
              >
                <ThemeIcon className="ic" />
              </button>
            </div>
          </div>
        </nav>
        {drawer && <div className="scrim" onClick={() => setDrawer(false)} />}
        <div className="main">
          <header className="top">
            <button type="button" className="btn btn-icon btn-ghost menu-btn" aria-label="Open menu" onClick={() => setDrawer(true)}>
              <Menu className="ic" />
            </button>
            <div className="crumbs">{crumbs}</div>
            <button type="button" className="search" onClick={onSearch}>
              <Search className="ic" />
              Search or jump to…<span className="kbd">Ctrl K</span>
            </button>
          </header>
          <div className="content">{children}</div>
        </div>
      </div>
    </div>
  );
}

// Colours for things identified only by an id: the same id always gets the
// same colour, and each one keeps white text readable.
const projectColours = ["#2F6FEB", "#B4447E", "#1D7F6E", "#9A5B12", "#6E44D9", "#B4361F", "#0E7490", "#4D7C0F"];

function hash(s: string): number {
  let h = 0;
  for (const c of s) h = (h * 31 + c.charCodeAt(0)) | 0;
  return Math.abs(h);
}

export const projectColour = (id: string) => projectColours[hash(id) % projectColours.length];
export const avatarClass = (id: string) => `av-${(hash(id) % 5) + 1}`;

export function initials(name: string): string {
  const parts = name.trim().split(/\s+/);
  return ((parts[0]?.[0] ?? "") + (parts.length > 1 ? (parts[parts.length - 1][0] ?? "") : "")).toUpperCase() || "?";
}
