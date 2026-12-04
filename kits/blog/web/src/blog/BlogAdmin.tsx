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
  const [view, setView] = useState<View>({ name: "list" });

  const loadMe = useCallback(async () => {
    const { data } = await api.me();
    setMe(data ?? null);
  }, []);
  useEffect(() => {
    void loadMe();
  }, [loadMe]);

  if (me === undefined) return <p className="blog-admin">Loading…</p>;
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
