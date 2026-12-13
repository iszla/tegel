import { useCallback, useEffect, useState, type ComponentType, type FormEvent, type ReactNode } from "react";
import type { MessageDescriptor } from "@lingui/core";
import { msg } from "@lingui/core/macro";
import { Trans, useLingui } from "@lingui/react/macro";
import { Check, Copy, Lock, Plus } from "lucide-react";
import {
  api,
  categoryLabel,
  newStatusId,
  type Access,
  type App,
  type Attempt,
  type Category,
  type EstimateScheme,
  type Field,
  type FieldGroup,
  type FieldKind,
  type InstalledApp,
  type Period,
  type Project,
} from "./api";
import { useAction } from "./action";
import { useCrumb, useFormat, useWorkspace } from "../workspace";
import { Tracker, useCatalog } from "./catalog";
import { invalidateFields } from "./fields";
import { go, href } from "./nav";
import { useNames } from "./people";
import { PersonPicker } from "./PersonPicker";
import { AddPeriod, forgetPeriods } from "./Planning";
import { statusIcon } from "./Status";

// Settings: sections of the workspace's, for everyone's statuses, sizes and
// so on, and a project's own page.

type NavItem = { id: string; name: MessageDescriptor };

function SettingsNav({ items, current, link }: { items: NavItem[]; current: string; link: (id: string) => string }) {
  const { t } = useLingui();
  return (
    <nav className="rep-nav" aria-label={t`Settings`}>
      {items.map((it) => (
        <a key={it.id} href={link(it.id)} className={current === it.id ? "on" : undefined} aria-current={current === it.id ? "page" : undefined}>
          {t(it.name)}
        </a>
      ))}
    </nav>
  );
}

// Sec is one settings section: a heading, what it does, then rows.
export function Sec(props: { title: string; text?: ReactNode; actions?: ReactNode; error?: string; children?: ReactNode }) {
  return (
    <section className="set-section">
      <header>
        <div>
          <h2>{props.title}</h2>
          {props.text && <p>{props.text}</p>}
        </div>
        {props.actions && <div className="actions">{props.actions}</div>}
      </header>
      {props.error && (
        <p role="alert" className="form-error" style={{ margin: "12px 16px" }}>
          {props.error}
        </p>
      )}
      {props.children}
    </section>
  );
}

const roles = [
  { id: "tracker-viewer", name: msg`Can see` },
  { id: "tracker-member", name: msg`Can work` },
  { id: "tracker-lead", name: msg`Leads` },
];
function useRoleName() {
  const { t } = useLingui();
  return (id: string) => {
    const role = roles.find((r) => r.id === id);
    return role ? t(role.name) : id;
  };
}

// section makes a section of the workspace's settings from one of these.
export function section(Section: ComponentType) {
  return () => (
    <Tracker>
      <Section />
    </Tracker>
  );
}

