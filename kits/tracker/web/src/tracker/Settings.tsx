import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { Check, Copy, Lock, Plus } from "lucide-react";
import {
  api,
  categoryLabel,
  type Access,
  type App,
  type Attempt,
  type Category,
  type EstimateScheme,
  type Field,
  type FieldGroup,
  type FieldKind,
  type InstalledApp,
  type Member,
  type Period,
  type Project,
} from "./api";
import { useAction } from "./action";
import { useCatalog } from "./catalog";
import { invalidateFields } from "./fields";
import { go, href } from "./nav";
import { useNames } from "./people";
import { State } from "./bits";
import { PersonPicker } from "./PersonPicker";
import { AddPeriod, forgetPeriods } from "./Planning";
import { statusIcon } from "./Status";

// Settings: the tenant's (Admin) and a project's, as a list of sections on
// the left and one section at a time on the right (see the mocks).

export type NavItem = { id: string; name: string; group?: string };

export function SettingsNav({ items, current, link }: { items: NavItem[]; current: string; link: (id: string) => string }) {
  return (
    <nav className="rep-nav" aria-label="Settings">
      {items.map((it, i) => (
        <span key={it.id} style={{ display: "contents" }}>
          {it.group && it.group !== items[i - 1]?.group && <div className="label">{it.group}</div>}
          <a
            href={link(it.id)}
            className={current === it.id ? "on" : undefined}
            aria-current={current === it.id ? "page" : undefined}
            onClick={(e) => (e.preventDefault(), go(link(it.id)))}
          >
            {it.name}
          </a>
        </span>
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
  { id: "tracker-viewer", name: "Viewer" },
  { id: "tracker-member", name: "Member" },
  { id: "tracker-lead", name: "Lead" },
];
const roleName = (id: string) => roles.find((r) => r.id === id)?.name ?? id;

const adminItems = (admin: boolean): NavItem[] =>
  [
    { id: "members", name: "Members", group: "People", admin: true },
    { id: "projects", name: "Projects", group: "Work", admin: false },
    { id: "statuses", name: "Statuses", group: "Work", admin: true },
    { id: "sizes", name: "Sizes", group: "Work", admin: true },
    { id: "field-groups", name: "Field groups", group: "Work", admin: true },
    { id: "periods", name: "Periods", group: "Work", admin: true },
    { id: "apps", name: "Apps & webhooks", group: "Integrations", admin: true },
  ].filter((x) => admin || !x.admin);

export const adminSectionName = (id?: string) => adminItems(true).find((x) => x.id === id)?.name;

// Admin is the tenant's settings: everything for admins, the project list
// for those who may create projects.
export function Admin({ section }: { section?: string }) {
  const { me } = useCatalog();
  const items = adminItems(me.admin);
  const current = items.find((x) => x.id === section)?.id ?? items[0].id;
  if ((section && !items.some((x) => x.id === section) && adminItems(true).some((x) => x.id === section)) || (!me.admin && !me.canCreateProjects))
    return (
      <State
        icon={<Lock className="ic" />}
        title="Only admins can open this"
        actions={
          <a className="btn btn-primary" href={href({ name: "home" })}>
            Go home
          </a>
        }
      >
        Admin settings change things for everyone in the tenant.
      </State>
    );
  return (
    <>
      <div className="page-head">
        <div>
          <h1>Admin</h1>
          <p className="sub">Tenant settings{me.admin ? "" : ": your projects"}</p>
        </div>
      </div>
      <div className="set">
        <SettingsNav items={items} current={current} link={(id) => href({ name: "admin", section: id })} />
        <div className="set-body">
          {current === "members" && <Members />}
          {current === "projects" && <Projects />}
          {current === "statuses" && <Statuses />}
          {current === "sizes" && <Sizes />}
          {current === "field-groups" && <FieldGroups />}
          {current === "periods" && <Periods />}
          {current === "apps" && <Apps />}
        </div>
      </div>
    </>
  );
}

function Members() {
  const [members, setMembers] = useState<Member[]>([]);
  const [adding, setAdding] = useState(false);
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setMembers(await api.members())), [run]);
  useEffect(() => {
    void load();
  }, [load]);
  return (
    <Sec
      title="Members"
      text="Members see every public project. Removing someone also removes their roles."
      error={error}
      actions={
        <button type="button" className="btn btn-primary" onClick={() => setAdding(!adding)}>
          <Plus className="ic" />
          Add member
        </button>
      }
    >
      {adding && (
        <div className="frow">
          <span className="fl">Person</span>
          <PersonPicker value="" label="Add member" onPick={(id) => id && run(async () => (await api.addMember(id), setAdding(false), await load()))} />
        </div>
      )}
      <table className="tbl">
        <tbody>
          {members.map((m) => (
            <tr key={m.id}>
              <td>
                <b style={{ fontWeight: 600 }}>{m.name || m.id}</b> <span className="muted">{m.id}</span>
              </td>
              <td style={{ textAlign: "right" }}>
                <button type="button" className="btn btn-ghost danger" onClick={() => run(async () => (await api.removeMember(m.id), await load()))}>
                  Remove
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </Sec>
  );
}

function Projects() {
  const { me, reload } = useCatalog();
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
      go(href({ name: "settings", key }));
    }
  }
  return (
    <Sec
      title="Projects"
      text="Every task lives in a project; its key starts the task keys (BE-42). Open a project to change its estimates, fields, access and worklogs."
      error={error}
      actions={
        me.canCreateProjects && (
          <button type="button" className="btn btn-primary" onClick={() => setAdding(!adding)}>
            <Plus className="ic" />
            New project
          </button>
        )
      }
    >
      {adding && (
        <form onSubmit={create}>
          <div className="frow">
            <label htmlFor="np-name">Name</label>
            <input id="np-name" name="name" className="input" required autoFocus />
          </div>
          <div className="frow">
            <label htmlFor="np-key">
              Key<span className="help">2-10 letters and digits, reserved for good</span>
            </label>
            <input id="np-key" name="key" className="input" required pattern="[A-Za-z][A-Za-z0-9]{1,9}" style={{ width: 140, textTransform: "uppercase" }} />
          </div>
          <div className="frow">
            <span className="fl">
              Private<span className="help">Only people you add see it</span>
            </span>
            <label className="check">
              <input type="checkbox" name="private" /> Private project
            </label>
          </div>
          <div className="frow">
            <span />
            <div style={{ display: "flex", gap: 8 }}>
              <button type="submit" className="btn btn-primary">
                Create project
              </button>
              <button type="button" className="btn" onClick={() => setAdding(false)}>
                Cancel
              </button>
            </div>
          </div>
        </form>
      )}
      <table className="tbl">
        <thead>
          <tr>
            <th>Key</th>
            <th>Project</th>
            <th>Estimates</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {all.map((p) => (
            <tr key={p.id}>
              <td className="key">{p.key}</td>
              <td>
                <a href={href({ name: "settings", key: p.key })} onClick={(e) => (e.preventDefault(), go(href({ name: "settings", key: p.key })))}>
                  {p.name}
                </a>{" "}
                {p.private && (
                  <span className="badge">
                    <Lock className="ic" style={{ width: 12, height: 12 }} /> Private
                  </span>
                )}{" "}
                {p.archived && <span className="badge">Archived</span>}
              </td>
              <td className="muted">{schemes.find((s) => s.id === p.estimates)?.name}</td>
              <td style={{ textAlign: "right" }}>
                <a
                  className="btn"
                  href={href({ name: "settings", key: p.key })}
                  onClick={(e) => (e.preventDefault(), go(href({ name: "settings", key: p.key })))}
                >
                  Settings
                </a>
              </td>
            </tr>
          ))}
          {all.length === 0 && (
            <tr>
              <td colSpan={4} className="muted">
                No projects yet.
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </Sec>
  );
}

function Statuses() {
  const { statuses, reload } = useCatalog();
  const [adding, setAdding] = useState(false);
  const [remap, setRemap] = useState<{ id: string; category: Category } | null>(null);
  const { error, run } = useAction();
  const save = (s: (typeof statuses)[number]) => run(async () => (await api.putStatus(s), await reload()));
  const pending = remap && statuses.find((s) => s.id === remap.id);
  return (
    <>
      <Sec
        title="Statuses"
        text="Statuses are shared by every project. Each one sits in a category; progress and reports read categories, boards choose their own columns."
        error={error}
        actions={
          <button type="button" className="btn btn-primary" onClick={() => setAdding(!adding)}>
            <Plus className="ic" />
            New status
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
              const id = name
                .toLowerCase()
                .replace(/[^a-z0-9]+/g, "-")
                .replace(/^-|-$/g, "");
              if (await save({ id, name, category: String(f.get("category")) as Category })) setAdding(false);
            }}
          >
            <input name="name" className="input" placeholder="Name, e.g. In review" required aria-label="Status name" autoFocus />
            <div style={{ display: "flex", gap: 8 }}>
              <CategorySelect name="category" />
              <button type="submit" className="btn btn-primary">
                Add
              </button>
            </div>
          </form>
        )}
        <table className="tbl">
          <thead>
            <tr>
              <th>Status</th>
              <th>Category</th>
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
                      aria-label={`Name of ${s.name}`}
                      onBlur={(e) => e.target.value.trim() && e.target.value !== s.name && save({ ...s, name: e.target.value.trim() })}
                    />
                  </div>
                </td>
                <td>
                  <CategorySelect
                    value={s.category}
                    label={`Category of ${s.name}`}
                    onChange={(category) => category !== s.category && setRemap({ id: s.id, category })}
                  />
                </td>
                <td style={{ textAlign: "right" }}>
                  <button type="button" className="btn btn-ghost danger" onClick={() => run(async () => (await api.deleteStatus(s.id), await reload()))}>
                    Delete
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </Sec>
      {pending && remap && (
        <Sec title="Change a category" text={`"${pending.name}" from ${categoryLabel[pending.category]} to ${categoryLabel[remap.category]}`}>
          <div className="frow">
            <span className="fl">Applies to</span>
            <div>Its tasks, from now on. History is not rewritten, so past reports keep the old category.</div>
          </div>
          <div className="frow">
            <span />
            <div style={{ display: "flex", gap: 8 }}>
              <button type="button" className="btn btn-primary" onClick={async () => (await save({ ...pending, category: remap.category })) && setRemap(null)}>
                Change category
              </button>
              <button type="button" className="btn" onClick={() => setRemap(null)}>
                Cancel
              </button>
            </div>
          </div>
        </Sec>
      )}
    </>
  );
}

function CategorySelect(props: { value?: Category; name?: string; label?: string; onChange?: (c: Category) => void }) {
  return (
    <select
      className="chip"
      name={props.name}
      value={props.value}
      aria-label={props.label ?? "Category"}
      onChange={props.onChange && ((e) => props.onChange?.(e.target.value as Category))}
    >
      {(Object.keys(categoryLabel) as Category[]).map((c) => (
        <option key={c} value={c}>
          {categoryLabel[c]}
        </option>
      ))}
    </select>
  );
}

function Sizes() {
  const { sizes, reload } = useCatalog();
  const { error, run } = useAction();
  return (
    <Sec
      title="Sizes"
      text="T-shirt sizes and what each is worth in points, so projects that size tasks add up with projects that point them. Changing a value changes every task of that size from now on."
      error={error}
    >
      <table className="tbl">
        <thead>
          <tr>
            <th>Size</th>
            <th>Points</th>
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
                  aria-label={`${s.id} points`}
                  onBlur={(e) => Number(e.target.value) !== s.value && run(async () => (await api.putSize(s.id, Number(e.target.value)), await reload()))}
                />
              </td>
              <td style={{ textAlign: "right" }}>
                <button type="button" className="btn btn-ghost danger" onClick={() => run(async () => (await api.deleteSize(s.id), await reload()))}>
                  Delete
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
        <span className="fl">Add a size</span>
        <div style={{ display: "flex", gap: 8 }}>
          <input name="id" className="input" placeholder="XXL" required pattern="[A-Za-z0-9]{1,8}" style={{ width: 100 }} aria-label="Size" />
          <input name="value" className="input" type="number" min={0} step="any" required placeholder="Points" style={{ width: 100 }} aria-label="Points" />
          <button type="submit" className="btn">
            Add
          </button>
        </div>
      </form>
    </Sec>
  );
}

function Periods() {
  const [periods, setPeriods] = useState<Period[]>([]);
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setPeriods(await api.periods())), [run]);
  useEffect(() => {
    void load();
  }, [load]);
  const changed = () => (forgetPeriods(), void load());
  return (
    <Sec
      title="Planning periods"
      text="Periods are back to back, so no gap ever opens: add one after the last (or before the first), and delete only the first or last, when no task targets it."
      error={error}
    >
      <table className="tbl">
        <thead>
          <tr>
            <th>Name</th>
            <th>From</th>
            <th>To</th>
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
                  aria-label={`Name of ${p.name}`}
                  onBlur={(e) =>
                    e.target.value.trim() &&
                    e.target.value !== p.name &&
                    run(async () => (await api.renamePeriod(p.id, e.target.value.trim()), forgetPeriods()))
                  }
                />
              </td>
              <td className="mono">{p.start}</td>
              <td className="mono">{p.end}</td>
              <td style={{ textAlign: "right" }}>
                {(i === 0 || i === periods.length - 1) && (
                  <button type="button" className="btn btn-ghost danger" onClick={() => run(async () => (await api.deletePeriod(p.id), changed()))}>
                    Delete
                  </button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="frow">
        <span className="fl">Add a period</span>
        <AddPeriod periods={periods} onAdded={changed} compact />
      </div>
    </Sec>
  );
}

const kinds: { id: FieldKind; name: string }[] = [
  { id: "text", name: "Text" },
  { id: "number", name: "Number" },
  { id: "select", name: "Select" },
  { id: "multi_select", name: "Multi" },
  { id: "date", name: "Date" },
  { id: "person", name: "Person" },
  { id: "url", name: "URL" },
];
const hasOptions = (k: FieldKind) => k === "select" || k === "multi_select";
const splitOptions = (s: string) =>
  s
    .split(/[,\n]/)
    .map((o) => o.trim())
    .filter(Boolean);

function FieldGroups() {
  const [groups, setGroups] = useState<FieldGroup[] | null>(null);
  const [open, setOpen] = useState("");
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setGroups(await api.fieldGroups())), [run]);
  useEffect(() => {
    void load();
  }, [load]);
  const after = async () => (invalidateFields(), await load());
  return (
    <Sec
      title="Field groups"
      text="A restricted group's fields are seen only by those you let see it. Fields in no group, or in an open group, are seen by everyone who sees the task."
      error={error}
    >
      <table className="tbl">
        <tbody>
          {groups?.map((g) => (
            <tr key={g.id}>
              <td>
                <b style={{ fontWeight: 600 }}>{g.name}</b>{" "}
                {g.restricted && (
                  <span className="badge">
                    <Lock className="ic" style={{ width: 12, height: 12 }} /> Restricted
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
                  Restricted
                </label>{" "}
                {g.restricted && (
                  <button type="button" className="btn" onClick={() => setOpen(open === g.id ? "" : g.id)}>
                    {open === g.id ? "Close" : "Who sees it"}
                  </button>
                )}{" "}
                <button type="button" className="btn btn-ghost danger" onClick={() => run(async () => (await api.deleteFieldGroup(g.id), await after()))}>
                  Delete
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
        <span className="fl">Add a group</span>
        <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
          <input name="name" className="input" placeholder="Finance" required aria-label="Group name" />
          <label className="check">
            <input type="checkbox" name="restricted" defaultChecked /> Restricted
          </label>
          <button type="submit" className="btn">
            Add
          </button>
        </div>
      </form>
    </Sec>
  );
}

function GroupAccess({ group }: { group: FieldGroup }) {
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
            <button type="button" className="tag-x" aria-label={`Remove ${a.subject}`} onClick={() => set(a.subject, "")}>
              ×
            </button>
          </span>
        ))}
        {access?.length === 0 && <span className="muted">Only admins see these fields.</span>}
        <PersonPicker value="" label="Let someone see it" onPick={(id) => id && set(`user:${id}`, "tracker-field-viewer")} />
      </div>
    </div>
  );
}

// Apps: install from a manifest, see each app's access and webhook, and
// the webhook's latest deliveries.
function Apps() {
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
  const projectNames = (ids?: string[] | null) => (ids?.length ? ids.map((id) => projects.find((p) => p.id === id)?.name ?? id).join(", ") : "every project");
  return (
    <>
      <Sec
        title="Installed apps"
        text="Apps act through their own token, with only the role they were given. They aren't members, so they see no project unless the role covers it."
        error={error}
        actions={
          <button type="button" className="btn btn-primary" onClick={() => setInstalling(!installing)}>
            <Plus className="ic" />
            Install from manifest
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
          <p className="empty">No apps yet. Install one from its manifest: an id, a name, a role and, if it listens, a webhook.</p>
        )}
        {apps?.map((a) => {
          const hook = a.webhook;
          const state = !hook
            ? null
            : hook.enabled
              ? hook.failingSince
                ? "Failing"
                : "Active"
              : hook.disabledReason === "failing"
                ? "Turned off: failing"
                : "Paused";
          return (
            <div key={a.id} className="frow" style={{ gridTemplateColumns: "minmax(0, 1fr) auto", alignItems: "start" }}>
              <div>
                <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                  <span className="proj" style={{ width: 24, height: 24, fontSize: 11 }} aria-hidden="true">
                    {a.name.slice(0, 2).toUpperCase()}
                  </span>
                  <b>{a.name}</b>
                  <span className="mono muted">app:{a.id}</span>
                  {state && (
                    <span className={`badge ${state === "Active" ? "ok" : state.startsWith("Turned") || state === "Failing" ? "bad" : ""}`}>{state}</span>
                  )}
                </div>
                <div className="muted" style={{ fontSize: 12.5, marginTop: 6 }}>
                  Installed {new Date(a.installed).toLocaleDateString(undefined, { day: "numeric", month: "short" })} by {name(a.installedBy)}
                  {a.description ? ` · ${a.description}` : ""}
                </div>
                <div className="perm">
                  <Check className="ic" />
                  {roleName(a.role)} in {projectNames(a.projects)}
                </div>
                {hook && (
                  <>
                    <div className="perm">
                      <Check className="ic" />
                      Receives {a.events?.join(", ")}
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
                    Turn webhook on
                  </button>
                )}
                <button type="button" className="btn" onClick={() => run(async () => setShown({ app: a.id, token: await api.rotateAppToken(a.id) }))}>
                  New token
                </button>
                {hook && (
                  <button type="button" className="btn" onClick={() => run(async () => setShown({ app: a.id, secret: await api.rotateAppSecret(a.id) }))}>
                    New secret
                  </button>
                )}
                {confirm === a.id ? (
                  <>
                    <button
                      type="button"
                      className="btn danger-solid"
                      onClick={() => run(async () => (await api.uninstallApp(a.id), setConfirm(""), await load()))}
                    >
                      Uninstall {a.name}
                    </button>
                    <button type="button" className="btn" onClick={() => setConfirm("")}>
                      Keep
                    </button>
                  </>
                ) : (
                  <button type="button" className="btn danger" onClick={() => setConfirm(a.id)}>
                    Uninstall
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

function Install({ onDone }: { onDone: (got: InstalledApp) => void }) {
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
        <label htmlFor="app-name">Name</label>
        <input id="app-name" name="name" className="input" required autoFocus placeholder="GitHub sync" />
      </div>
      <div className="frow">
        <label htmlFor="app-id">
          Id<span className="help">Its subject is app:&lt;id&gt;; lowercase, digits and -</span>
        </label>
        <input id="app-id" name="id" className="input mono" required pattern="[a-z][a-z0-9\-]{1,31}" placeholder="github" style={{ width: 220 }} />
      </div>
      <div className="frow">
        <label htmlFor="app-desc">Description</label>
        <input id="app-desc" name="description" className="input" placeholder="Links pull requests to tasks" />
      </div>
      <div className="frow">
        <label htmlFor="app-role">
          Role<span className="help">What it may do</span>
        </label>
        <select id="app-role" name="role" className="chip" defaultValue="tracker-viewer" style={{ width: "fit-content" }}>
          {roles.map((r) => (
            <option key={r.id} value={r.id}>
              {r.name}
            </option>
          ))}
        </select>
      </div>
      <div className="frow">
        <span className="fl">
          Projects<span className="help">None picked: every project, private ones too</span>
        </span>
        <div style={{ display: "flex", gap: 12, flexWrap: "wrap" }}>
          {projects.map((p) => (
            <label key={p.id} className="check">
              <input
                type="checkbox"
                checked={picked.includes(p.id)}
                onChange={(e) => setPicked(e.target.checked ? [...picked, p.id] : picked.filter((x) => x !== p.id))}
              />
              {p.name}
            </label>
          ))}
        </div>
      </div>
      <div className="frow">
        <label htmlFor="app-hook">
          Webhook URL<span className="help">Optional; gets signed POSTs</span>
        </label>
        <input id="app-hook" name="webhookUrl" className="input mono" type="url" placeholder="https://example.com/hooks/tracker" />
      </div>
      <div className="frow">
        <span className="fl">Events</span>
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
            Install
          </button>
        </div>
      </div>
    </form>
  );
}

// Secrets shows a new token or secret once, with a copy button.
function Secrets({ app, token, secret, onClose }: { app: string; token?: string; secret?: string; onClose: () => void }) {
  return (
    <div className="frow callout" role="status">
      <span className="fl">
        Copy now<span className="help">Shown only once for app:{app}</span>
      </span>
      <div style={{ display: "grid", gap: 8 }}>
        {token && <SecretRow label="API token" value={token} />}
        {secret && <SecretRow label="Webhook secret" value={secret} />}
        <div>
          <button type="button" className="btn" onClick={onClose}>
            Done
          </button>
        </div>
      </div>
    </div>
  );
}

function SecretRow({ label, value }: { label: string; value: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
      <span className="muted" style={{ width: 120, flex: "none" }}>
        {label}
      </span>
      <input className="input mono" readOnly value={value} aria-label={label} onFocus={(e) => e.target.select()} />
      <button
        type="button"
        className="btn btn-icon"
        aria-label={`Copy ${label}`}
        onClick={() => void navigator.clipboard.writeText(value).then(() => setCopied(true))}
      >
        {copied ? <Check className="ic" /> : <Copy className="ic" />}
      </button>
    </div>
  );
}

function Deliveries({ app }: { app: App }) {
  const [list, setList] = useState<Attempt[] | null>(null);
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setList(await api.appAttempts(app.id))), [app.id, run]);
  useEffect(() => {
    void load();
  }, [load]);
  return (
    <Sec
      title={`Webhook: ${app.name}`}
      text={`${app.webhookUrl} · ${app.events?.join(", ")} · signed with the app's secret`}
      error={error}
      actions={
        <button type="button" className="btn" onClick={() => void load()}>
          Refresh
        </button>
      }
    >
      <div style={{ overflowX: "auto" }}>
        <table className="tbl">
          <thead>
            <tr>
              <th>Time</th>
              <th>Event</th>
              <th>Response</th>
              <th className="num">Took</th>
              <th>Note</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list?.map((a) => (
              <tr key={`${a.deliveryId}-${a.attempt}`}>
                <td className="mono">{new Date(a.at).toLocaleTimeString()}</td>
                <td className="mono">{a.event}</td>
                <td>
                  <span className={`badge ${a.status === "succeeded" ? "ok" : "bad"}`}>{a.responseCode || a.status}</span>
                </td>
                <td className="num">{a.latencyMs < 1000 ? `${a.latencyMs} ms` : `${Math.round(a.latencyMs / 100) / 10} s`}</td>
                <td className="muted">{a.error || (a.attempt > 1 ? `Attempt ${a.attempt}` : "")}</td>
                <td style={{ textAlign: "right" }}>
                  <button type="button" className="btn" onClick={() => run(async () => (await api.redeliverApp(app.id, a.deliveryId), await load()))}>
                    Redeliver
                  </button>
                </td>
              </tr>
            ))}
            {list?.length === 0 && (
              <tr>
                <td colSpan={6} className="muted">
                  Nothing sent yet.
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

const schemes: { id: EstimateScheme; name: string; text: string }[] = [
  { id: "points", name: "Points", text: "A number per task" },
  { id: "sizes", name: "T-shirt sizes", text: "XS to XL, each worth points (Admin › Sizes)" },
  { id: "none", name: "No estimates", text: "Progress counts tasks only" },
];

const projectItems: NavItem[] = [
  { id: "general", name: "General" },
  { id: "estimates", name: "Estimates" },
  { id: "fields", name: "Fields" },
  { id: "members", name: "Members & roles" },
  { id: "worklogs", name: "Worklogs" },
];

export const projectSectionName = (id?: string) => projectItems.find((x) => x.id === id)?.name ?? "General";

export function ProjectSettings({ projectKey, section }: { projectKey: string; section?: string }) {
  const { projects } = useCatalog();
  const [all, setAll] = useState<Project[] | null>(null);
  useEffect(() => {
    void api.projects(true).then(setAll, () => setAll([]));
  }, [projects]);
  const p = (all ?? projects).find((x) => x.key === projectKey);
  const current = projectItems.find((x) => x.id === section)?.id ?? "general";
  if (!p) return all ? <p className="empty">No project {projectKey}.</p> : null;
  return (
    <>
      <div className="page-head">
        <div>
          <h1>{p.name} settings</h1>
          <p className="sub">
            Project {p.key}
            {p.private ? " · private" : ""}
            {p.archived ? " · archived" : ""}
          </p>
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
  const { reload } = useCatalog();
  const { error, run } = useAction();
  const [key, setKey] = useState(project.key);
  return (
    <Sec title="General" text="The key starts every task key. Changing it keeps the old keys working: BE-42 still finds the task." error={error}>
      <div className="frow">
        <span className="fl">Name</span>
        <div>{project.name}</div>
      </div>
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
          Key<span className="help">2-10 letters and digits</span>
        </label>
        <div style={{ display: "flex", gap: 8 }}>
          <input
            id="pk"
            className="input"
            value={key}
            onChange={(e) => setKey(e.target.value.toUpperCase())}
            pattern="[A-Za-z][A-Za-z0-9]{1,9}"
            required
            style={{ width: 140 }}
          />
          {key !== project.key && (
            <button type="submit" className="btn btn-primary">
              Change key
            </button>
          )}
        </div>
      </form>
      <div className="frow">
        <span className="fl">
          Archive<span className="help">Hides the project and its tasks from lists</span>
        </span>
        <div>
          <button type="button" className="btn" onClick={() => run(async () => (await api.archiveProject(project.id, !project.archived), await reload()))}>
            {project.archived ? "Restore project" : "Archive project"}
          </button>
        </div>
      </div>
    </Sec>
  );
}

function Estimates({ project }: { project: Project }) {
  const { reload } = useCatalog();
  const { error, run } = useAction();
  return (
    <Sec
      title="Estimates"
      text="How tasks here are estimated. Progress adds points across projects whatever their scheme; moving a task to another scheme drops what doesn't fit."
      error={error}
    >
      {schemes.map((s) => (
        <label key={s.id} className="frow" style={{ cursor: "pointer" }}>
          <span className="fl">
            {s.name}
            <span className="help">{s.text}</span>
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
  const { reload } = useCatalog();
  const { error, run } = useAction();
  return (
    <Sec
      title="Worklogs"
      text="Time per person, epic and day; or on no epic in this project. People log it in My week; leads see everyone's in Reports › Worklogs."
      error={error}
    >
      <div className="frow">
        <span className="fl">Time logging</span>
        <label className="check">
          <input
            type="checkbox"
            checked={project.worklogs}
            onChange={(e) => run(async () => (await api.setWorklogs(project.id, e.target.checked), await reload()))}
          />
          Log time in {project.name}
        </label>
      </div>
    </Sec>
  );
}

// ProjectAccess shows and changes who has which role on a project. Public
// projects give "everyone" the member role; removing it makes them private.
function ProjectAccess({ project }: { project: Project }) {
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
  const who = (s: string) =>
    s === "group:everyone" ? "Everyone in the tenant" : s.startsWith("user:") ? name(s.slice(5)) : s.startsWith("app:") ? `${name(s)} (app)` : s;
  const isPublic = access?.some((a) => a.subject === "group:everyone");
  return (
    <Sec
      title="Members & roles"
      text="Viewers see tasks, members change them, leads change these settings. A public project gives everyone the member role; removing it makes the project private."
      error={error}
    >
      <table className="tbl">
        <tbody>
          {access?.map((a) => (
            <tr key={a.subject + a.role}>
              <td>{who(a.subject)}</td>
              <td>
                <select className="chip" value={a.role} onChange={(e) => set(a.subject, e.target.value)} aria-label={`Role of ${who(a.subject)}`}>
                  {roles.map((r) => (
                    <option key={r.id} value={r.id}>
                      {r.name}
                    </option>
                  ))}
                  {!roles.some((r) => r.id === a.role) && <option value={a.role}>{a.role}</option>}
                </select>
              </td>
              <td style={{ textAlign: "right" }}>
                <button type="button" className="btn btn-ghost danger" onClick={() => set(a.subject, "")}>
                  Remove
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="frow">
        <span className="fl">Add someone</span>
        <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
          <select className="chip" value={role} onChange={(e) => setRole(e.target.value)} aria-label="Role to give">
            {roles.map((r) => (
              <option key={r.id} value={r.id}>
                {r.name}
              </option>
            ))}
          </select>
          <PersonPicker value="" label="Pick a person" onPick={(id) => id && set(`user:${id}`, role)} />
          {!isPublic && (
            <button type="button" className="btn" onClick={() => set("group:everyone", "tracker-member")}>
              Make public
            </button>
          )}
        </div>
      </div>
    </Sec>
  );
}

function ProjectFields({ project }: { project: Project }) {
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
  const typeNames = (ids?: string[] | null) => (ids?.length ? ids.map((id) => types.find((t) => t.id === id)?.name ?? id).join(", ") : "All");
  return (
    <Sec
      title="Custom fields"
      text="Fields belong to this project and can be limited to some types. Fields in a restricted group are only seen by people given access to that group in Admin."
      error={error}
      actions={
        <button type="button" className="btn btn-primary" onClick={() => setAdding(!adding)}>
          <Plus className="ic" />
          New field
        </button>
      }
    >
      <div style={{ overflowX: "auto" }}>
        <table className="tbl">
          <thead>
            <tr>
              <th>Name</th>
              <th>Kind</th>
              <th>Types</th>
              <th>Group</th>
              <th>Options</th>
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
                    aria-label="Field name"
                    onBlur={(e) =>
                      e.target.value.trim() !== f.name && run(async () => (await api.updateField({ ...f, name: e.target.value.trim() }), await after()))
                    }
                  />
                </td>
                <td>{kinds.find((k) => k.id === f.kind)?.name}</td>
                <td>{typeNames(f.typeIds)}</td>
                <td>
                  {group(f.groupId) ? (
                    <span className="badge">
                      {group(f.groupId)?.restricted && <Lock className="ic" style={{ width: 12, height: 12 }} />} {group(f.groupId)?.name}
                    </span>
                  ) : (
                    <span className="muted">None</span>
                  )}
                </td>
                <td>
                  {hasOptions(f.kind) && (
                    <input
                      className="input input-quiet"
                      defaultValue={(f.options ?? []).join(", ")}
                      aria-label={`Options of ${f.name}`}
                      title="Options, separated by commas"
                      onBlur={(e) =>
                        e.target.value !== (f.options ?? []).join(", ") &&
                        run(async () => (await api.updateField({ ...f, options: splitOptions(e.target.value) }), await after()))
                      }
                    />
                  )}
                </td>
                <td style={{ textAlign: "right" }}>
                  <button type="button" className="btn btn-ghost danger" onClick={() => run(async () => (await api.archiveField(f.id), await after()))}>
                    Archive
                  </button>
                </td>
              </tr>
            ))}
            {fields?.length === 0 && (
              <tr>
                <td colSpan={6} className="muted">
                  No custom fields.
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
            <label htmlFor="fn">Name</label>
            <input id="fn" name="name" className="input" required autoFocus />
          </div>
          <div className="frow">
            <span className="fl">Kind</span>
            <div className="seg" role="group" aria-label="Kind">
              {kinds.map((k) => (
                <button key={k.id} type="button" className={kind === k.id ? "on" : ""} aria-pressed={kind === k.id} onClick={() => setKind(k.id)}>
                  {k.name}
                </button>
              ))}
            </div>
          </div>
          {hasOptions(kind) && (
            <div className="frow">
              <label htmlFor="fo">
                Options<span className="help">One per line</span>
              </label>
              <textarea id="fo" name="options" className="input" rows={4} required style={{ height: "auto", padding: 8 }} />
            </div>
          )}
          <div className="frow">
            <span className="fl">
              Types<span className="help">None picked: every type</span>
            </span>
            <div style={{ display: "flex", gap: 12, flexWrap: "wrap" }}>
              {types.map((t) => (
                <label key={t.id} className="check">
                  <input
                    type="checkbox"
                    checked={only.includes(t.id)}
                    onChange={(e) => setOnly(e.target.checked ? [...only, t.id] : only.filter((x) => x !== t.id))}
                  />
                  {t.name}
                </label>
              ))}
            </div>
          </div>
          <div className="frow">
            <label htmlFor="fg">
              Group<span className="help">Restricted groups hide the field</span>
            </label>
            <select id="fg" name="group" className="chip" style={{ width: "fit-content" }}>
              <option value="">None (everyone)</option>
              {groups.map((g) => (
                <option key={g.id} value={g.id}>
                  {g.name}
                  {g.restricted ? " (restricted)" : ""}
                </option>
              ))}
            </select>
          </div>
          <div className="frow">
            <span />
            <div style={{ display: "flex", gap: 8 }}>
              <button type="submit" className="btn btn-primary">
                Create field
              </button>
              <button type="button" className="btn" onClick={() => setAdding(false)}>
                Cancel
              </button>
            </div>
          </div>
        </form>
      )}
    </Sec>
  );
}
