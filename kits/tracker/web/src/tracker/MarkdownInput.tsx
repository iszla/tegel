import { useEffect, useRef, useState } from "react";
import { useLingui } from "@lingui/react/macro";
import { api, type Person } from "./api";
import { Avatar } from "./bits";
import { remember } from "./people";

// MarkdownInput is a textarea for the tracker's markdown. Typing @ and a
// name offers people; picking one inserts the mention token
// @[Name](user:id), which the server renders and notifies. Ctrl/Cmd+Enter
// submits, Escape cancels.
export function MarkdownInput(props: {
  value: string;
  onChange: (v: string) => void;
  onSubmit?: () => void;
  onCancel?: () => void;
  rows?: number;
  autoFocus?: boolean;
  placeholder?: string;
}) {
  const { t } = useLingui();
  const { value, onChange, onSubmit, onCancel, rows = 4, autoFocus, placeholder } = props;
  const box = useRef<HTMLTextAreaElement>(null);
  const [query, setQuery] = useState<{ at: number; q: string } | null>(null);
  const [found, setFound] = useState<Person[]>([]);
  const [pick, setPick] = useState(0);

  useEffect(() => {
    if (!query) return;
    let live = true;
    const x = window.setTimeout(async () => {
      const people = await api.people(query.q).catch(() => []);
      remember(people);
      if (live) {
        setFound(people.slice(0, 6));
        setPick(0);
      }
    }, 100);
    return () => {
      live = false;
      window.clearTimeout(x);
    };
  }, [query]);

  // track finds an @word ending at the caret.
  const track = (el: HTMLTextAreaElement) => {
    const upTo = el.value.slice(0, el.selectionStart);
    const m = /(^|\s)@([\p{L}\p{N}._-]{0,30})$/u.exec(upTo);
    setQuery(m ? { at: upTo.length - m[2].length - 1, q: m[2] } : null);
  };

  const insert = (p: Person) => {
    const el = box.current;
    if (!el || !query) return;
    const token = `@[${p.name.replace(/[[\]]/g, "")}](user:${p.id}) `;
    const next = value.slice(0, query.at) + token + value.slice(el.selectionStart);
    onChange(next);
    setQuery(null);
    const caret = query.at + token.length;
    requestAnimationFrame(() => {
      el.focus();
      el.setSelectionRange(caret, caret);
    });
  };

  return (
    <div className="md-input">
      <textarea
        ref={box}
        className="input"
        value={value}
        rows={rows}
        autoFocus={autoFocus}
        placeholder={placeholder}
        aria-label={placeholder ?? t`Markdown`}
        onChange={(e) => {
          onChange(e.target.value);
          track(e.target);
        }}
        onClick={(e) => track(e.currentTarget)}
        onBlur={() => window.setTimeout(() => setQuery(null), 150)}
        onKeyDown={(e) => {
          if (query && found.length) {
            if (e.key === "ArrowDown") return (e.preventDefault(), setPick((i) => Math.min(i + 1, found.length - 1)));
            if (e.key === "ArrowUp") return (e.preventDefault(), setPick((i) => Math.max(i - 1, 0)));
            if (e.key === "Enter" || e.key === "Tab") return (e.preventDefault(), insert(found[pick]));
            if (e.key === "Escape") return (e.preventDefault(), e.stopPropagation(), setQuery(null));
          }
          if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && onSubmit) {
            e.preventDefault();
            onSubmit();
          } else if (e.key === "Escape" && onCancel) {
            e.stopPropagation();
            onCancel();
          }
        }}
      />
      {query && found.length > 0 && (
        <div className="menu" role="listbox" aria-label={t`People`}>
          <ul>
            {found.map((p, i) => (
              <li key={p.id} role="option" aria-selected={i === pick} className={i === pick ? "on" : ""} onMouseDown={(e) => (e.preventDefault(), insert(p))}>
                <Avatar id={p.id} name={p.name} />
                <span className="menu-label">{p.name}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