export function Projects() {
  const { t } = useLingui();
  const { me, reload } = useCatalog();
  const { can, reload: reloadMe } = useWorkspace();
  const [all, setAll] = useState<Project[]>([]);
  const [adding, setAdding] = useState(false);
  const { error, run } = useAction();
  const load = useCallback(async () => setAll(await api.projects(true)), []);
  useEffect(() => {
    void load();
  }, [load]);
  async function create(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const f = new FormData(e.currentTarget);
    const key = String(f.get("key")).toUpperCase();
    if (await run(() => api.createProject(key, String(f.get("name")), f.get("private") === "on"))) {
      await reload();
      // With a first project, the tracker's pages open up.
      if (!can("tracker.task.view")) await reloadMe();
      go(href({ name: "settings", key }));
    }
  }
  return (
    <Sec
      title={t`Projects`}
      text={t`Every task belongs to a project, whose key starts the task's, as in BE-42. Open a project to change its estimates, fields, access and logged time.`}
      error={error}
      actions={
        me.canCreateProjects && (
          <button type="button" className="btn btn-primary" onClick={() => setAdding(!adding)}>
            <Plus className="ic" />
            <Trans>New project</Trans>
          </button>
        )
      }
    >
      {adding && (
        <form onSubmit={create}>
          <div className="frow">
            <label htmlFor="np-name">
              <Trans>Name</Trans>
            </label>
            <input id="np-name" name="name" className="input" required autoFocus />
          </div>
          <div className="frow">
            <label htmlFor="np-key">
              <Trans>Key</Trans>
              <span className="help">
                <Trans>2 to 10 letters and digits</Trans>
              </span>
            </label>
            <input id="np-key" name="key" className="input" required pattern="[A-Za-z][A-Za-z0-9]{1,9}" style={{ width: 140, textTransform: "uppercase" }} />
          </div>
          <div className="frow">
            <span className="fl">
              <Trans>Private</Trans>
              <span className="help">
                <Trans>Only people you add see it</Trans>
              </span>
            </span>
            <label className="check">
              <input type="checkbox" name="private" /> <Trans>Private project</Trans>
            </label>
          </div>
          <div className="frow">
            <span />
            <div style={{ display: "flex", gap: 8 }}>
              <button type="submit" className="btn btn-primary">
                <Trans>Create project</Trans>
              </button>
              <button type="button" className="btn" onClick={() => setAdding(false)}>
                <Trans>Cancel</Trans>
              </button>
            </div>
          </div>
        </form>
      )}
      <table className="tbl">
        <thead>
          <tr>
            <th>
              <Trans>Key</Trans>
            </th>
            <th>
              <Trans>Project</Trans>
            </th>
            <th>
              <Trans>Estimates</Trans>
            </th>
            <th />
          </tr>
        </thead>
        <tbody>
          {all.map((p) => (
            <tr key={p.id}>
              <td className="key">{p.key}</td>
              <td>
                <a href={href({ name: "settings", key: p.key })}>{p.name}</a>{" "}
                {p.private && (
                  <span className="badge">
                    <Lock className="ic" style={{ width: 12, height: 12 }} /> <Trans>Private</Trans>
                  </span>
                )}{" "}
                {p.archived && (
                  <span className="badge">
                    <Trans context="project">Archived</Trans>
                  </span>
                )}
              </td>
              <td className="muted">{t(schemes.find((s) => s.id === p.estimates)?.name ?? msg`Points`)}</td>
              <td style={{ textAlign: "right" }}>
                <a className="btn" href={href({ name: "settings", key: p.key })}>
                  <Trans>Settings</Trans>
                </a>
              </td>
            </tr>
          ))}
          {all.length === 0 && (
            <tr>
              <td colSpan={4} className="muted">
                <Trans>No projects yet.</Trans>
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </Sec>
  );
}

export function Statuses() {
  const { t } = useLingui();
  const { statuses, reload } = useCatalog();
  const [adding, setAdding] = useState(false);
  const [remap, setRemap] = useState<{ id: string; category: Category } | null>(null);
  const { error, run } = useAction();
  const save = (s: (typeof statuses)[number]) => run(async () => (await api.putStatus(s), await reload()));
  const pending = remap && statuses.find((s) => s.id === remap.id);
  const before = pending && t(categoryLabel[pending.category]);
  const after = remap && t(categoryLabel[remap.category]);
  return (
    <>
      <Sec
        title={t`Statuses`}
        text={t`All projects have the same statuses. What each counts as is what progress and reports go by, and several can count as the same. Boards choose their own columns.`}
        error={error}
        actions={
          <button type="button" className="btn btn-primary" onClick={() => setAdding(!adding)}>
            <Plus className="ic" />
            <Trans>New status</Trans>
          </button>
        }
      >
        {adding && (
          <form
            className="frow"
            onSubmit={async (e) => {
              e.preventDefault();
              const f = new FormData(e.currentTarget);
              const name = String(f.get("name")).trim();
              if (await save({ id: newStatusId(name, statuses), name, category: String(f.get("category")) as Category })) setAdding(false);
            }}
          >
            <input name="name" className="input" placeholder={t`Name, such as In review`} required aria-label={t`Status name`} autoFocus />
            <div style={{ display: "flex", gap: 8 }}>
              <CategorySelect name="category" />
              <button type="submit" className="btn btn-primary">
                <Trans>Add</Trans>
              </button>
            </div>
          </form>
        )}
        <table className="tbl">
          <thead>
            <tr>
              <th>
                <Trans>Status</Trans>
              </th>
              <th>
                <Trans>Counts as</Trans>
              </th>
              <th />
            </tr>
          </thead>
          <tbody>
            {statuses.map((s) => (
              <tr key={s.id}>
                <td>
                  <div className="tcell">
                    <span className={`st ${statusIcon(s.category)}`} aria-hidden="true" />
                    <input
                      className="input input-quiet"
                      defaultValue={s.name}
                      key={s.name}
                      aria-label={t`Name of ${s.name}`}
                      onBlur={(e) => e.target.value.trim() && e.target.value !== s.name && save({ ...s, name: e.target.value.trim() })}
                    />
                  </div>
                </td>
                <td>
                  <CategorySelect value={s.category} label={t`What ${s.name} counts as`} onChange={(category) => category !== s.category && setRemap({ id: s.id, category })} />
                </td>
                <td style={{ textAlign: "right" }}>
                  <button type="button" className="btn btn-ghost danger" onClick={() => run(async () => (await api.deleteStatus(s.id), await reload()))}>
                    <Trans>Delete</Trans>
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </Sec>
      {pending && remap && (
        <Sec title={t`Change what a status counts as`} text={t`“${pending.name}” changes from “${before}” to “${after}”`}>
          <div className="frow">
            <span className="fl">
              <Trans>Applies to</Trans>
            </span>
            <div>
              <Trans>All its tasks, from now on. Reports about the past stay as they are.</Trans>
            </div>
          </div>
          <div className="frow">
            <span />
            <div style={{ display: "flex", gap: 8 }}>
              <button type="button" className="btn btn-primary" onClick={async () => (await save({ ...pending, category: remap.category })) && setRemap(null)}>
                <Trans>Change</Trans>
              </button>
              <button type="button" className="btn" onClick={() => setRemap(null)}>
                <Trans>Cancel</Trans>
              </button>
            </div>
          </div>
        </Sec>
      )}
    </>
  );
}

function CategorySelect(props: { value?: Category; name?: string; label?: string; onChange?: (c: Category) => void }) {
  const { t } = useLingui();
  return (
    <select
      className="chip"
      name={props.name}
      value={props.value}
      aria-label={props.label ?? t`Counts as`}
      onChange={props.onChange && ((e) => props.onChange?.(e.target.value as Category))}
    >
      {(Object.keys(categoryLabel) as Category[]).map((c) => (
        <option key={c} value={c}>
          {t(categoryLabel[c])}
        </option>
      ))}
    </select>
  );
}

export function Sizes() {
  const { t } = useLingui();
  const { sizes, reload } = useCatalog();
  const { error, run } = useAction();
  return (
    <Sec
      title={t`Sizes`}
      text={t`What each size is worth in points, so that projects with sizes and projects with points can be added up. A change counts for every task of that size from now on.`}
      error={error}
    >
      <table className="tbl">
        <thead>
          <tr>
            <th>
              <Trans>Size</Trans>
            </th>
            <th>
              <Trans>Points</Trans>
            </th>
            <th />
          </tr>
        </thead>
        <tbody>
          {sizes.map((s) => (
            <tr key={s.id}>
              <td className="key">{s.id}</td>
              <td>
                <input
                  className="input"
                  style={{ width: 100 }}
                  type="number"
                  min={0}
                  step="any"
                  defaultValue={s.value}
                  key={`${s.id}-${s.value}`}
                  aria-label={t`${s.id} points`}
                  onBlur={(e) => Number(e.target.value) !== s.value && run(async () => (await api.putSize(s.id, Number(e.target.value)), await reload()))}
                />
              </td>
              <td style={{ textAlign: "right" }}>
                <button type="button" className="btn btn-ghost danger" onClick={() => run(async () => (await api.deleteSize(s.id), await reload()))}>
                  <Trans>Delete</Trans>
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <form
        className="frow"
        onSubmit={async (e) => {
          e.preventDefault();
          const form = e.currentTarget;
          const f = new FormData(form);
          if (await run(async () => (await api.putSize(String(f.get("id")).toUpperCase(), Number(f.get("value"))), await reload()))) form.reset();
        }}
      >
        <span className="fl">
          <Trans>Add a size</Trans>
        </span>
        <div style={{ display: "flex", gap: 8 }}>
          <input name="id" className="input" placeholder={"XXL"} required pattern="[A-Za-z0-9]{1,8}" style={{ width: 100 }} aria-label={t`Size`} />
          <input name="value" className="input" type="number" min={0} step="any" required placeholder={t`Points`} style={{ width: 100 }} aria-label={t`Points`} />
          <button type="submit" className="btn">
            <Trans>Add</Trans>
          </button>
        </div>
      </form>
    </Sec>
  );
}

export function Periods() {
  const { t } = useLingui();
  const [periods, setPeriods] = useState<Period[]>([]);
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setPeriods(await api.periods())), [run]);
  useEffect(() => {
    void load();
  }, [load]);
  const changed = () => (forgetPeriods(), void load());
  return (
    <Sec
      title={t`Planning periods`}
      text={t`Periods follow each other without gaps. Add one after the last or before the first. Only the first or the last can be deleted, when nothing is planned for it.`}
      error={error}
    >
      <table className="tbl">
        <thead>
          <tr>
            <th>
              <Trans>Name</Trans>
            </th>
            <th>
              <Trans>From</Trans>
            </th>
            <th>
              <Trans>To</Trans>
            </th>
            <th />
          </tr>
        </thead>
        <tbody>
          {periods.map((p, i) => (
            <tr key={p.id}>
              <td>
                <input
                  className="input input-quiet"
                  defaultValue={p.name}
                  aria-label={t`Name of ${p.name}`}
                  onBlur={(e) => e.target.value.trim() && e.target.value !== p.name && run(async () => (await api.renamePeriod(p.id, e.target.value.trim()), forgetPeriods()))}
                />
              </td>
              <td className="mono">{p.start}</td>
              <td className="mono">{p.end}</td>
              <td style={{ textAlign: "right" }}>
                {(i === 0 || i === periods.length - 1) && (
                  <button type="button" className="btn btn-ghost danger" onClick={() => run(async () => (await api.deletePeriod(p.id), changed()))}>
                    <Trans>Delete</Trans>
                  </button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="frow">
        <span className="fl">
          <Trans>Add a period</Trans>
        </span>
        <AddPeriod periods={periods} onAdded={changed} compact />
      </div>
    </Sec>
  );
}

const kinds: { id: FieldKind; name: MessageDescriptor }[] = [
  { id: "text", name: msg`Text` },
  { id: "number", name: msg({ message: "Number", context: "a kind of field" }) },
  { id: "select", name: msg`One of several` },
  { id: "multi_select", name: msg`Several` },
  { id: "date", name: msg`Date` },
  { id: "person", name: msg({ message: "Person", context: "a kind of field" }) },
  { id: "url", name: msg`Web address` },
];
const hasOptions = (k: FieldKind) => k === "select" || k === "multi_select";
const splitOptions = (s: string) =>
  s
    .split(/[,\n]/)
    .map((o) => o.trim())
    .filter(Boolean);

export function FieldGroups() {
  const { t } = useLingui();
  const [groups, setGroups] = useState<FieldGroup[] | null>(null);
  const [open, setOpen] = useState("");
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setGroups(await api.fieldGroups())), [run]);
  useEffect(() => {
    void load();
  }, [load]);
  const after = async () => (invalidateFields(), await load());
  return (
    <Sec title={t`Field groups`} text={t`Only those you choose see the fields of a restricted group. Everyone who sees a task sees its other fields.`} error={error}>
      <table className="tbl">
        <tbody>
          {groups?.map((g) => (
            <tr key={g.id}>
              <td>
                <b style={{ fontWeight: 600 }}>{g.name}</b>{" "}
                {g.restricted && (
                  <span className="badge">
                    <Lock className="ic" style={{ width: 12, height: 12 }} /> <Trans>Restricted</Trans>
                  </span>
                )}
                {open === g.id && <GroupAccess group={g} />}
              </td>
              <td style={{ textAlign: "right", whiteSpace: "nowrap", verticalAlign: "top" }}>
                <label className="check" style={{ display: "inline-flex" }}>
                  <input
                    type="checkbox"
                    checked={g.restricted}
                    onChange={() => run(async () => (await api.updateFieldGroup({ ...g, restricted: !g.restricted }), await after()))}
                  />{" "}
                  <Trans>Restricted</Trans>
                </label>{" "}
                {g.restricted && (
                  <button type="button" className="btn" onClick={() => setOpen(open === g.id ? "" : g.id)}>
                    {open === g.id ? t`Close` : t`Who sees it`}
                  </button>
                )}{" "}
                <button type="button" className="btn btn-ghost danger" onClick={() => run(async () => (await api.deleteFieldGroup(g.id), await after()))}>
                  <Trans>Delete</Trans>
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <form
        className="frow"
        onSubmit={async (e) => {
          e.preventDefault();
          const form = e.currentTarget;
          const d = new FormData(form);
          if (await run(async () => (await api.createFieldGroup(String(d.get("name")).trim(), d.get("restricted") === "on"), await after()))) form.reset();
        }}
      >
        <span className="fl">
          <Trans>Add a group</Trans>
        </span>
        <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
          <input name="name" className="input" placeholder={t`Such as Economy`} required aria-label={t`Group name`} />
          <label className="check">
            <input type="checkbox" name="restricted" defaultChecked /> <Trans>Restricted</Trans>
          </label>
          <button type="submit" className="btn">
            <Trans>Add</Trans>
          </button>
        </div>
      </form>
    </Sec>
  );
}

function GroupAccess({ group }: { group: FieldGroup }) {
  const { t } = useLingui();
  const [access, setAccess] = useState<Access[] | null>(null);
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setAccess(await api.fieldGroupAccess(group.id))), [group.id, run]);
  useEffect(() => {
    void load();
  }, [load]);
  const name = useNames((access ?? []).map((a) => a.subject.replace(/^user:/, "")));
  const set = (subject: string, role: string) => run(async () => (await api.setFieldGroupRole(group.id, subject, role), invalidateFields(), await load()));
  return (
    <div style={{ marginTop: 8 }}>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      <div className="chips" style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
        {access?.map((a) => (
          <span key={a.subject} className="chip">
            {a.subject.startsWith("user:") ? name(a.subject.slice(5)) : a.subject}
            <button type="button" className="tag-x" aria-label={t`Remove ${a.subject}`} onClick={() => set(a.subject, "")}>
              ×
            </button>
          </span>
        ))}
        {access?.length === 0 && (
          <span className="muted">
            <Trans>Only owners see these fields.</Trans>
          </span>
        )}
        <PersonPicker value="" label={t`Let someone see it`} onPick={(id) => id && set(`user:${id}`, "tracker-field-viewer")} />
      </div>
    </div>
  );
}

// Apps: install from a manifest, see each app's access and webhook, and
// the webhook's latest deliveries.
export function Apps() {
  const { t } = useLingui();
  const roleName = useRoleName();
  const { projects } = useCatalog();
  const [apps, setApps] = useState<App[] | null>(null);
  const [installing, setInstalling] = useState(false);
  const [shown, setShown] = useState<{ app: string; token?: string; secret?: string } | null>(null);
  const [confirm, setConfirm] = useState("");
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setApps(await api.apps())), [run]);
  useEffect(() => {
    void load();
  }, [load]);
  const name = useNames((apps ?? []).map((a) => a.installedBy));
  const projectNames = (ids?: string[] | null) => (ids?.length ? ids.map((id) => projects.find((p) => p.id === id)?.name ?? id).join(", ") : t`every project`);
  return (
    <>
      <Sec
        title={t`Installed apps`}
        text={t`An app has its own token, and can only do what its role allows in the projects you choose.`}
        error={error}
        actions={
          <button type="button" className="btn btn-primary" onClick={() => setInstalling(!installing)}>
            <Plus className="ic" />
            <Trans>Install an app</Trans>
          </button>
        }
      >
        {installing && (
          <Install
            onDone={async (got: InstalledApp) => {
              setInstalling(false);
              setShown({ app: got.app.id, token: got.token, secret: got.secret });
              await load();
            }}
          />
        )}
        {shown && <Secrets {...shown} onClose={() => setShown(null)} />}
        {apps?.length === 0 && !installing && (
          <p className="empty">
            <Trans>No apps yet.</Trans>
          </p>
        )}
        {apps?.map((a) => {
          const hook = a.webhook;
          const state = !hook
            ? null
            : hook.enabled
              ? hook.failingSince
                ? { text: t`Failing`, tone: "bad" }
                : { text: t`Active`, tone: "ok" }
              : hook.disabledReason === "failing"
                ? { text: t`Turned off, because it failed`, tone: "bad" }
                : { text: t`Paused`, tone: "" };
          return (
            <div key={a.id} className="frow" style={{ gridTemplateColumns: "minmax(0, 1fr) auto", alignItems: "start" }}>
              <div>
                <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                  <span className="proj" style={{ width: 24, height: 24, fontSize: 11 }} aria-hidden="true">
                    {a.name.slice(0, 2).toUpperCase()}
                  </span>
                  <b>{a.name}</b>
                  <span className="mono muted">app:{a.id}</span>
                  {state && <span className={`badge ${state.tone}`}>{state.text}</span>}
                </div>
                <div className="muted" style={{ fontSize: 12.5, marginTop: 6 }}>
                  <Installed at={a.installed} by={name(a.installedBy)} />
                  {a.description ? ` · ${a.description}` : ""}
                </div>
                <div className="perm">
                  <Check className="ic" />
                  {roleName(a.role)}: {projectNames(a.projects)}
                </div>
                {hook && (
                  <>
                    <div className="perm">
                      <Check className="ic" />
                      <Trans>Gets events</Trans> <span className="mono">{a.events?.join(", ")}</span>
                    </div>
                    <div className="mono muted" style={{ marginLeft: 22, fontSize: 12 }}>
                      {a.webhookUrl}
                    </div>
                  </>
                )}
              </div>
              <div style={{ display: "flex", gap: 8, flexWrap: "wrap", justifyContent: "flex-end" }}>
                {hook && !hook.enabled && (
                  <button type="button" className="btn" onClick={() => run(async () => (await api.enableAppWebhook(a.id), await load()))}>
                    <Trans>Turn webhook on</Trans>
                  </button>
                )}
                <button type="button" className="btn" onClick={() => run(async () => setShown({ app: a.id, token: await api.rotateAppToken(a.id) }))}>
                  <Trans>New token</Trans>
                </button>
                {hook && (
                  <button type="button" className="btn" onClick={() => run(async () => setShown({ app: a.id, secret: await api.rotateAppSecret(a.id) }))}>
                    <Trans>New secret</Trans>
                  </button>
                )}
                {confirm === a.id ? (
                  <>
                    <button type="button" className="btn danger-solid" onClick={() => run(async () => (await api.uninstallApp(a.id), setConfirm(""), await load()))}>
                      <Trans>Uninstall {a.name}</Trans>
                    </button>
                    <button type="button" className="btn" onClick={() => setConfirm("")}>
                      <Trans>Keep</Trans>
                    </button>
                  </>
                ) : (
                  <button type="button" className="btn danger" onClick={() => setConfirm(a.id)}>
                    <Trans>Uninstall</Trans>
                  </button>
                )}
              </div>
            </div>
          );
        })}
      </Sec>
      {apps
        ?.filter((a) => a.webhook)
        .map((a) => (
          <Deliveries key={a.id} app={a} />
        ))}
    </>
  );
}

function Installed({ at, by }: { at: string; by: string }) {
  const f = useFormat();
  const day = f.shortDate(at);
  return (
    <Trans>
      Installed {day} by {by}
    </Trans>
  );
}

function Install({ onDone }: { onDone: (got: InstalledApp) => void }) {
  const { t } = useLingui();
  const { projects } = useCatalog();
  const [events, setEvents] = useState<string[]>([]);
  const [picked, setPicked] = useState<string[]>([]);
  const [on, setOn] = useState<string[]>([]);
  const { error, run } = useAction();
  useEffect(() => {
    void api.appEvents().then(setEvents, () => undefined);
  }, []);
  return (
    <form
      onSubmit={async (e) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        const url = String(f.get("webhookUrl")).trim();
        await run(async () =>
          onDone(
            await api.installApp({
              id: String(f.get("id")).trim(),
              name: String(f.get("name")).trim(),
              description: String(f.get("description")).trim() || undefined,
              role: String(f.get("role")),
              projects: picked.length ? picked : undefined,
              webhookUrl: url || undefined,
              events: url ? on : undefined,
            }),
          ),
        );
      }}
    >
      <div className="frow">
        <label htmlFor="app-name">
          <Trans>Name</Trans>
        </label>
        <input id="app-name" name="name" className="input" required autoFocus placeholder={"GitHub"} />
      </div>
      <div className="frow">
        <label htmlFor="app-id">
          <Trans>Id</Trans>
          <span className="help">
            <Trans>Lowercase letters, digits and hyphens</Trans>
          </span>
        </label>
        <input id="app-id" name="id" className="input mono" required pattern="[a-z][a-z0-9\-]{1,31}" placeholder={"github"} style={{ width: 220 }} />
      </div>
      <div className="frow">
        <label htmlFor="app-desc">
          <Trans>Description</Trans>
        </label>
        <input id="app-desc" name="description" className="input" placeholder={t`Links pull requests to tasks`} />
      </div>
      <div className="frow">
        <label htmlFor="app-role">
          <Trans>Role</Trans>
          <span className="help">
            <Trans>What it may do</Trans>
          </span>
        </label>
        <select id="app-role" name="role" className="chip" defaultValue="tracker-viewer" style={{ width: "fit-content" }}>
          {roles.map((r) => (
            <option key={r.id} value={r.id}>
              {t(r.name)}
            </option>
          ))}
        </select>
      </div>
      <div className="frow">
        <span className="fl">
          <Trans>Projects</Trans>
          <span className="help">
            <Trans>None picked: every project, private ones too</Trans>
          </span>
        </span>
        <div style={{ display: "flex", gap: 12, flexWrap: "wrap" }}>
          {projects.map((p) => (
            <label key={p.id} className="check">
              <input type="checkbox" checked={picked.includes(p.id)} onChange={(e) => setPicked(e.target.checked ? [...picked, p.id] : picked.filter((x) => x !== p.id))} />
              {p.name}
            </label>
          ))}
        </div>
      </div>
      <div className="frow">
        <label htmlFor="app-hook">
          <Trans>Webhook URL</Trans>
          <span className="help">
            <Trans>Can be left empty. Signed with the app's secret</Trans>
          </span>
        </label>
        <input id="app-hook" name="webhookUrl" className="input mono" type="url" placeholder={"https://example.com/hooks/tracker"} />
      </div>
      <div className="frow">
        <span className="fl">
          <Trans>Events</Trans>
        </span>
        <div style={{ display: "flex", gap: 12, flexWrap: "wrap" }}>
          {events.map((ev) => (
            <label key={ev} className="check mono">
              <input type="checkbox" checked={on.includes(ev)} onChange={(e) => setOn(e.target.checked ? [...on, ev] : on.filter((x) => x !== ev))} />
              {ev}
            </label>
          ))}
        </div>
      </div>
      {error && (
        <p role="alert" className="form-error" style={{ margin: "0 16px 12px" }}>
          {error}
        </p>
      )}
      <div className="frow">
        <span />
        <div>
          <button type="submit" className="btn btn-primary">
            <Trans>Install</Trans>
          </button>
        </div>
      </div>
    </form>
  );
}

// Secrets shows a new token or secret once, with a copy button.
function Secrets({ app, token, secret, onClose }: { app: string; token?: string; secret?: string; onClose: () => void }) {
  const { t } = useLingui();
  return (
    <div className="frow callout" role="status">
      <span className="fl">
        <Trans>Copy now</Trans>
        <span className="help">
          <Trans>Shown only once for app:{app}</Trans>
        </span>
      </span>
      <div style={{ display: "grid", gap: 8 }}>
        {token && <SecretRow label={t`API token`} value={token} />}
        {secret && <SecretRow label={t`Webhook secret`} value={secret} />}
        <div>
          <button type="button" className="btn" onClick={onClose}>
            <Trans>Done</Trans>
          </button>
        </div>
      </div>
    </div>
  );
}

function SecretRow({ label, value }: { label: string; value: string }) {
  const { t } = useLingui();
  const [copied, setCopied] = useState(false);
  return (
    <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
      <span className="muted" style={{ width: 120, flex: "none" }}>
        {label}
      </span>
      <input className="input mono" readOnly value={value} aria-label={label} onFocus={(e) => e.target.select()} />
      <button type="button" className="btn btn-icon" aria-label={t`Copy ${label}`} onClick={() => void navigator.clipboard.writeText(value).then(() => setCopied(true))}>
        {copied ? <Check className="ic" /> : <Copy className="ic" />}
      </button>
    </div>
  );
}

function Deliveries({ app }: { app: App }) {
  const { t } = useLingui();
  const f = useFormat();
  const [list, setList] = useState<Attempt[] | null>(null);
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setList(await api.appAttempts(app.id))), [app.id, run]);
  useEffect(() => {
    void load();
  }, [load]);
  return (
    <Sec
      title={t`Webhook: ${app.name}`}
      text={`${app.webhookUrl} · ${app.events?.join(", ")}`}
      error={error}
      actions={
        <button type="button" className="btn" onClick={() => void load()}>
          <Trans>Refresh</Trans>
        </button>
      }
    >
      <div style={{ overflowX: "auto" }}>
        <table className="tbl">
          <thead>
            <tr>
              <th>
                <Trans>Time</Trans>
              </th>
              <th>
                <Trans>Event</Trans>
              </th>
              <th>
                <Trans>Response</Trans>
              </th>
              <th className="num">
                <Trans>Took</Trans>
              </th>
              <th>
                <Trans context="a delivery">Note</Trans>
              </th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list?.map((a) => (
              <tr key={`${a.deliveryId}-${a.attempt}`}>
                <td className="mono">{f.time(a.at)}</td>
                <td className="mono">{a.event}</td>
                <td>
                  <span className={`badge ${a.status === "succeeded" ? "ok" : "bad"}`}>{a.responseCode || a.status}</span>
                </td>
                <td className="num">{a.latencyMs < 1000 ? `${a.latencyMs} ms` : `${Math.round(a.latencyMs / 100) / 10} s`}</td>
                <td className="muted">{a.error || (a.attempt > 1 ? t`Attempt ${a.attempt}` : "")}</td>
                <td style={{ textAlign: "right" }}>
                  <button type="button" className="btn" onClick={() => run(async () => (await api.redeliverApp(app.id, a.deliveryId), await load()))}>
                    <Trans>Redeliver</Trans>
                  </button>
                </td>
              </tr>
            ))}
            {list?.length === 0 && (
              <tr>
                <td colSpan={6} className="muted">
                  <Trans>Nothing sent yet.</Trans>
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </Sec>
  );
}

// Project settings, for the project's leads.

const schemes: { id: EstimateScheme; name: MessageDescriptor; text: MessageDescriptor }[] = [
  { id: "points", name: msg`Points`, text: msg`A number per task` },
  { id: "sizes", name: msg`Sizes`, text: msg`XS to XL, each worth a number of points` },
  { id: "none", name: msg`No estimates`, text: msg`Progress counts the tasks` },
];

const projectItems: NavItem[] = [
  { id: "general", name: msg`General` },
  { id: "estimates", name: msg`Estimates` },
  { id: "fields", name: msg`Fields` },
  { id: "members", name: msg`Access` },
  { id: "worklogs", name: msg`Logged time` },
];

export function ProjectSettings({ params }: { params: Record<string, string> }) {
  const { t } = useLingui();
  const { section } = params;
  const projectKey = params.key.toUpperCase();
  const { projects } = useCatalog();
  const [all, setAll] = useState<Project[] | null>(null);
  useEffect(() => {
    void api.projects(true).then(setAll, () => setAll([]));
  }, [projects]);
  const p = (all ?? projects).find((x) => x.key === projectKey);
  const current = projectItems.find((x) => x.id === section)?.id ?? "general";
  useCrumb(p?.name ?? projectKey, t`Projects`, "settings/projects");
  if (!p)
    return all ? (
      <p className="empty">
        <Trans>No project {projectKey}.</Trans>
      </p>
    ) : null;
  return (
    <>
      <div className="page-head">
        <div>
          <h1>{p.name}</h1>
          <p className="sub">{[p.key, p.private && t`private`, p.archived && t`archived`].filter(Boolean).join(" · ")}</p>
        </div>
      </div>
      <div className="set">
        <SettingsNav items={projectItems} current={current} link={(id) => href({ name: "settings", key: p.key, section: id })} />
        <div className="set-body">
          {current === "general" && <General project={p} />}
          {current === "estimates" && <Estimates project={p} />}
          {current === "fields" && <ProjectFields project={p} />}
          {current === "members" && <ProjectAccess project={p} />}
          {current === "worklogs" && <Worklogs project={p} />}
        </div>
      </div>
    </>
  );
}

function General({ project }: { project: Project }) {
  const { t } = useLingui();
  const { reload } = useCatalog();
  const { error, run } = useAction();
  const [key, setKey] = useState(project.key);
  const [name, setName] = useState(project.name);
  return (
    <Sec title={t`General`} text={t`The key starts the key of every task. If you change it, the old keys still lead to the tasks.`} error={error}>
      <form
        className="frow"
        onSubmit={async (e) => {
          e.preventDefault();
          if (await run(() => api.renameProject(project.id, name))) await reload();
        }}
      >
        <label htmlFor="pn">
          <Trans>Name</Trans>
        </label>
        <div style={{ display: "flex", gap: 8 }}>
          <input id="pn" className="input" value={name} onChange={(e) => setName(e.target.value)} maxLength={100} required style={{ width: 280 }} />
          {name.trim() !== project.name && (
            <button type="submit" className="btn btn-primary">
              <Trans>Save</Trans>
            </button>
          )}
        </div>
      </form>
      <form
        className="frow"
        onSubmit={async (e) => {
          e.preventDefault();
          if (await run(() => api.renameProjectKey(project.id, key))) {
            await reload();
            go(href({ name: "settings", key: key.toUpperCase(), section: "general" }));
          }
        }}
      >
        <label htmlFor="pk">
          <Trans>Key</Trans>
          <span className="help">
            <Trans>2 to 10 letters and digits</Trans>
          </span>
        </label>
        <div style={{ display: "flex", gap: 8 }}>
          <input id="pk" className="input" value={key} onChange={(e) => setKey(e.target.value.toUpperCase())} pattern="[A-Za-z][A-Za-z0-9]{1,9}" required style={{ width: 140 }} />
          {key !== project.key && (
            <button type="submit" className="btn btn-primary">
              <Trans>Change key</Trans>
            </button>
          )}
        </div>
      </form>
      <div className="frow">
        <span className="fl">
          <Trans>Archive</Trans>
          <span className="help">
            <Trans>Hides the project and its tasks from lists</Trans>
          </span>
        </span>
        <div>
          <button type="button" className="btn" onClick={() => run(async () => (await api.archiveProject(project.id, !project.archived), await reload()))}>
            {project.archived ? t`Restore project` : t`Archive project`}
          </button>
        </div>
      </div>
    </Sec>
  );
}

function Estimates({ project }: { project: Project }) {
  const { t } = useLingui();
  const { reload } = useCatalog();
  const { error, run } = useAction();
  return (
    <Sec title={t`Estimates`} text={t`How tasks here are estimated. A task that moves to a project with another way loses its estimate.`} error={error}>
      {schemes.map((s) => (
        <label key={s.id} className="frow" style={{ cursor: "pointer" }}>
          <span className="fl">
            {t(s.name)}
            <span className="help">{t(s.text)}</span>
          </span>
          <input
            type="radio"
            name="scheme"
            checked={project.estimates === s.id}
            onChange={() => run(async () => (await api.setEstimates(project.id, s.id), await reload()))}
            style={{ justifySelf: "start" }}
          />
        </label>
      ))}
    </Sec>
  );
}

function Worklogs({ project }: { project: Project }) {
  const { t } = useLingui();
  const { reload } = useCatalog();
  const { error, run } = useAction();
  return (
    <Sec
      title={t`Logged time`}
      text={t`Time per person, epic and day. Everyone logs their own in My week, and those who lead the project see all of it in the reports.`}
      error={error}
    >
      <div className="frow">
        <span className="fl">
          <Trans>Time logging</Trans>
        </span>
        <label className="check">
          <input type="checkbox" checked={project.worklogs} onChange={(e) => run(async () => (await api.setWorklogs(project.id, e.target.checked), await reload()))} />
          <Trans>Log time in {project.name}</Trans>
        </label>
      </div>
    </Sec>
  );
}

// ProjectAccess shows and changes who has which role on a project. Public
// projects give "everyone" the member role; removing it makes them private.
function ProjectAccess({ project }: { project: Project }) {
  const { t } = useLingui();
  const [access, setAccess] = useState<Access[] | null>(null);
  const [role, setRole] = useState("tracker-member");
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setAccess(await api.access(project.id))), [project.id, run]);
  useEffect(() => {
    void load();
  }, [load]);
  // People by id, apps by their subject ("app:ci").
  const name = useNames((access ?? []).filter((a) => /^(user|app):/.test(a.subject)).map((a) => a.subject.replace(/^user:/, "")));
  const set = (subject: string, r: string) => run(async () => (await api.setRole(project.id, subject, r), await load()));
  const who = (s: string) => (s === "group:everyone" ? t`Everyone in the company` : s.startsWith("user:") ? name(s.slice(5)) : s.startsWith("app:") ? `${name(s)} (app)` : s);
  const isPublic = access?.some((a) => a.subject === "group:everyone");
  return (
    <Sec
      title={t`Access`}
      text={t`Who can see the tasks, work with them, or lead the project and change these settings. Everyone in the company can work in a public project.`}
      error={error}
    >
      <table className="tbl">
        <tbody>
          {access?.map((a) => (
            <tr key={a.subject + a.role}>
              <td>{who(a.subject)}</td>
              <td>
                <select className="chip" value={a.role} onChange={(e) => set(a.subject, e.target.value)} aria-label={t`Role of ${who(a.subject)}`}>
                  {roles.map((r) => (
                    <option key={r.id} value={r.id}>
                      {t(r.name)}
                    </option>
                  ))}
                  {!roles.some((r) => r.id === a.role) && <option value={a.role}>{a.role}</option>}
                </select>
              </td>
              <td style={{ textAlign: "right" }}>
                <button type="button" className="btn btn-ghost danger" onClick={() => set(a.subject, "")}>
                  <Trans>Remove</Trans>
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="frow">
        <span className="fl">
          <Trans>Add someone</Trans>
        </span>
        <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
          <select className="chip" value={role} onChange={(e) => setRole(e.target.value)} aria-label={t`Role to give`}>
            {roles.map((r) => (
              <option key={r.id} value={r.id}>
                {t(r.name)}
              </option>
            ))}
          </select>
          <PersonPicker value="" label={t`Pick a person`} onPick={(id) => id && set(`user:${id}`, role)} />
          {!isPublic && (
            <button type="button" className="btn" onClick={() => set("group:everyone", "tracker-member")}>
              <Trans>Make public</Trans>
            </button>
          )}
        </div>
      </div>
    </Sec>
  );
}

function ProjectFields({ project }: { project: Project }) {
  const { t } = useLingui();
  const { types } = useCatalog();
  const [fields, setFields] = useState<Field[] | null>(null);
  const [groups, setGroups] = useState<FieldGroup[]>([]);
  const [adding, setAdding] = useState(false);
  const [kind, setKind] = useState<FieldKind>("text");
  const [only, setOnly] = useState<string[]>([]);
  const { error, run } = useAction();
  const load = useCallback(
    () =>
      run(async () => {
        const [fs, gs] = await Promise.all([api.fields(project.id), api.fieldGroups()]);
        setFields(fs);
        setGroups(gs);
      }),
    [project.id, run],
  );
  useEffect(() => {
    void load();
  }, [load]);
  const after = async () => (invalidateFields(), await load());
  const group = (id?: string) => groups.find((g) => g.id === id);
  const typeNames = (ids?: string[] | null) => (ids?.length ? ids.map((id) => types.find((x) => x.id === id)?.name ?? id).join(", ") : t`All`);
  return (
    <Sec
      title={t`Custom fields`}
      text={t`Fields belong to this project and can be limited to some types of tasks. Fields in a restricted group are only seen by those who may see the group.`}
      error={error}
      actions={
        <button type="button" className="btn btn-primary" onClick={() => setAdding(!adding)}>
          <Plus className="ic" />
          <Trans>New field</Trans>
        </button>
      }
    >
      <div style={{ overflowX: "auto" }}>
        <table className="tbl">
          <thead>
            <tr>
              <th>
                <Trans>Name</Trans>
              </th>
              <th>
                <Trans>Kind</Trans>
              </th>
              <th>
                <Trans>Types</Trans>
              </th>
              <th>
                <Trans>Group</Trans>
              </th>
              <th>
                <Trans>Options</Trans>
              </th>
              <th />
            </tr>
          </thead>
          <tbody>
            {fields?.map((f) => (
              <tr key={f.id}>
                <td>
                  <input
                    className="input input-quiet"
                    style={{ fontWeight: 600 }}
                    defaultValue={f.name}
                    aria-label={t`Field name`}
                    onBlur={(e) => e.target.value.trim() !== f.name && run(async () => (await api.updateField({ ...f, name: e.target.value.trim() }), await after()))}
                  />
                </td>
                <td>{t(kinds.find((k) => k.id === f.kind)?.name ?? msg`Text`)}</td>
                <td>{typeNames(f.typeIds)}</td>
                <td>
                  {group(f.groupId) ? (
                    <span className="badge">
                      {group(f.groupId)?.restricted && <Lock className="ic" style={{ width: 12, height: 12 }} />} {group(f.groupId)?.name}
                    </span>
                  ) : (
                    <span className="muted">
                      <Trans>None</Trans>
                    </span>
                  )}
                </td>
                <td>
                  {hasOptions(f.kind) && (
                    <input
                      className="input input-quiet"
                      defaultValue={(f.options ?? []).join(", ")}
                      aria-label={t`Options of ${f.name}`}
                      title={t`Options, separated by commas`}
                      onBlur={(e) =>
                        e.target.value !== (f.options ?? []).join(", ") && run(async () => (await api.updateField({ ...f, options: splitOptions(e.target.value) }), await after()))
                      }
                    />
                  )}
                </td>
                <td style={{ textAlign: "right" }}>
                  <button type="button" className="btn btn-ghost danger" onClick={() => run(async () => (await api.archiveField(f.id), await after()))}>
                    <Trans>Archive</Trans>
                  </button>
                </td>
              </tr>
            ))}
            {fields?.length === 0 && (
              <tr>
                <td colSpan={6} className="muted">
                  <Trans>No custom fields.</Trans>
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      {adding && (
        <form
          style={{ borderTop: "1px solid var(--line)" }}
          onSubmit={async (e) => {
            e.preventDefault();
            const d = new FormData(e.currentTarget);
            const ok = await run(async () => {
              await api.createField(project.id, {
                id: "",
                projectId: project.id,
                name: String(d.get("name")).trim(),
                kind,
                groupId: String(d.get("group")),
                options: hasOptions(kind) ? splitOptions(String(d.get("options") ?? "")) : undefined,
                typeIds: only.length ? only : undefined,
              });
              await after();
            });
            if (ok) (setAdding(false), setOnly([]));
          }}
        >
          <div className="frow">
            <label htmlFor="fn">
              <Trans>Name</Trans>
            </label>
            <input id="fn" name="name" className="input" required autoFocus />
          </div>
          <div className="frow">
            <span className="fl">
              <Trans>Kind</Trans>
            </span>
            <div className="seg" role="group" aria-label={t`Kind`}>
              {kinds.map((k) => (
                <button key={k.id} type="button" className={kind === k.id ? "on" : ""} aria-pressed={kind === k.id} onClick={() => setKind(k.id)}>
                  {t(k.name)}
                </button>
              ))}
            </div>
          </div>
          {hasOptions(kind) && (
            <div className="frow">
              <label htmlFor="fo">
                <Trans>Options</Trans>
                <span className="help">
                  <Trans>One per line</Trans>
                </span>
              </label>
              <textarea id="fo" name="options" className="input" rows={4} required style={{ height: "auto", padding: 8 }} />
            </div>
          )}
          <div className="frow">
            <span className="fl">
              <Trans>Types</Trans>
              <span className="help">
                <Trans>None picked: every type</Trans>
              </span>
            </span>
            <div style={{ display: "flex", gap: 12, flexWrap: "wrap" }}>
              {types.map((it) => (
                <label key={it.id} className="check">
                  <input type="checkbox" checked={only.includes(it.id)} onChange={(e) => setOnly(e.target.checked ? [...only, it.id] : only.filter((x) => x !== it.id))} />
                  {it.name}
                </label>
              ))}
            </div>
          </div>
          <div className="frow">
            <label htmlFor="fg">
              <Trans>Group</Trans>
              <span className="help">
                <Trans>Restricted groups hide the field</Trans>
              </span>
            </label>
            <select id="fg" name="group" className="chip" style={{ width: "fit-content" }}>
              <option value="">
                <Trans>None (everyone)</Trans>
              </option>
              {groups.map((g) => (
                <option key={g.id} value={g.id}>
                  {g.name}
                  {g.restricted ? ` (${t`restricted`})` : ""}
                </option>
              ))}
            </select>
          </div>
          <div className="frow">
            <span />
            <div style={{ display: "flex", gap: 8 }}>
              <button type="submit" className="btn btn-primary">
                <Trans>Create field</Trans>
              </button>
              <button type="button" className="btn" onClick={() => setAdding(false)}>
                <Trans>Cancel</Trans>
              </button>
            </div>
          </div>
        </form>
      )}
    </Sec>
  );
}
