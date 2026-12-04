import {
  blogCreatePost,
  blogDeletePost,
  blogGetPost,
  blogListPosts,
  blogMe,
  blogPreviewPost,
  blogPublishPost,
  blogUnpublishPost,
  blogUpdatePost,
} from "../client";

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

export const api = {
  me: () => blogMe(),
  list: () => unwrap(blogListPosts()),
  get: (id: string) => unwrap(blogGetPost({ path: { id } })),
  create: (body: Draft) => unwrap(blogCreatePost({ body })),
  update: (id: string, body: Draft) => unwrap(blogUpdatePost({ path: { id }, body })),
  publish: (id: string, at?: string) => unwrap(blogPublishPost({ path: { id }, body: at ? { at } : {} })),
  unpublish: (id: string) => unwrap(blogUnpublishPost({ path: { id } })),
  remove: async (id: string) => {
    const { error } = await blogDeletePost({ path: { id } });
    if (error) throw new Error(error.detail || "Could not delete.");
  },
  preview: (id: string) => unwrap(blogPreviewPost({ path: { id } })),
  // A raw route (multipart), not in the OpenAPI client.
  upload: async (file: File): Promise<Image> => {
    const form = new FormData();
    form.append("file", file);
    const res = await fetch("/api/blog/images", { method: "POST", body: form });
    const body = await res.json();
    if (!res.ok) throw new Error(body.detail || "Upload failed.");
    return body as Image;
  },
  signIn: async (username: string, password: string) => {
    const res = await fetch("/auth/login", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ username, password }),
    });
    if (!res.ok) throw new Error("Wrong username or password.");
  },
};
