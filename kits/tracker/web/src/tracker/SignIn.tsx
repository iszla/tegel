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

  return (
    <div className="t-app">
      <div className="center" style={{ minHeight: "100vh", background: "var(--bg)" }}>
        <div style={{ width: "100%", maxWidth: 380 }}>
          <div className="brand">
            <span className="logo" aria-hidden="true">
              T
            </span>
            Tracker
          </div>
          {url === undefined && <p className="auth">{error || "Loading…"}</p>}
          {url && (
            <div className="auth">
              <h1 style={{ fontSize: 18, fontWeight: 650 }}>Sign in</h1>
              <a className="btn btn-primary auth-submit" href={url}>
                Continue to sign in
              </a>
            </div>
          )}
          {url === "" && <form className="auth" onSubmit={submit}>
            <h1 style={{ fontSize: 18, fontWeight: 650 }}>Sign in</h1>
            <label htmlFor="username">Username</label>
            <input id="username" className="input" name="username" autoComplete="username" required />
            <label htmlFor="password">Password</label>
            <input id="password" className="input" name="password" type="password" autoComplete="current-password" required />
            {error && (
              <p role="alert" className="form-error">
                {error}
              </p>
            )}
            <button type="submit" className="btn btn-primary auth-submit">
              Sign in
            </button>
          </form>}
        </div>
      </div>
    </div>
  );
}
