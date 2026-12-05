import { useEffect, useState } from "react";
import { api, type InboxPref } from "./api";
import { useCatalog } from "./catalog";
import { shortcutGroups } from "./CreateTask";
import { href } from "./nav";
import { Sec, SettingsNav, type NavItem } from "./Settings";
import { avatarClass, initials, useTheme, type Theme } from "./Shell";

const items: NavItem[] = [
  { id: "profile", name: "Profile" },
  { id: "appearance", name: "Appearance" },
  { id: "notifications", name: "Notifications" },
  { id: "shortcuts", name: "Shortcuts" },
];
export const meSectionName = (id?: string) => items.find((x) => x.id === id)?.name ?? "Profile";

// UserSettings is the signed-in person's own settings.
export function UserSettings({ section }: { section?: string }) {
  const { me } = useCatalog();
  const current = items.find((x) => x.id === section)?.id ?? items[0].id;
  return (
    <>
      <div className="page-head">
        <div>
          <h1>Your settings</h1>
          <p className="sub">{me.name || me.id}</p>
        </div>
      </div>
      <div className="set">
        <SettingsNav items={items} current={current} link={(id) => href({ name: "me", section: id })} />
        <div className="set-body">
          {current === "profile" && <Profile />}
          {current === "appearance" && <Appearance />}
          {current === "notifications" && <Notifications />}
          {current === "shortcuts" && <Keys />}
        </div>
      </div>
    </>
  );
}

function Profile() {
  const { me } = useCatalog();
  return (
    <Sec title="Profile" text="Your name and picture come from your account.">
      <div className="frow">
        <span className="fl">Picture</span>
        <div style={{ display: "flex", alignItems: "center", gap: 12 }}>
          <span className={`av ${avatarClass(me.id)}`} style={{ width: 40, height: 40, fontSize: 15 }}>
            {initials(me.name || me.id)}
          </span>
          <span className="muted" style={{ fontSize: 12.5 }}>
            Initials on a colour from your id.
          </span>
        </div>
      </div>
      <div className="frow">
        <span className="fl">Name</span>
        <span>{me.name || me.id}</span>
      </div>
      <div className="frow">
        <span className="fl">Role</span>
        <span>{me.admin ? "Admin" : me.canCreateProjects ? "Can create projects" : "Member"}</span>
      </div>
    </Sec>
  );
}

const themes: { id: Theme; name: string }[] = [
  { id: "system", name: "System" },
  { id: "light", name: "Light" },
  { id: "dark", name: "Dark" },
];

function Appearance() {
  const { theme, setTheme } = useTheme();
  return (
    <Sec title="Appearance" text="Saved on this account, so it follows you to other devices.">
      <div className="frow">
        <span className="fl">Theme</span>
        <div className="seg" role="group" aria-label="Theme">
          {themes.map((t) => (
            <button key={t.id} type="button" className={theme === t.id ? "on" : ""} aria-pressed={theme === t.id} onClick={() => setTheme(t.id)}>
              {t.name}
            </button>
          ))}
        </div>
      </div>
    </Sec>
  );
}

function Notifications() {
  const [prefs, setPrefs] = useState<InboxPref[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    api.inboxPrefs().then(setPrefs, (e: Error) => setError(e.message));
  }, []);
  const set = async (p: InboxPref, on: boolean) => {
    setPrefs((l) => l?.map((x) => (x.id === p.id ? { ...x, on } : x)) ?? null);
    try {
      await api.setInboxPref(p.id, on);
      setError("");
    } catch (e) {
      setError((e as Error).message);
      setPrefs((l) => l?.map((x) => (x.id === p.id ? { ...x, on: !on } : x)) ?? null);
    }
  };
  return (
    <Sec title="Notifications" text="What reaches your inbox." error={error}>
      <table className="tbl">
        <thead>
          <tr>
            <th>When</th>
            <th style={{ width: 90 }}>Inbox</th>
          </tr>
        </thead>
        <tbody>
          {(prefs ?? []).map((p) => (
            <tr key={p.id}>
              <td>{p.name}</td>
              <td>
                <button
                  type="button"
                  className={p.on ? "toggle on" : "toggle"}
                  role="switch"
                  aria-checked={p.on}
                  aria-label={p.name}
                  onClick={() => void set(p, !p.on)}
                />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </Sec>
  );
}

function Keys() {
  return (
    <Sec title="Shortcuts" text="Press ? anywhere to see these.">
      <div className="keys" style={{ padding: 16 }}>
        {shortcutGroups.map((g) => (
          <div key={g.title}>
            <div className="keys-title">{g.title}</div>
            {g.keys.map(([what, ks]) => (
              <div key={what} className="keys-row">
                <span>{what}</span>
                <span className="keys-k">
                  {ks.map((k) => (
                    <span key={k} className="kbd">
                      {k}
                    </span>
                  ))}
                </span>
              </div>
            ))}
          </div>
        ))}
      </div>
    </Sec>
  );
}
