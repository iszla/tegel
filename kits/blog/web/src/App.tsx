import { lazy, Suspense } from "react";

// The editor (TipTap) loads only on /admin/blog, or /<tenant>/admin/blog
// in tenant path mode. The public blog is
// server-rendered at /blog.
const BlogAdmin = lazy(() => import("./blog").then((m) => ({ default: m.BlogAdmin })));

export function App() {
  if (/^(\/[^/]+)?\/admin\/blog(\/|$)/.test(window.location.pathname)) {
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
