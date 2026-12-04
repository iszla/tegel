import { lazy, Suspense } from "react";

// The editor (TipTap) loads only on /admin/blog. The public blog is
// server-rendered at /blog.
const BlogAdmin = lazy(() => import("./blog").then((m) => ({ default: m.BlogAdmin })));

export function App() {
  if (window.location.pathname.startsWith("/admin/blog")) {
    return (
      <Suspense fallback={<p>Loading…</p>}>
        <BlogAdmin />
      </Suspense>
    );
  }
  return (
    <main>
      <h1>Blog kit</h1>
      <p>
        <a href="/admin/blog">Write</a> · <a href="/blog">Read</a> · <a href="/docs">API docs</a>
      </p>
    </main>
  );
}
