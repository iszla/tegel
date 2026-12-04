import { useEffect, useState } from "react";
import { api, type Post } from "./api";

export function PostList({ onOpen, onNew }: { onOpen: (id: string) => void; onNew: () => void }) {
  const [posts, setPosts] = useState<Post[] | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    api.list().then(setPosts, (err: Error) => setError(err.message));
  }, []);

  return (
    <section>
      <p>
        <button type="button" onClick={onNew}>
          New post
        </button>
      </p>
      {error && <p role="alert">{error}</p>}
      {posts === null && !error && <p>Loading…</p>}
      {posts?.length === 0 && <p>No posts yet.</p>}
      {posts && posts.length > 0 && (
        <table>
          <thead>
            <tr>
              <th scope="col">Title</th>
              <th scope="col">State</th>
              <th scope="col">Author</th>
              <th scope="col">Updated</th>
            </tr>
          </thead>
          <tbody>
            {posts.map((p) => (
              <tr key={p.id}>
                <td>
                  <button type="button" className="link" onClick={() => onOpen(p.id)}>
                    {p.title}
                  </button>
                </td>
                <td>{p.state}</td>
                <td>{p.authorName ?? p.authorId}</td>
                <td>{new Date(p.updatedAt).toLocaleString()}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}
