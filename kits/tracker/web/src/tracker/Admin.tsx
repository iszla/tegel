import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api, categoryLabel, type Access, type Category, type EstimateScheme, type Member, type Project, type Status } from "./api";
import { FieldGroups, ProjectFields } from "./AdminFields";
import { useAction } from "./action";
import { useCatalog } from "./catalog";

const roles = [
  { id: "tracker-viewer", name: "Viewer" },
  { id: "tracker-member", name: "Member" },
  { id: "tracker-lead", name: "Lead" },
];

// Admin holds projects (for those who may create or lead them), statuses
// and members (for admins).
export function Admin() {
  const { me } = useCatalog();
  return (
    <div className="tracker-admin">
      <Projects />
      {me.admin && <Statuses />}
      {me.admin && <FieldGroups />}
      {me.admin && <Sizes />}
      {me.admin && <Members />}
    </div>
  );
}

function Projects() {
  const { me, reload } = useCatalog();
  const [all, setAll] = useState<Project[]>([]);
  const [open, setOpen] = useState("");
  const { error, run } = useAction();
  const load = useCallback(async () => setAll(await api.projects(true)), []);
  useEffect(() => {
    void load();
  }, [load]);

  async function create(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = e.currentTarget;
    const f = new FormData(form);
    const ok = await run(() => api.createProject(String(f.get("key")), String(f.get("name")), f.get("private") === "on"));
    if (ok) {
      form.reset();
      await Promise.all([load(), reload()]);
    }
  }

  return (
    <section>
      <h2>Projects</h2>
      {error && <p role="alert">{error}</p>}
      <table className="tracker-table">
        <tbody>
          {all.map((p) => (
            <tr key={p.id}>
              <td className="key">{p.key}</td>
              <td>
                {p.name} {p.private && <span className="muted">private</span>}{" "}
                <select
                  value={p.estimates}
                  aria-label={`${p.key} estimates`}
                  onChange={(e) => run(async () => (await api.setEstimates(p.id, e.target.value as EstimateScheme), await Promise.all([load(), reload()])))}
                >
                  <option value="points">Points</option>
                  <option value="sizes">T-shirt sizes</option>
                  <option value="none">No estimates</option>
                </select>{" "}
                <label className="inline">
                  <input
                    type="checkbox"
                    checked={p.worklogs}
                    onChange={(e) => run(async () => (await api.setWorklogs(p.id, e.target.checked), await Promise.all([load(), reload()])))}
                  />{" "}
                  Worklogs
                </label>{" "}
                {p.archived && <span className="muted">archived</span>}
                {open === p.id && <ProjectAccess project={p} />}
                {open === `fields:${p.id}` && <ProjectFields project={p} />}
              </td>
              <td>
                <button type="button" className="link" onClick={() => setOpen(open === p.id ? "" : p.id)}>
                  {open === p.id ? "Close" : "Access"}
                </button>{" "}
                <button type="button" className="link" onClick={() => setOpen(open === `fields:${p.id}` ? "" : `fields:${p.id}`)}>
                  {open === `fields:${p.id}` ? "Close" : "Fields"}
                </button>{" "}
                <button
                  type="button"
                  className="link"
                  onClick={() => run(async () => (await api.archiveProject(p.id, !p.archived), await Promise.all([load(), reload()])))}
                >
                  {p.archived ? "Restore" : "Archive"}
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {me.canCreateProjects && (
        <form className="tracker-quick" onSubmit={create}>
          <input name="key" placeholder="KEY" required pattern="[A-Za-z][A-Za-z0-9]{1,9}" size={8} aria-label="Key" />
          <input name="name" placeholder="Project name" required aria-label="Name" />
          <label>
            <input type="checkbox" name="private" /> Private
          </label>
          <button type="submit">Create project</button>
        </form>
      )}
    </section>
  );
}

// ProjectAccess shows and changes who has which role on a project. Public
// projects give "everyone" the member role; removing it makes them private.
function ProjectAccess({ project }: { project: Project }) {
  const [access, setAccess] = useState<Access[] | null>(null);
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setAccess(await api.access(project.id))), [project.id, run]);
  useEffect(() => {
    void load();
  }, [load]);
  const set = (subject: string, role: string) => run(async () => (await api.setRole(project.id, subject, role), await load()));

  return (
    <div className="tracker-access">
      {error && <p role="alert">{error}</p>}
      {access && (
        <ul>
          {access.map((a) => (
            <li key={a.subject + a.role}>
              {a.subject === "group:everyone" ? "Everyone" : a.subject.replace(/^user:/, "")}{" "}
              <select value={a.role} onChange={(e) => set(a.subject, e.target.value)} aria-label={`Role of ${a.subject}`}>
                {roles.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.name}
                  </option>
                ))}
                {!roles.some((r) => r.id === a.role) && <option value={a.role}>{a.role}</option>}
              </select>{" "}
              <button type="button" className="link danger" onClick={() => set(a.subject, "")}>
                Remove
              </button>
            </li>
          ))}
        </ul>
      )}
      <form
        className="tracker-quick"
        onSubmit={async (e) => {
          e.preventDefault();
          const form = e.currentTarget;
          const f = new FormData(form);
          const who = String(f.get("who")).trim();
          const subject = who === "everyone" ? "group:everyone" : who.includes(":") ? who : `user:${who}`;
          if (await set(subject, String(f.get("role")))) form.reset();
        }}
      >
        <input name="who" placeholder="user id, group:id or everyone" required aria-label="Who" />
        <select name="role" aria-label="Role">
          {roles.map((r) => (
            <option key={r.id} value={r.id}>
              {r.name}
            </option>
          ))}
        </select>
        <button type="submit">Give role</button>
      </form>
    </div>
  );
}

