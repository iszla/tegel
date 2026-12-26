import {
  blogCreatePost,
  blogDeletePost,
  blogGetPost,
  blogListPosts,
  blogMe,
  blogPreviewPost,
  blogPublishPost,
  blogSignIn,
  blogUnpublishPost,
  blogUpdatePost,
} from "../client";
import { signIn, type Credentials } from "../tegel/ui/signin";

// Types from the generated client, so they follow the Go DTOs.
export type Post = NonNullable<Awaited<ReturnType<typeof blogGetPost>>["data"]>;
export type Me = NonNullable<Awaited<ReturnType<typeof blogMe>>["data"]>;
export type Draft = Parameters<typeof blogCreatePost>[0]["body"];
export type Image = { id: string; url: string; width: number; height: number };

type Result<T> = { data?: T; error?: { detail?: string; status?: number } };

// unwrap returns the data or throws the problem's detail.
async function unwrap<T>(p: Promise<Result<T>>): Promise<T> {
  const { data, error } = await p;
  if (error || data === undefined) {
    throw new Error(error?.detail || "The server said no.");
  }
  return data;
}

// The editor runs at /admin/blog, or at /<tenant>/admin/blog in tenant
// path mode, where every call must carry the same prefix.
const adminPath = /^(\/[^/]+)?\/admin\/blog(\/|$)/;

// tenantPrefix is the path before /admin/blog: "/acme" in tenant path
// mode, "" otherwise.
export function tenantPrefix(pathname = window.location.pathname): string {
  return adminPath.exec(pathname)?.[1] ?? "";
}

export const baseUrl = tenantPrefix();

export const api = {
  // me is null for somebody who isn't signed in. Only 401 means that: a 403
  // (signed in, but no blog role here) says why, or signing in would just
  // bring the same form back.
  me: async (): Promise<Me | null> => {
    const { data, error, response } = await blogMe({ baseUrl });
    if (data) return data;
    if (response?.status === 401) return null;
    throw new Error(error?.detail || "The server doesn't answer.");
  },
  list: () => unwrap(blogListPosts({ baseUrl })),
  get: (id: string) => unwrap(blogGetPost({ baseUrl, path: { id } })),
  create: (body: Draft) => unwrap(blogCreatePost({ baseUrl, body })),
  update: (id: string, body: Draft) => unwrap(blogUpdatePost({ baseUrl, path: { id }, body })),
  publish: (id: string, at?: string) => unwrap(blogPublishPost({ baseUrl, path: { id }, body: at ? { at } : {} })),
  unpublish: (id: string) => unwrap(blogUnpublishPost({ baseUrl, path: { id } })),
  remove: async (id: string) => {
    const { error } = await blogDeletePost({ baseUrl, path: { id } });
    if (error) throw new Error(error.detail || "Could not delete.");
  },
  preview: (id: string) => unwrap(blogPreviewPost({ baseUrl, path: { id } })),
  // A raw route (multipart), not in the OpenAPI client.
  upload: async (file: File): Promise<Image> => {
    const form = new FormData();
    form.append("file", file);
    const res = await fetch(baseUrl + "/api/blog/images", { method: "POST", body: form });
    const body = await res.json();
    if (!res.ok) throw new Error(body.detail || "Upload failed.");
    return body as Image;
  },
  // Where to sign in with the OpenID provider, coming back to this page;
  // "" when the service has its own usernames and passwords.
  signInUrl: async (): Promise<string> => {
    const { url } = await unwrap(blogSignIn({ baseUrl }));
    if (!url) return "";
    const { pathname, search } = window.location;
    return baseUrl + url + "?return_to=" + encodeURIComponent(pathname + search);
  },
  signIn: (who: Credentials) => signIn(who, baseUrl + "/auth/login"),
};
