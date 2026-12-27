import { Router } from "./tegel/ui/router.svelte";

// The pages. Links to them are plain: <a href="/">. What isn't here, such as
// /api, loads from the server. "/things/:id" gives its page `id` as a property.
export const router = new Router([
  { path: "/", load: () => import("./pages/Home.svelte") },
]);
