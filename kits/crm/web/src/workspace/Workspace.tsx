import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { i18n } from "@lingui/core";
import { I18nProvider } from "@lingui/react";
import { Trans } from "@lingui/react/macro";
import { api, NotMember, type Me } from "./api";
import type { Area } from "./area";
import { AutomationPage } from "./Automations";
import { ToastContext, WorkspaceContext, type Crumb, type Toast } from "./context";
import { Home } from "./Home";
import { browserLanguage, showLanguage } from "./language";
import { link, match, onLinkClick, usePath } from "./nav";
import { Search } from "./Search";
import { Settings } from "./Settings";
import { Shell, type CreateDialog } from "./Shell";
import { SignIn } from "./SignIn";
import { Empty } from "./ui";
import "@fontsource-variable/inter";
import "./tokens.css";
import "./ui.css";

type State = { me: Me | null } | { failed: "member" | "server" };

// Workspace is the whole signed-in app. areas are the kits' parts, in the
// order their pages are listed in the menu.
export function Workspace({ areas }: { areas: Area[] }) {
  const [state, setState] = useState<State>();
  const load = useCallback(async () => {
    let next: State;
    try {
      next = { me: await api.me() };
    } catch (e) {
      next = { failed: e instanceof NotMember ? "member" : "server" };
    }
    // The texts first, so nothing is shown in the wrong language.
    await showLanguage("me" in next && next.me ? next.me.language : browserLanguage(), areas);
    setState(next);
  }, [areas]);
  useEffect(() => {
    void load();
  }, [load]);

  if (!state) return null;
  const theme = ("me" in state && state.me?.theme) || undefined;
  return (
    <I18nProvider i18n={i18n}>
      <div className="ws" data-theme={theme} onClick={onLinkClick}>
        {"failed" in state ? (
          <main className="center">
            {state.failed === "member" ? (
              <Empty title={<Trans>You aren't a member of this company</Trans>}>
                <p>
                  <Trans>Ask one of its owners to add you.</Trans>
                </p>
                <button type="button" className="btn" onClick={() => void api.signOut()}>
                  <Trans>Sign out</Trans>
                </button>
              </Empty>
            ) : (
              <Empty title={<Trans>The server didn't answer</Trans>}>
                <button type="button" className="btn" onClick={() => void load()}>
                  <Trans>Try again</Trans>
                </button>
              </Empty>
            )}
          </main>
        ) : state.me ? (
          <SignedIn me={state.me} areas={areas} reload={load} />
        ) : (
          <SignIn onSignedIn={load} />
        )}
      </div>
    </I18nProvider>
  );
}

function SignedIn({ me, areas, reload }: { me: Me; areas: Area[]; reload: () => Promise<void> }) {
  const [searching, setSearching] = useState(false);
  const [creating, setCreating] = useState<{ Dialog: CreateDialog }>();
  const [crumb, setCrumb] = useState<Crumb>({ name: "" });
  const value = useMemo(() => ({ me, areas, reload, setCrumb, can: (perm?: string) => !perm || me.permissions.includes(perm) }), [me, areas, reload]);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey) || e.key.toLowerCase() !== "k") return;
      e.preventDefault();
      setSearching((s) => !s);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  return (
    <WorkspaceContext.Provider value={value}>
      <Toasts>
        <Shell crumb={crumb} onSearch={() => setSearching(true)} onCreate={(Dialog) => setCreating({ Dialog })}>
          <CurrentPage areas={areas} can={value.can} />
        </Shell>
        {searching && <Search onClose={() => setSearching(false)} />}
        {creating && <creating.Dialog onClose={() => setCreating(undefined)} />}
      </Toasts>
    </WorkspaceContext.Provider>
  );
}

function CurrentPage({ areas, can }: { areas: Area[]; can: (perm?: string) => boolean }) {
  const path = usePath();
  if (path === "") return <Home />;
  const automation = match("settings/automations/:id", path);
  if (automation && automation.id !== "log" && can("workspace.admin")) return <AutomationPage key={path} params={automation} />;
  if (path === "settings" || path.startsWith("settings/")) return <Settings section={path.slice("settings/".length)} />;
  for (const page of areas.flatMap((a) => a.pages)) {
    const params = match(page.path, path);
    if (params && can(page.perm)) return <page.Page params={params} />;
  }
  return (
    <Empty title={<Trans>This page doesn't exist</Trans>}>
      <a href={link("")}>
        <Trans>Go to the first page</Trans>
      </a>
    </Empty>
  );
}

// Toasts shows one message at a time, at the bottom of the window.
function Toasts({ children }: { children: ReactNode }) {
  const [toast, setToast] = useState<{ text: string; undo?: () => void }>();
  const timer = useRef(0);
  const show = useCallback<Toast>((text, undo) => {
    window.clearTimeout(timer.current);
    setToast({ text, undo });
    timer.current = window.setTimeout(() => setToast(undefined), undo ? 8000 : 4000);
  }, []);
  return (
    <ToastContext.Provider value={show}>
      {children}
      <div role="status">
        {toast && (
          <div className="toast">
            {toast.text}
            {toast.undo && (
              <button
                type="button"
                className="link"
                onClick={() => {
                  toast.undo?.();
                  setToast(undefined);
                }}
              >
                <Trans>Undo</Trans>
              </button>
            )}
          </div>
        )}
      </div>
    </ToastContext.Provider>
  );
}
