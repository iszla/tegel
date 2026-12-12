import { useEffect, useId, useState } from "react";
import { useLingui } from "@lingui/react/macro";
import { X } from "lucide-react";
import { api } from "./api";

export type Picked = { id: string; name: string };

// CustomerPick chooses a customer by writing part of the name.
export function CustomerPick({ id, value, onChange, autoFocus }: { id?: string; value?: Picked; onChange: (c?: Picked) => void; autoFocus?: boolean }) {
  const { t } = useLingui();
  const list = useId();
  const [q, setQ] = useState("");
  const [found, setFound] = useState<Picked[]>();
  const [at, setAt] = useState(0);
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!open || value) return;
    let current = true;
    const wait = window.setTimeout(() => {
      api.list({ q: q.trim() }, 0, 8).then(
        (p) => {
          if (!current) return;
          setFound(p.customers);
          setAt(0);
        },
        () => undefined, // the next key tries again
      );
    }, q ? 200 : 0);
    return () => {
      current = false;
      window.clearTimeout(wait);
    };
  }, [q, open, value]);
  if (value) {
    return (
      <div className="input picked">
        <span>{value.name}</span>
        <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Choose another customer`} onClick={() => onChange(undefined)}>
          <X className="ic" />
        </button>
      </div>
    );
  }
  const pick = (c: Picked) => {
    onChange({ id: c.id, name: c.name });
    setOpen(false);
    setQ("");
  };
  const shown = open && found;
  return (
    <div className="pick">
      <input
        id={id}
        className="input"
        role="combobox"
        aria-expanded={Boolean(shown)}
        aria-controls={list}
        aria-activedescendant={shown && found[at] ? `${list}-${at}` : undefined}
        autoComplete="off"
        autoFocus={autoFocus}
        required
        placeholder={t`Write a name`}
        value={q}
        onFocus={() => setOpen(true)}
        onBlur={() => setOpen(false)}
        onChange={(e) => {
          setQ(e.target.value);
          setOpen(true);
        }}
        onKeyDown={(e) => {
          if (!shown) return;
          if (e.key === "ArrowDown") setAt((i) => Math.min(i + 1, found.length - 1));
          else if (e.key === "ArrowUp") setAt((i) => Math.max(i - 1, 0));
          else if (e.key === "Enter" && found[at]) pick(found[at]);
          else if (e.key === "Escape") setOpen(false);
          else return;
          e.preventDefault();
          e.stopPropagation();
        }}
      />
      {shown && (
        <div className="pick-list" id={list} role="listbox" aria-label={t`Customers`}>
          {found.map((c, i) => (
            // On mouse down, before the input loses focus and closes the list.
            <div
              key={c.id}
              id={`${list}-${i}`}
              role="option"
              aria-selected={i === at}
              className={i === at ? "on" : ""}
              onMouseDown={(e) => {
                e.preventDefault();
                pick(c);
              }}
            >
              {c.name}
            </div>
          ))}
          {!found.length && <div className="muted">{t`No customers match`}</div>}
        </div>
      )}
    </div>
  );
}
