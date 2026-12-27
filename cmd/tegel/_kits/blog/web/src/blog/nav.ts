import { Router } from "../tegel/ui/router.svelte";
import { baseUrl } from "./api";

const home = `${baseUrl}/admin/blog`;
export const link = (path = "") => home + (path && `/${path}`);

// The writers' pages. A post that isn't saved yet has the id "new".
export const router = new Router([
  { path: home, load: () => import("./Posts.svelte") },
  { path: `${home}/:id`, load: () => import("./Post.svelte") },
]);
