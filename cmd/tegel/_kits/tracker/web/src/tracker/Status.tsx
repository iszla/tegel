// StatusLabel shows a status with its category's icon: shape and colour
// together, so the category never depends on colour alone.
const icon: Record<string, string> = { todo: "st-todo", in_progress: "st-prog", blocked: "st-blocked", done: "st-done" };

export function StatusLabel({ category, name }: { category: string; name: string }) {
  return (
    <span className="status">
      <span className={`st ${icon[category] ?? "st-todo"}`} aria-hidden="true" />
      {name}
    </span>
  );
}

export const statusIcon = (category: string) => icon[category] ?? "st-todo";
