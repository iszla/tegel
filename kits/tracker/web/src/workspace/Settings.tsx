import { Fragment, useEffect, useRef, useState, type FormEvent } from "react";
import { msg } from "@lingui/core/macro";
import { Trans, useLingui } from "@lingui/react/macro";
import { Trash2, UserPlus } from "lucide-react";
import { Assistants } from "./Assistants";
import { Automations } from "./Automations";
import type { Area } from "./area";
import { api, type Member, type Person, type Role } from "./api";
import { useToast, useWorkspace } from "./context";
import { NoticeSettings } from "./Inbox";
import { languageName } from "./language";
import { link } from "./nav";
import { Avatar, Choice, Failure, Field, FormDialog, PageHead, useLoad } from "./ui";

// Settings has the workspace's own sections and those of its areas.
export function Settings({ section }: { section: string }) {
  const { t } = useLingui();
  const { me, areas, can } = useWorkspace();
  const own: NonNullable<Area["settings"]> = [
    { path: "", label: msg`General`, Section: General },
    { path: "members", label: msg`Members`, Section: Members },
    { path: "notifications", label: msg`Notifications`, Section: NoticeSettings },
  ];
  if (me.assists) own.push({ path: "assistants", label: msg`AI assistants`, Section: Assistants });
  if (me.automates) own.push({ path: "automations", label: msg`Automations`, wide: true, Section: Automations });
  // Areas without a heading of their own come first, right after these.
  const sorted = [...areas.filter((a) => !a.label), ...areas.filter((a) => a.label)];
  const groups = [{ id: "", label: undefined as Area["label"], settings: own }, ...sorted.map((a) => ({ id: a.id, label: a.label, settings: a.settings ?? [] }))]
    .map((g) => ({ ...g, settings: g.settings.filter((s) => can(s.perm)) }))
    .filter((g) => g.settings.length > 0);
  const sections = groups.flatMap((g) => g.settings);
  const current = sections.find((s) => s.path === section.split("/")[0]) ?? sections[0];
  // On a phone the sections are one long line: show where in it we are.
  const nav = useRef<HTMLElement>(null);
  useEffect(() => {
    const on = nav.current?.querySelector<HTMLElement>(".on");
    if (on && nav.current) nav.current.scrollLeft = on.offsetLeft - nav.current.offsetLeft - 16;
  }, [current.path]);
  return (
    <>
      <PageHead title={<Trans>Settings</Trans>} />
      <div className="split">
        <nav className="split-nav" ref={nav} aria-label={t`Settings`}>
          {groups.map((g) => (
            <Fragment key={g.id}>
              {g.label && <div className="side-head">{t(g.label)}</div>}
              {g.settings.map((s) => (
                <a key={s.path} href={link(s.path ? `settings/${s.path}` : "settings")} className={s === current ? "on" : ""} aria-current={s === current ? "page" : undefined}>
                  {t(s.label)}
                </a>
              ))}
            </Fragment>
          ))}
        </nav>
        <div className={current.wide ? "wide-section" : "narrow"}>
          <current.Section rest={section.split("/").slice(1).join("/")} />
        </div>
      </div>
    </>
  );
}

function General() {
  const { t } = useLingui();
  const { me, can, reload } = useWorkspace();
  const toast = useToast();
  const [error, setError] = useState("");
  const save = async (change: { language?: string; theme?: typeof me.theme; email?: string }) => {
    setError("");
    try {
      await api.setChoices({ language: me.chosenLanguage, theme: me.theme, email: me.email, ...change });
      await reload();
      return true;
    } catch (e) {
      setError((e as Error).message);
      return false;
    }
  };
  async function saveCompany(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    setError("");
    try {
      await api.setCompany({ name: String(form.get("name")), language: String(form.get("language")) });
      await reload();
      toast(t`Saved`);
    } catch (err) {
      setError((err as Error).message);
    }
  }
  return (
    <div className="stack">
      <section className="stack">
        <h2>
          <Trans>For you</Trans>
        </h2>
        <div className="field">
          <span className="label">
            <Trans>Language</Trans>
          </span>
          <Choice
            label={t`Language`}
            value={me.chosenLanguage}
            options={[["", t`The company's`], ...me.languages.map((l): [string, string] => [l, languageName(l)])]}
            onChange={(language) => void save({ language })}
          />
        </div>
        <div className="field">
          <span className="label">
            <Trans>Appearance</Trans>
          </span>
          <Choice
            label={t`Appearance`}
            value={me.theme}
            options={[
              ["", t`Same as the system`],
              ["light", t`Light`],
              ["dark", t`Dark`],
            ]}
            onChange={(theme) => void save({ theme })}
          />
        </div>
        <Field label={t`Your email`} help={t`Where you get reminders, and answers to email you send from here.`}>
          {(id) => (
            <input
              id={id}
              className="input"
              type="email"
              autoComplete="email"
              maxLength={200}
              defaultValue={me.email}
              onBlur={(e) => e.target.value.trim() !== me.email && void save({ email: e.target.value.trim() }).then((ok) => ok && toast(t`Saved`))}
            />
          )}
        </Field>
      </section>
      {can("workspace.admin") && (
        <form className="stack" onSubmit={saveCompany}>
          <h2>
            <Trans>For the company</Trans>
          </h2>
          <Field label={t`Name`}>{(id) => <input id={id} className="input" name="name" defaultValue={me.company.name} maxLength={100} required />}</Field>
          <Field label={t`Language`} help={t`For people who haven't chosen their own, and for new customers.`}>
            {(id) => (
              <select id={id} className="input" name="language" defaultValue={me.companyLanguage}>
                <option value="">{t`The reader's`}</option>
                {me.languages.map((l) => (
                  <option key={l} value={l}>
                    {languageName(l)}
                  </option>
                ))}
              </select>
            )}
          </Field>
          <div>
            <button type="submit" className="btn btn-primary">
              <Trans>Save</Trans>
            </button>
          </div>
        </form>
      )}
      <Failure>{error}</Failure>
    </div>
  );
}

