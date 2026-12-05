import { useEffect, useState } from "react";
import { Columns3, Plus } from "lucide-react";
import { api, leaf, type Board } from "./api";
import { byId, useCatalog } from "./catalog";
import { go, href } from "./nav";
import { projectColour } from "./Shell";

const grouping: Record<string, string> = { assignee: "By assignee", parent: "By parent", type: "By type" };

// Boards lists the boards of the projects the user can see, and makes new
// ones with a column per status.
export function Boards() {
  const { projects, statuses } = useCatalog();
  const [boards, setBoards] = useState<Board[] | null>(null);
  const [error, setError] = useState("");
  const [adding, setAdding] = useState(false);
  const [project, setProject] = useState(projects[0]?.id ?? "");
  useEffect(() => {
    api.boards().then(setBoards, (e) => setError((e as Error).message));
  }, []);
  const projectOf = byId(projects);

  return (
    <>
      <div className="page-head">
        <div>
          <h1>Boards</h1>
          <p className="sub">Columns of statuses over a project's tasks</p>
        </div>
        {projects.length > 0 && (
          <div className="actions" style={{ marginLeft: "auto" }}>
            <button type="button" className="btn btn-primary" onClick={() => setAdding(true)}>
              <Plus className="ic" />
              New board
            </button>
          </div>
        )}
      </div>
      {error && (
        <p role="alert" className="form-error">
          {error}
        </p>
      )}
      <section className="section">
        {adding && (
          <form
            className="quick"
            onSubmit={async (e) => {
              e.preventDefault();
              const name = String(new FormData(e.currentTarget).get("name")).trim();
              try {
                const b = await api.createBoard({
                  id: "",
                  projectId: project,
                  name,
                  filter: leaf("project", project),
                  columns: statuses.map((s) => ({ name: s.name, statuses: [s.id] })),
                });
                go({ name: "board", id: b.id });
              } catch (err) {
                setError((err as Error).message);
              }
            }}
          >
            <select className="input" value={project} onChange={(e) => setProject(e.target.value)} aria-label="Project">
              {projects.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
            <input className="input" name="name" placeholder="Board name" required aria-label="Board name" autoFocus />
            <button type="submit" className="btn btn-primary">
              Create
            </button>
            <button type="button" className="btn btn-ghost" onClick={() => setAdding(false)}>
              Cancel
            </button>
          </form>
        )}
        {boards === null ? (
          <p className="empty-row muted">Loading…</p>
        ) : boards.length === 0 ? (
          <p className="empty">No boards yet.</p>
        ) : (
          <div className="tbl-scroll">
            <table className="tbl">
              <thead>
                <tr>
                  <th>Board</th>
                  <th>Project</th>
                  <th>Columns</th>
                  <th>Rows</th>
                </tr>
              </thead>
              <tbody>
                {boards.map((b) => {
                  const p = projectOf.get(b.projectId);
                  return (
                    <tr key={b.id}>
                      <td>
                        <a href={href({ name: "board", id: b.id })} className="row-link">
                          <Columns3 className="ic" />
                          {b.name}
                        </a>
                      </td>
                      <td>
                        {p && (
                          <span className="row-link">
                            <span className="proj" style={{ background: projectColour(p.id) }}>
                              {p.key.slice(0, 3)}
                            </span>
                            {p.name}
                          </span>
                        )}
                      </td>
                      <td className="muted">{(b.columns ?? []).map((c) => c.name).join(" · ")}</td>
                      <td className="muted">{grouping[b.groupBy ?? ""] ?? "None"}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </>
  );
}
