import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { X } from "lucide-react";

// useLoad fetches data for a screen, again whenever key changes or reload
// is called. An answer to an older question is dropped.
export function useLoad<T>(fetch: () => Promise<T>, key = "") {
  const [state, setState] = useState<{ data?: T; error?: string }>({});
  const asked = useRef(0);
  const latest = useRef(fetch);
  latest.current = fetch;
  const reload = useCallback(async () => {
    const ask = ++asked.current;
    try {
      const data = await latest.current();
      if (ask === asked.current) setState({ data });
    } catch (e) {
      if (ask === asked.current) setState((s) => ({ ...s, error: (e as Error).message }));
    }
  }, []);
  useEffect(() => {
    void reload();
    return () => {
      asked.current++;
    };
  }, [key, reload]);
  return { ...state, reload };
}

// Failure shows why something didn't work.
export function Failure({ children }: { children?: ReactNode }) {
  return children ? (
    <p role="alert" className="form-error">
      {children}
    </p>
  ) : null;
}

// PageHead is a page's heading, with its buttons to the right.
export function PageHead({ title, sub, children }: { title: ReactNode; sub?: ReactNode; children?: ReactNode }) {
  return (
    <div className="page-head">
      <div>
        <h1>{title}</h1>
        {sub && <div className="sub">{sub}</div>}
      </div>
      {children && <div className="actions">{children}</div>}
    </div>
  );
}

// Empty says that there is nothing, and what to do about it.
export function Empty({ title, children }: { title: ReactNode; children?: ReactNode }) {
  return (
    <div className="empty">
      <b>{title}</b>
      {children && <div>{children}</div>}
    </div>
  );
}

// Field is a labelled control: <Field label={t`Name`}>{(id) => <input id={id} … />}</Field>.
export function Field({ label, help, children }: { label: ReactNode; help?: ReactNode; children: (id: string) => ReactNode }) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {children(id)}
      {help && <span className="help">{help}</span>}
    </div>
  );
}

// Choice is a small set of options, one chosen.
export function Choice<T extends string>({ label, value, options, onChange }: { label: string; value: T; options: [T, ReactNode][]; onChange: (v: T) => void }) {
  return (
    <div className="seg" role="group" aria-label={label}>
      {options.map(([v, text]) => (
        <button key={v} type="button" className={v === value ? "on" : ""} aria-pressed={v === value} onClick={() => onChange(v)}>
          {text}
        </button>
      ))}
    </div>
  );
}

// Dialog is a window over the page: the browser keeps the keyboard inside
// it and Escape closes it. The contents come once it is open: a field in a
// closed dialog can't take the cursor, so autoFocus would do nothing.
export function Dialog({ title, onClose, wide, children }: { title: ReactNode; onClose: () => void; wide?: boolean; children: ReactNode }) {
  const { t } = useLingui();
  const ref = useRef<HTMLDialogElement>(null);
  const heading = useId();
  const [open, setOpen] = useState(false);
  useLayoutEffect(() => {
    const d = ref.current;
    d?.setAttribute("autofocus", ""); // the dialog itself, not its close button
    d?.showModal();
    setOpen(true);
    return () => d?.close();
  }, []);
  return (
    <dialog
      ref={ref}
      className={wide ? "dialog wide" : "dialog"}
      aria-labelledby={heading}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onMouseDown={(e) => e.target === ref.current && onClose()}
    >
      <div className="dialog-in">
        <header>
          <h2 id={heading}>{title}</h2>
          <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Close`} onClick={onClose}>
            <X className="ic" />
          </button>
        </header>
        {open && children}
      </div>
    </dialog>
  );
}

// FormDialog is a Dialog with a form. It stays open and says why when save
// fails.
export function FormDialog({ title, action, danger, wide, onSave, onClose, children }: { title: ReactNode; action?: ReactNode; danger?: boolean; wide?: boolean; onSave: (form: FormData) => Promise<void>; onClose: () => void; children: ReactNode }) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await onSave(new FormData(e.currentTarget));
      onClose();
    } catch (err) {
      setError((err as Error).message);
      setBusy(false);
    }
  }
  return (
    <Dialog title={title} wide={wide} onClose={onClose}>
      <form onSubmit={submit}>
        <div className="dialog-body">
          {children}
          <Failure>{error}</Failure>
        </div>
        <footer>
          <button type="submit" className={danger ? "btn btn-danger" : "btn btn-primary"} disabled={busy}>
            {action ?? <Trans>Save</Trans>}
          </button>
          <button type="button" className="btn btn-ghost" onClick={onClose}>
            <Trans>Cancel</Trans>
          </button>
        </footer>
      </form>
    </Dialog>
  );
}

// Avatar is a person's initials on a colour that is always theirs.
export function Avatar({ id, name, large }: { id: string; name: string; large?: boolean }) {
  let h = 0;
  for (const c of id) h = (h * 31 + c.charCodeAt(0)) | 0;
  const parts = name.trim().split(/\s+/);
  const initials = ((parts[0]?.[0] ?? "") + (parts.length > 1 ? parts[parts.length - 1][0] : "")).toUpperCase() || "?";
  return (
    <span className={`av av-${(Math.abs(h) % 5) + 1}${large ? " av-lg" : ""}`} title={name} aria-hidden="true">
      {initials}
    </span>
  );
}

// Menu is a button that opens a list of things to do.
export function Menu({ button, label, className = "btn", align = "right", children }: { button: ReactNode; label?: string; className?: string; align?: "left" | "right"; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const away = (e: Event) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", away);
    return () => document.removeEventListener("pointerdown", away);
  }, [open]);
  return (
    <div
      className="menu-wrap"
      ref={ref}
      onKeyDown={(e) => {
        if (!open) return;
        const items = [...(ref.current?.querySelectorAll<HTMLElement>(".menu a, .menu button") ?? [])];
        const at = items.indexOf(document.activeElement as HTMLElement);
        if (e.key === "Escape") {
          setOpen(false);
          ref.current?.querySelector("button")?.focus();
        } else if (e.key === "ArrowDown") items[(at + 1) % items.length]?.focus();
        else if (e.key === "ArrowUp") items.at(at <= 0 ? -1 : at - 1)?.focus();
        else return;
        e.preventDefault();
        e.stopPropagation();
      }}
    >
      <button type="button" className={className} aria-label={label} aria-expanded={open} onClick={() => setOpen(!open)}>
        {button}
      </button>
      {open && (
        <div className={`menu ${align}`} onClick={() => setOpen(false)}>
          {children}
        </div>
      )}
    </div>
  );
}
