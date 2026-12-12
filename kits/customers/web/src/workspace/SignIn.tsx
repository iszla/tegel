import { useState, type FormEvent } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { api } from "./api";
import { Failure, Field, useLoad } from "./ui";

// SignIn shows a username and password form, or a button to the OpenID
// provider when the service signs people in there.
export function SignIn({ onSignedIn }: { onSignedIn: () => Promise<void> }) {
  const { t } = useLingui();
  const { data: url, error: failed } = useLoad(api.signInUrl);
  const [error, setError] = useState("");

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    setError("");
    try {
      if (await api.signIn(String(form.get("username")), String(form.get("password")))) await onSignedIn();
      else setError(t`Wrong username or password.`);
    } catch (err) {
      setError((err as Error).message);
    }
  }

  return (
    <main className="center">
      <div className="auth">
        <h1>
          <Trans>Sign in</Trans>
        </h1>
        {url && (
          <a className="btn btn-primary" href={url}>
            <Trans>Continue to sign in</Trans>
          </a>
        )}
        {url === "" && (
          <form onSubmit={submit}>
            <Field label={t`Username`}>{(id) => <input id={id} className="input" name="username" autoComplete="username" required autoFocus />}</Field>
            <Field label={t`Password`}>{(id) => <input id={id} className="input" name="password" type="password" autoComplete="current-password" required />}</Field>
            <button type="submit" className="btn btn-primary">
              <Trans>Sign in</Trans>
            </button>
          </form>
        )}
        <Failure>{error || failed}</Failure>
      </div>
    </main>
  );
}
