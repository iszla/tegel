import { useEffect, useState } from "react";
import type { MessageDescriptor } from "@lingui/core";
import { msg } from "@lingui/core/macro";
import { Trans, useLingui } from "@lingui/react/macro";
import { Columns3, Plus } from "lucide-react";
import { api, leaf, type Board } from "./api";
import { byId, useCatalog } from "./catalog";
import { go, href } from "./nav";
import { projectColour } from "./colours";

const grouping: Record<string, MessageDescriptor> = { "": msg`None`, assignee: msg`By assignee`, parent: msg`By parent`, type: msg`By type` };

// Boards lists the boards of the projects the user can see, and makes new
// ones with a column per status.
export function Boards() {
  const { t } = useLingui();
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
          <h1>
            <Trans>Boards</Trans>
          </h1>
          <p className="sub">
            <Trans>Tasks in columns by their status</Trans>
          </p>
        </div>
        {projects.length > 0 && (
          <div className="actions" style={{ marginLeft: "auto" }}>
            <button type="button" className="btn btn-primary" onClick={() => setAdding(true)}>
              <Plus className="ic" />
              <Trans>New board</Trans>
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
            <select className="input" value={project} onChange={(e) => setProject(e.target.value)} aria-label={t`Project`}>
              {projects.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
            <input className="input" name="name" placeholder={t`Board name`} required aria-label={t`Board name`} autoFocus />
            <button type="submit" className="btn btn-primary">
              <Trans>Create</Trans>
            </button>
            <button type="button" className="btn btn-ghost" onClick={() => setAdding(false)}>
              <Trans>Cancel</Trans>
            </button>
          </form>
        )}
        {boards === null ? (
          <p className="empty-row muted">
            <Trans>Loading…</Trans>
          </p>
        ) : boards.length === 0 ? (
          <p className="empty">
            <Trans>No boards yet.</Trans>
          </p>
        ) : (
          <div className="tbl-scroll">
            <table className="tbl">
              <thead>
                <tr>
                  <th>
                    <Trans>Board</Trans>
                  </th>
                  <th>
                    <Trans>Project</Trans>
                  </th>
                  <th>
                    <Trans>Columns</Trans>
                  </th>
                  <th>
                    <Trans>Rows</Trans>
                  </th>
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
                              {p.key.slice(0, 2)}
                            </span>
                            {p.name}
                          </span>
                        )}
                      </td>
                      <td className="muted">{(b.columns ?? []).map((c) => c.name).join(" · ")}</td>
                      <td className="muted">{t(grouping[b.groupBy ?? ""] ?? msg`None`)}</td>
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
