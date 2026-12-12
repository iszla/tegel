import { useState } from "react";
import { useLingui } from "@lingui/react/macro";
import { Picker, loadPeople } from "./Picker";

// PersonPicker is a button that opens a people search; "" is nobody.
export function PersonPicker({ value, label, onPick }: { value: string; label: string; onPick: (id: string) => void }) {
  const { t } = useLingui();
  const [open, setOpen] = useState(false);
  return (
    <span className="pick">
      <button type="button" className={value ? "val-btn" : "btn"} aria-expanded={open} onClick={() => setOpen(!open)}>
        {label || t`Nobody`}
      </button>
      {open && (
        <Picker
          choices={[]}
          load={async (q) => (await loadPeople(q)).filter((c) => value || c.id)}
          placeholder={t`Search people`}
          onClose={() => setOpen(false)}
          onPick={(id) => (setOpen(false), onPick(id))}
        />
      )}
    </span>
  );
}
