import { useCallback, useEffect, useState } from "react";
import { api, type Me } from "./api";
import { Editor } from "./Editor";
import { PostList } from "./PostList";
import { SignIn } from "./SignIn";
import "./admin.css";

type View = { name: "list" } | { name: "edit"; id?: string };

// BlogAdmin is the writers' screen: sign in, list posts, write and publish.
export function BlogAdmin() {
  const [me, setMe] = useState<Me | null | undefined>(undefined);
  const [refused, setRefused] = useState("");
  const [view, setView] = useState<View>({ name: "list" });

  // Only 401 means signed out; a 403 (signed in, but no blog role here)
  // shows why, or signing in would just bring the same form back.
  const loadMe = useCallback(async () => {
    const { data, error, response } = await api.me();
    setRefused(response?.status === 403 ? error?.detail || "You may not write here." : "");
    setMe(data ?? null);
  }, []);
  useEffect(() => {
    void loadMe();
  }, [loadMe]);

  if (me === undefined) return <p className="blog-admin">Loading…</p>;
  if (refused) return <p className="blog-admin" role="alert">{refused}</p>;
  if (me === null) return <SignIn onSignedIn={loadMe} />;
  return (
    <div className="blog-admin">
      <header>
        <strong>Blog</strong> · {me.name} ({me.role})
      </header>
      {view.name === "list" ? (
        <PostList onOpen={(id) => setView({ name: "edit", id })} onNew={() => setView({ name: "edit" })} />
      ) : (
        <Editor id={view.id} me={me} onClose={() => setView({ name: "list" })} onSaved={(id) => setView({ name: "edit", id })} />
      )}
    </div>
  );
}
