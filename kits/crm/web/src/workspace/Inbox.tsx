import { useEffect, useRef, useState } from "react";
import { msg } from "@lingui/core/macro";
import { Trans, useLingui } from "@lingui/react/macro";
import { Bell, Zap } from "lucide-react";
import { api, type Notice } from "./api";
import type { Area } from "./area";
import { useWorkspace } from "./context";
import { useFormat } from "./format";
import { useLive } from "./live";
import { go } from "./nav";
import { Failure, useLoad } from "./ui";

// Inbox is the bell in the top bar, with the newest notifications.
export function Inbox() {
  const { t } = useLingui();
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const { me } = useWorkspace();
  const { data, reload } = useLoad(api.unread);
  useLive(`user:${me.id}`, () => void reload());
  useEffect(() => {
    if (!open) return;
    const away = (e: Event) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", away);
    return () => document.removeEventListener("pointerdown", away);
  }, [open]);
  const unread = data?.unread ?? 0;
  return (
    <div
      className="menu-wrap"
      ref={ref}
      onKeyDown={(e) => {
        if (e.key !== "Escape" || !open) return;
        setOpen(false);
        ref.current?.querySelector("button")?.focus();
      }}
    >
      <button type="button" className="btn btn-icon btn-ghost" aria-expanded={open} aria-label={unread ? t`Notifications, ${unread} unread` : t`Notifications`} onClick={() => setOpen(!open)}>
        <Bell className="ic" />
        {unread > 0 && <span className="count on-corner">{unread > 99 ? "99+" : unread}</span>}
      </button>
      {open && <Notices onClose={() => setOpen(false)} changed={reload} />}
    </div>
  );
}

function noticeKinds(areas: Area[]): NonNullable<Area["kinds"]> {
  const own = { "workspace.automation_problem": { label: msg`An automation doesn't work`, icon: Zap }, "workspace.automation_message": { label: msg`Automation`, icon: Zap } };
  return Object.assign(own, ...areas.map((a) => a.kinds));
}

// NoticeSettings is the settings section for which notifications to get.
export function NoticeSettings() {
  const { t } = useLingui();
  const { areas } = useWorkspace();
  const { data, error, reload } = useLoad(api.noticeKinds);
  const [refused, setRefused] = useState("");
  const kinds = noticeKinds(areas);
  return (
    <div className="stack">
      <div>
        <h2>
          <Trans>Notifications</Trans>
        </h2>
        <p className="help">
          <Trans>What you are told about, behind the bell.</Trans>
        </p>
      </div>
      {data && (
        <div className="list">
          {data.map((k) => (
            <label key={k.id} className="row">
              <span className="title">{kinds[k.id] ? t(kinds[k.id].label) : k.name}</span>
              <input
                type="checkbox"
                role="switch"
                className="switch"
                checked={k.on}
                onChange={(e) => {
                  setRefused("");
                  api.setNoticeKind(k.id, e.target.checked).then(reload, (err: Error) => setRefused(err.message));
                }}
              />
            </label>
          ))}
        </div>
      )}
      <Failure>{refused || error}</Failure>
    </div>
  );
}

function Notices({ onClose, changed }: { onClose: () => void; changed: () => Promise<void> }) {
  const { t } = useLingui();
  const f = useFormat();
  const { me, areas } = useWorkspace();
  const { data, error, reload } = useLoad(api.notices);
  useLive(`user:${me.id}`, () => void reload());
  const kinds = noticeKinds(areas);
  const open = async (n: Notice) => {
    onClose();
    if (n.path) go(n.path);
    if (n.unread) await api.markRead(n.id).then(changed, () => undefined);
  };
  return (
    <div className="menu right notices" role="dialog" aria-label={t`Notifications`}>
      <div className="notices-head">
        <b>
          <Trans>Notifications</Trans>
        </b>
        {Boolean(data?.unread) && (
          <span>
            <button type="button" className="link" onClick={() => void api.markAllRead().then(() => Promise.all([reload(), changed()]), () => undefined)}>
              <Trans>Mark all as read</Trans>
            </button>
          </span>
        )}
      </div>
      <Failure>{error}</Failure>
      {data?.notices.length === 0 && (
        <p className="muted notices-none">
          <Trans context="notifications">Nothing yet.</Trans>
        </p>
      )}
      {data?.notices.map((n) => {
        const Icon = kinds[n.kind]?.icon ?? Bell;
        return (
          <button type="button" key={n.id} className={n.unread ? "notice-item unread" : "notice-item"} onClick={() => void open(n)}>
            <Icon className="ic" />
            <span>
              <b>{n.title || t`No longer there`}</b>
              <span className="muted sm">{[kinds[n.kind] && t(kinds[n.kind].label), n.text, n.actor, f.ago(n.at).replaceAll(" ", "\u00a0")].filter(Boolean).join(" · ")}</span>
            </span>
          </button>
        );
      })}
    </div>
  );
}
