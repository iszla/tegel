import { useState, type FormEvent } from "react";
import { api } from "./api";

export function SignIn({ onSignedIn }: { onSignedIn: () => void }) {
  const [error, setError] = useState("");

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
    <form className="tracker tracker-signin" onSubmit={submit}>
      <h1>Sign in</h1>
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
