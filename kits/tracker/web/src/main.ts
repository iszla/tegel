import "./tegel/ui/tegel.css";
import "./theme.css";
import { mount } from "svelte";

const target = document.getElementById("root")!;

// The workspace is the signed-in app at /app, or /<tenant>/app in tenant
// path mode. Each kit it holds is an area.
if (/^(\/[^/]+)?\/app(\/|$)/.test(window.location.pathname)) {
  const [{ Workspace }, ...areas] = await Promise.all([import("./workspace"), import("./tracker").then((m) => m.tracker)]);
  mount(Workspace, { target, props: { areas } });
} else {
  const { default: App } = await import("./App.svelte");
  mount(App, { target });
}
