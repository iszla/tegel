import { useEffect, useState } from "react";
import { api, leaf, type Board } from "./api";
import { byId, useCatalog } from "./catalog";
import { go, href } from "./nav";

// Boards lists the boards of the projects the user can see.
export function Boards() {
  const { projects, statuses } = useCatalog();
  const [boards, setBoards] = useState<Board[] | null>(null);
  const [error, setError] = useState("");
  const [project, setProject] = useState(projects[0]?.id ?? "");
  useEffect(() => {
    api.boards().then(setBoards, (e) => setError((e as Error).message));
  }, []);
  const projectOf = byId(projects);

  return (
    <section>
      <h1>Boards</h1>
      {error && <p role="alert">{error}</p>}
      {boards === null ? (
        <p className="muted">Loading…</p>
      ) : (
        <ul>
          {boards.map((b) => (
            <li key={b.id}>
              <a href={href({ name: "board", id: b.id })}>{b.name}</a> <span className="muted">{projectOf.get(b.projectId)?.key}</span>
            </li>
          ))}
        </ul>
      )}
      {projects.length > 0 && (
        <form
          className="tracker-quick"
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
          <select value={project} onChange={(e) => setProject(e.target.value)} aria-label="Project">
            {projects.map((p) => (
              <option key={p.id} value={p.id}>
                {p.key}
              </option>
            ))}
          </select>
          <input name="name" placeholder="New board name" required aria-label="Board name" />
          <button type="submit">Create board</button>
        </form>
      )}
    </section>
  );
}
