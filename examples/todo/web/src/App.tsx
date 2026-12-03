import { useCallback, useEffect, useState, type FormEvent } from "react";
import { createTodo, deleteTodo, listTodos, updateTodo, type TodoDto } from "./client";

type Filter = "all" | "open" | "done";

export function App() {
  const [todos, setTodos] = useState<TodoDto[]>([]);
  const [title, setTitle] = useState("");
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    const { data, error } = await listTodos({
      query: {
        q: q || undefined,
        done: filter === "all" ? undefined : filter === "done" ? "true" : "false",
      },
    });
    if (error) return setError(error.detail ?? "Could not load todos");
    setError(null);
    setTodos(data ?? []);
  }, [q, filter]);

  useEffect(() => {
    void load();
  }, [load]);

  async function add(e: FormEvent) {
    e.preventDefault();
    const { error } = await createTodo({ body: { title: title.trim() } });
    if (error) return setError(error.errors?.[0]?.message ?? error.detail ?? "Could not add");
    setTitle("");
    await load();
  }

  async function toggle(t: TodoDto) {
    await updateTodo({ path: { id: t.id }, body: { done: !t.done } });
    await load();
  }

  async function remove(t: TodoDto) {
    await deleteTodo({ path: { id: t.id } });
    await load();
  }

  return (
    <main>
      <h1>Todo</h1>
      <form onSubmit={add}>
        <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="What needs doing?" maxLength={200} aria-label="New todo" />
        <button disabled={!title.trim()}>Add</button>
      </form>
      <div className="filters">
        <input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search" aria-label="Search" />
        {(["all", "open", "done"] as const).map((f) => (
          <button key={f} className={f === filter ? "active" : ""} onClick={() => setFilter(f)}>
            {f}
          </button>
        ))}
      </div>
      {error && <p role="alert">{error}</p>}
      <ul>
        {todos.map((t) => (
          <li key={t.id} className={t.done ? "done" : ""}>
            <label>
              <input type="checkbox" checked={t.done} onChange={() => toggle(t)} />
              {t.title}
            </label>
            <button aria-label={`Delete ${t.title}`} onClick={() => remove(t)}>×</button>
          </li>
        ))}
      </ul>
      {todos.length === 0 && !error && <p className="empty">Nothing here.</p>}
      <footer>
        <a href="/docs">API docs</a>
      </footer>
    </main>
  );
}
