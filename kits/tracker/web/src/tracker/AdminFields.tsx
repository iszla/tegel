import { useCallback, useEffect, useState } from "react";
import { api, type Access, type Field, type FieldGroup, type FieldKind, type Project } from "./api";
import { useAction } from "./action";
import { useCatalog } from "./catalog";
import { invalidateFields } from "./fields";

const kinds: { id: FieldKind; name: string }[] = [
  { id: "text", name: "Text" },
  { id: "number", name: "Number" },
  { id: "select", name: "Select" },
  { id: "multi_select", name: "Multi-select" },
  { id: "date", name: "Date" },
  { id: "person", name: "Person" },
  { id: "url", name: "URL" },
];
const hasOptions = (k: FieldKind) => k === "select" || k === "multi_select";
const splitOptions = (s: string) =>
  s
    .split(",")
    .map((o) => o.trim())
    .filter(Boolean);

// ProjectFields defines a project's custom fields (project leads).
export function ProjectFields({ project }: { project: Project }) {
  const { types } = useCatalog();
  const [fields, setFields] = useState<Field[] | null>(null);
  const [groups, setGroups] = useState<FieldGroup[]>([]);
  const [kind, setKind] = useState<FieldKind>("text");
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
  const groupName = (id?: string) => groups.find((g) => g.id === id)?.name ?? "";

  return (
    <div className="tracker-access">
      {error && <p role="alert">{error}</p>}
      <ul>
        {fields?.map((f) => (
          <li key={f.id}>
            <input
              defaultValue={f.name}
              aria-label="Field name"
              onBlur={(e) => e.target.value.trim() !== f.name && run(async () => (await api.updateField({ ...f, name: e.target.value.trim() }), await after()))}
            />{" "}
            <span className="muted">
              {kinds.find((k) => k.id === f.kind)?.name}
              {f.groupId && ` · ${groupName(f.groupId)}`}
              {f.typeIds?.length ? ` · ${f.typeIds.join(", ")} only` : ""}
            </span>{" "}
            {hasOptions(f.kind) && (
              <input
                defaultValue={(f.options ?? []).join(", ")}
                aria-label="Options"
                title="Options, separated by commas"
                onBlur={(e) =>
                  e.target.value !== (f.options ?? []).join(", ") && run(async () => (await api.updateField({ ...f, options: splitOptions(e.target.value) }), await after()))
                }
              />
            )}{" "}
            <button type="button" className="link danger" onClick={() => run(async () => (await api.archiveField(f.id), await after()))}>
              Archive
            </button>
          </li>
        ))}
        {fields?.length === 0 && <li className="muted">No custom fields.</li>}
      </ul>
      <form
        className="tracker-quick"
        onSubmit={async (e) => {
          e.preventDefault();
          const form = e.currentTarget;
          const d = new FormData(form);
          const type = String(d.get("type"));
          const ok = await run(async () => {
            await api.createField(project.id, {
              id: "",
              projectId: project.id,
              name: String(d.get("name")).trim(),
              kind,
              groupId: String(d.get("group")),
              options: hasOptions(kind) ? splitOptions(String(d.get("options") ?? "")) : undefined,
              typeIds: type ? [type] : undefined,
            });
            await after();
          });
          if (ok) form.reset();
        }}
      >
        <input name="name" placeholder="New field" required aria-label="Field name" />
        <select value={kind} onChange={(e) => setKind(e.target.value as FieldKind)} aria-label="Kind">
          {kinds.map((k) => (
            <option key={k.id} value={k.id}>
              {k.name}
            </option>
          ))}
        </select>
        {hasOptions(kind) && <input name="options" placeholder="Options, comma separated" required aria-label="Options" />}
        <select name="group" aria-label="Field group">
          <option value="">No group (everyone)</option>
          {groups.map((g) => (
            <option key={g.id} value={g.id}>
              {g.name}
              {g.restricted ? " (restricted)" : ""}
            </option>
          ))}
        </select>
        <select name="type" aria-label="Only for type">
          <option value="">Every type</option>
          {types.map((t) => (
            <option key={t.id} value={t.id}>
              {t.name} only
            </option>
          ))}
        </select>
        <button type="submit">Add field</button>
      </form>
    </div>
  );
}

// FieldGroups lists field groups and who may see restricted ones (admins).
export function FieldGroups() {
  const [groups, setGroups] = useState<FieldGroup[] | null>(null);
  const [open, setOpen] = useState("");
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setGroups(await api.fieldGroups())), [run]);
  useEffect(() => {
    void load();
  }, [load]);
  const after = async () => (invalidateFields(), await load());

  return (
    <section>
      <h2>Field groups</h2>
      <p className="muted">A restricted group's fields are seen only by those you give the field viewer role here. Fields in no group are seen by everyone who sees the task.</p>
      {error && <p role="alert">{error}</p>}
      <ul>
        {groups?.map((g) => (
          <li key={g.id}>
            {g.name}{" "}
            <label className="inline">
              <input type="checkbox" checked={g.restricted} onChange={() => run(async () => (await api.updateFieldGroup({ ...g, restricted: !g.restricted }), await after()))} /> Restricted
            </label>{" "}
            {g.restricted && (
              <button type="button" className="link" onClick={() => setOpen(open === g.id ? "" : g.id)}>
                {open === g.id ? "Close" : "Who sees it"}
              </button>
            )}{" "}
            <button type="button" className="link danger" onClick={() => run(async () => (await api.deleteFieldGroup(g.id), await after()))}>
              Delete
            </button>
            {open === g.id && <GroupAccess group={g} />}
          </li>
        ))}
      </ul>
      <form
        className="tracker-quick"
        onSubmit={async (e) => {
          e.preventDefault();
          const form = e.currentTarget;
          const d = new FormData(form);
          if (await run(async () => (await api.createFieldGroup(String(d.get("name")).trim(), d.get("restricted") === "on"), await after()))) form.reset();
        }}
      >
        <input name="name" placeholder="New group" required aria-label="Group name" />
        <label>
          <input type="checkbox" name="restricted" defaultChecked /> Restricted
        </label>
        <button type="submit">Add group</button>
      </form>
    </section>
  );
}

function GroupAccess({ group }: { group: FieldGroup }) {
  const [access, setAccess] = useState<Access[] | null>(null);
  const { error, run } = useAction();
  const load = useCallback(() => run(async () => setAccess(await api.fieldGroupAccess(group.id))), [group.id, run]);
  useEffect(() => {
    void load();
  }, [load]);
  const set = (subject: string, role: string) => run(async () => (await api.setFieldGroupRole(group.id, subject, role), invalidateFields(), await load()));
  return (
    <div className="tracker-access">
      {error && <p role="alert">{error}</p>}
      <ul>
        {access?.map((a) => (
          <li key={a.subject + a.role}>
            {a.subject.replace(/^user:/, "")}{" "}
            <button type="button" className="link danger" onClick={() => set(a.subject, "")}>
              Remove
            </button>
          </li>
        ))}
        {access?.length === 0 && <li className="muted">Only admins see these fields.</li>}
      </ul>
      <form
        className="tracker-quick"
        onSubmit={async (e) => {
          e.preventDefault();
          const form = e.currentTarget;
          const who = String(new FormData(form).get("who")).trim();
          if (await set(who.includes(":") ? who : `user:${who}`, "tracker-field-viewer")) form.reset();
        }}
      >
        <input name="who" placeholder="user id or group:id" required aria-label="Who" />
        <button type="submit">Let them see it</button>
      </form>
    </div>
  );
}
