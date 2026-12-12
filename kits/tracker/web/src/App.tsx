import { lazy, Suspense } from "react";

// The workspace is the signed-in app at /app, or /<tenant>/app in tenant
// path mode. Each kit it holds is an area.
const Workspace = lazy(async () => {
  const [{ Workspace }, ...areas] = await Promise.all([import("./workspace"), import("./tracker").then((m) => m.tracker)]);
  return { default: () => <Workspace areas={areas} /> };
});

export function App() {
  if (/^(\/[^/]+)?\/app(\/|$)/.test(window.location.pathname)) {
    return (
      <Suspense fallback={<p>Loading…</p>}>
        <Workspace />
      </Suspense>
    );
  }
  return (
    <main>
      <h1>Tracker kit</h1>
      <p>
        <a href="/app">Open the workspace</a> · <a href="/docs">API docs</a>
      </p>
    </main>
  );
}
