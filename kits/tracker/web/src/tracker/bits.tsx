import type { CSSProperties, ReactNode } from "react";
import { Folder, Plus } from "lucide-react";
import type { Task, TaskType } from "./api";
import { useCatalog } from "./catalog";
import { href } from "./nav";
import { avatarClass, initials } from "./Shell";

// TypeIcon draws a type's shape (by its id for the defaults, else by level).
// The default types take their colour from the tokens, tuned for light and
// dark; a type you add shows in its own colour.
const shapeById: Record<string, string> = { initiative: "ini", epic: "epic", task: "task", bug: "bug", subtask: "sub", "sub-task": "sub" };
const shapeByLevel = ["ini", "ini", "epic", "task", "sub"];

export function TypeIcon({ type }: { type?: TaskType }) {
  if (!type) return <span className="ty ty-task" aria-hidden="true" />;
  const shape = shapeById[type.id] ?? shapeByLevel[Math.min(type.level, 4)] ?? "task";
  const style = type.color && !(type.id in shapeById) ? ({ [`--t-${shape}`]: type.color } as CSSProperties) : undefined;
  return <span className={`ty ty-${shape}`} style={style} title={type.name} aria-label={type.name} role="img" />;
}

// Avatar is a person's initials on a colour from their id; an empty dashed
// circle means nobody.
export function Avatar({ id, name, large }: { id: string; name?: string; large?: boolean }) {
  const size = large ? " av-lg" : "";
  if (!id) return <span className={`av av-0${size}`} title="Unassigned" aria-label="Unassigned" role="img" />;
  return (
    <span className={`av ${avatarClass(id)}${size}`} title={name || id} aria-label={name || id} role="img">
      {initials(name || id)}
    </span>
  );
}

// Progress is a bar of done descendants, with hidden ones counted apart.
export function Progress({ task }: { task: Task }) {
  const p = task.progress;
  if (p.total === 0 && p.hidden === 0) return null;
  const pct = p.total ? Math.round((p.done / p.total) * 100) : 0;
  const label =
    `${p.done} of ${p.total} done` + (p.points ? `, ${p.donePoints} of ${p.points} points` : "") + (p.hidden ? `, ${p.hidden} more you can't see` : "");
  return (
    <span className="progress" title={label}>
      <span className="bar">
        <i style={{ width: `${pct}%` }} />
      </span>
      {p.done}/{p.total}
      {p.hidden > 0 && <em className="hidden-more">+{p.hidden} hidden</em>}
    </span>
  );
}

// State fills the page for an empty or refused screen: an icon, what
// happened, and where to go from here.
export function State({ icon, title, children, actions }: { icon: ReactNode; title: string; children?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="center">
      <div className="state">
        <div className="state-ic">{icon}</div>
        <h1>{title}</h1>
        <p>{children}</p>
        {actions && <div style={{ display: "flex", gap: 8, justifyContent: "center" }}>{actions}</div>}
      </div>
    </div>
  );
}

// NoProjects is the first screen of a new tenant, or of someone in no project.
export function NoProjects() {
  const { me } = useCatalog();
  return (
    <State
      icon={<Folder className="ic" />}
      title="No projects yet"
      actions={
        me.canCreateProjects && (
          <a className="btn btn-primary" href={href({ name: "admin", section: "projects" })}>
            <Plus className="ic" />
            New project
          </a>
        )
      }
    >
      A project holds tasks under one key, like BE-42. {me.canCreateProjects ? "Create the first one" : "Ask an admin to add you to one"}.
    </State>
  );
}
