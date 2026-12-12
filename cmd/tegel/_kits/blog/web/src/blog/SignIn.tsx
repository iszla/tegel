import { useEffect, useState, type FormEvent } from "react";
import { api } from "./api";

// SignIn shows a username and password form, or a button to the OpenID
// provider when the service signs people in there.
export function SignIn({ onSignedIn }: { onSignedIn: () => void }) {
  const [error, setError] = useState("");
  const [url, setUrl] = useState<string>();

  useEffect(() => {
    api.signInUrl().then(setUrl, (err: Error) => setError(err.message));
  }, []);

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    try {
      await api.signIn(String(form.get("username")), String(form.get("password")));
      onSignedIn();
    } catch (err) {
      setError((err as Error).message);
    }
  }

  if (url === undefined) return <p className="blog-admin">{error || "Loading…"}</p>;
  if (url)
    return (
      <div className="blog-admin blog-signin">
        <h1>Sign in to write</h1>
        <a className="blog-signin-link" href={url}>
          Sign in
        </a>
      </div>
    );
  return (
    <form className="blog-admin blog-signin" onSubmit={submit}>
      <h1>Sign in to write</h1>
      <label>
        Username <input name="username" autoComplete="username" required />
      </label>
      <label>
        Password <input name="password" type="password" autoComplete="current-password" required />
      </label>
      {error && <p role="alert">{error}</p>}
      <button type="submit">Sign in</button>
    </form>
  );
}