function useRoles(): [Role, string][] {
  const { t } = useLingui();
  return [
    ["owner", t`Owner`],
    ["staff", t`Staff`],
    ["accountant", t`Accountant`],
  ];
}

function Members() {
  const { t } = useLingui();
  const { me, can, reload } = useWorkspace();
  const roles = useRoles();
  const admin = can("workspace.admin");
  const { data: members, error, reload: again } = useLoad(api.members);
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<Member>();
  const [refused, setRefused] = useState("");
  const change = async (m: Member, role: Role) => {
    setRefused("");
    try {
      await api.setMember(m.id, role);
      if (m.id === me.id) await reload();
    } catch (e) {
      setRefused((e as Error).message);
    }
    await again();
  };
  return (
    <div className="stack">
      <div className="list">
        {members?.map((m) => (
          <div className="row" key={m.id}>
            <Avatar id={m.id} name={m.name} large />
            <span className="title">{m.name || t`Former user`}</span>
            {admin ? (
              <>
                <select className="input role" aria-label={t`Role of ${m.name}`} value={m.role} onChange={(e) => void change(m, e.target.value as Role)}>
                  {!m.role && <option value="">{t`No role`}</option>}
                  {roles.map(([r, name]) => (
                    <option key={r} value={r}>
                      {name}
                    </option>
                  ))}
                </select>
                <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Remove ${m.name}`} onClick={() => setRemoving(m)}>
                  <Trash2 className="ic" />
                </button>
              </>
            ) : (
              <span className="tag">{roles.find(([r]) => r === m.role)?.[1] ?? t`No role`}</span>
            )}
          </div>
        ))}
      </div>
      <Failure>{refused || error}</Failure>
      {admin && (
        <div>
          <button type="button" className="btn" onClick={() => setAdding(true)}>
            <UserPlus className="ic" />
            <Trans>Add a member</Trans>
          </button>
        </div>
      )}
      {adding && <AddMember onClose={() => setAdding(false)} onAdded={again} />}
      {removing && (
        <FormDialog
          title={t`Remove ${removing.name}?`}
          action={<Trans>Remove</Trans>}
          onClose={() => setRemoving(undefined)}
          onSave={async () => {
            await api.removeMember(removing.id);
            await again();
          }}
        >
          <p>
            <Trans>They can no longer see anything of the company. What they have written stays.</Trans>
          </p>
        </FormDialog>
      )}
    </div>
  );
}

function AddMember({ onClose, onAdded }: { onClose: () => void; onAdded: () => Promise<void> }) {
  const { t } = useLingui();
  const roles = useRoles();
  const [q, setQ] = useState("");
  const [found, setFound] = useState<Person[]>();
  const [person, setPerson] = useState<Person>();
  const [error, setError] = useState("");
  useEffect(() => {
    let current = true;
    setFound(undefined);
    if (person || !q.trim()) return;
    const wait = window.setTimeout(() => {
      api.findUsers(q).then(
        (f) => current && setFound(f),
        (e: Error) => current && setError(e.message),
      );
    }, 200);
    return () => {
      current = false;
      window.clearTimeout(wait);
    };
  }, [q, person]);
  return (
    <FormDialog
      title={t`Add a member`}
      action={<Trans>Add</Trans>}
      onClose={onClose}
      onSave={async (form) => {
        // A whole name that only one person has needs no choosing.
        const named = found?.filter((p) => p.name.toLocaleLowerCase() === q.trim().toLocaleLowerCase()) ?? [];
        const chosen = person ?? (named.length === 1 ? named[0] : undefined);
        if (!chosen) throw new Error(t`Choose a person from the list.`);
        await api.setMember(chosen.id, form.get("role") as Role);
        await onAdded();
      }}
    >
      <Field label={t`Name`} help={t`Somebody who already has an account. If nobody is found, try the whole name.`}>
        {(id) => (
          <input
            id={id}
            className="input"
            autoFocus
            autoComplete="off"
            value={person ? person.name : q}
            onChange={(e) => {
              setPerson(undefined);
              setQ(e.target.value);
            }}
          />
        )}
      </Field>
      {found && !person && (
        <div className="list" role="group" aria-label={t({ message: "People", context: "in the company" })}>
          {found.map((p) => (
            <button type="button" key={p.id} className="row" onClick={() => setPerson(p)}>
              <Avatar id={p.id} name={p.name} />
              <span className="title">{p.name}</span>
            </button>
          ))}
          {found.length === 0 && (
            <p className="row muted">
              <Trans>Nobody found</Trans>
            </p>
          )}
        </div>
      )}
      <Field label={t`Role`}>
        {(id) => (
          <select id={id} className="input" name="role" defaultValue="staff">
            {roles.map(([r, name]) => (
              <option key={r} value={r}>
                {name}
              </option>
            ))}
          </select>
        )}
      </Field>
      <Failure>{error}</Failure>
    </FormDialog>
  );
}