function Statuses() {
  const { statuses, reload } = useCatalog();
  const { error, run } = useAction();
  const save = (s: Status) => run(async () => (await api.putStatus(s), await reload()));

  return (
    <section>
      <h2>Statuses</h2>
      <p className="muted">Reports and progress see the category. Moving a status to another category moves its tasks there from now on.</p>
      {error && <p role="alert">{error}</p>}
      <table className="tracker-table">
        <tbody>
          {statuses.map((s) => (
            <tr key={s.id}>
              <td>
                <input
                  defaultValue={s.name}
                  aria-label={`Name of ${s.id}`}
                  onBlur={(e) => e.target.value.trim() && e.target.value !== s.name && save({ ...s, name: e.target.value.trim() })}
                />
              </td>
              <td>
                <CategorySelect value={s.category} onChange={(category) => save({ ...s, category })} />
              </td>
              <td>
                <button type="button" className="link danger" onClick={() => run(async () => (await api.deleteStatus(s.id), await reload()))}>
                  Delete
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <form
        className="tracker-quick"
        onSubmit={async (e) => {
          e.preventDefault();
          const form = e.currentTarget;
          const f = new FormData(form);
          const name = String(f.get("name")).trim();
          const id = name
            .toLowerCase()
            .replace(/[^a-z0-9]+/g, "-")
            .replace(/^-|-$/g, "");
          if (await save({ id, name, category: String(f.get("category")) as Category })) form.reset();
        }}
      >
        <input name="name" placeholder="New status" required aria-label="New status" />
        <select name="category" aria-label="Category">
          {(Object.keys(categoryLabel) as Category[]).map((c) => (
            <option key={c} value={c}>
              {categoryLabel[c]}
            </option>
          ))}
        </select>
        <button type="submit">Add</button>
      </form>
    </section>
  );
}

function CategorySelect({ value, onChange }: { value: Category; onChange: (c: Category) => void }) {
  return (
    <select value={value} onChange={(e) => onChange(e.target.value as Category)} aria-label="Category">
      {(Object.keys(categoryLabel) as Category[]).map((c) => (
        <option key={c} value={c}>
          {categoryLabel[c]}
        </option>
      ))}
    </select>
  );
}

function Members() {
  const [members, setMembers] = useState<Member[]>([]);
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setMembers(await api.members())), [run]);
  useEffect(() => {
    void load();
  }, [load]);

  return (
    <section>
      <h2>Members</h2>
      <p className="muted">Members see every public project. Removing someone also removes their roles.</p>
      {error && <p role="alert">{error}</p>}
      <ul>
        {members.map((m) => (
          <li key={m.id}>
            {m.name || m.id} <span className="muted">{m.id}</span>{" "}
            <button type="button" className="link danger" onClick={() => run(async () => (await api.removeMember(m.id), await load()))}>
              Remove
            </button>
          </li>
        ))}
      </ul>
      <form
        className="tracker-quick"
        onSubmit={async (e) => {
          e.preventDefault();
          const form = e.currentTarget;
          const id = String(new FormData(form).get("id")).trim();
          if (await run(async () => (await api.addMember(id), await load()))) form.reset();
        }}
      >
        <input name="id" placeholder="User id" required aria-label="User id" />
        <button type="submit">Add member</button>
      </form>
    </section>
  );
}

// Sizes are the tenant's T-shirt sizes and what each is worth in points, so
// projects that size tasks still add up with projects that point them.
function Sizes() {
  const { sizes, reload } = useCatalog();
  const { error, run } = useAction();
  async function add(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = e.currentTarget;
    const f = new FormData(form);
    if (await run(async () => (await api.putSize(String(f.get("id")), Number(f.get("value"))), await reload()))) form.reset();
  }
  return (
    <section>
      <h2>Sizes</h2>
      <p className="muted">Changing a size's value changes the estimate of every task of that size.</p>
      {error && <p role="alert">{error}</p>}
      <table className="tracker-table">
        <tbody>
          {sizes.map((s) => (
            <tr key={s.id}>
              <td className="key">{s.id}</td>
              <td>
                <input
                  type="number"
                  min={0}
                  step="any"
                  defaultValue={s.value}
                  key={`${s.id}-${s.value}`}
                  aria-label={`${s.id} value`}
                  onBlur={(e) => Number(e.target.value) !== s.value && run(async () => (await api.putSize(s.id, Number(e.target.value)), await reload()))}
                />
              </td>
              <td>
                <button type="button" className="link danger" onClick={() => run(async () => (await api.deleteSize(s.id), await reload()))}>
                  Delete
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <form className="tracker-quick" onSubmit={add}>
        <input name="id" placeholder="XXL" required pattern="[A-Za-z0-9]{1,8}" size={6} aria-label="Size" />
        <input name="value" type="number" min={0} step="any" required placeholder="Points" aria-label="Points" />
        <button type="submit">Add size</button>
      </form>
    </section>
  );
}
