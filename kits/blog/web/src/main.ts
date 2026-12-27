import "./tegel/ui/tegel.css";
import "./theme.css";
import { mount } from "svelte";

const target = document.getElementById("root")!;

// The editor (TipTap) loads only on /admin/blog, or /<tenant>/admin/blog in
// tenant path mode. The public blog is server-rendered at /blog.
if (/^(\/[^/]+)?\/admin\/blog(\/|$)/.test(window.location.pathname)) {
  const { BlogAdmin } = await import("./blog");
  mount(BlogAdmin, { target });
} else {
  const { default: App } = await import("./App.svelte");
  mount(App, { target });
}
