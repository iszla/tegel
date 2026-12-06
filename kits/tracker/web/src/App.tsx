import { lazy, Suspense } from "react";

// The tracker is the signed-in app at /tracker, or /<tenant>/tracker in
// tenant path mode.
const Tracker = lazy(() => import("./tracker").then((m) => ({ default: m.Tracker })));

export function App() {
  if (/^(\/[^/]+)?\/tracker(\/|$)/.test(window.location.pathname)) {
    return (
      <Suspense fallback={<p>Loading…</p>}>
        <Tracker />
      </Suspense>
    );
  }
  return (
    <main>
      <h1>Tracker kit</h1>
      <p>
        <a href="/tracker">Open the tracker</a> · <a href="/docs">API docs</a>
      </p>
    </main>
  );
}
