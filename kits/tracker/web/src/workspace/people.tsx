import { useLingui } from "@lingui/react/macro";
import { api } from "./api";
import { useWorkspace } from "./context";
import { useLoad } from "./ui";

// useMembers is the company's people, and name finds one by id.
export function useMembers() {
  const { t } = useLingui();
  const { data } = useLoad(api.members);
  const members = data ?? [];
  return { members, name: (id: string) => (data ? members.find((m) => m.id === id)?.name || t`Former user` : "") };
}

// MemberSelect chooses a member, or nobody when none has a text.
export function MemberSelect({ id, name, value, label, none, onChange }: { id?: string; name?: string; value: string; label?: string; none?: string; onChange: (id: string) => void }) {
  const { me } = useWorkspace();
  const { members, name: nameOf } = useMembers();
  const others = members.filter((m) => m.id !== me.id && m.name);
  return (
    <select id={id} name={name} aria-label={label} className="input" value={value} onChange={(e) => onChange(e.target.value)}>
      {none && <option value="">{none}</option>}
      <option value={me.id}>{me.name}</option>
      {others.map((m) => (
        <option key={m.id} value={m.id}>
          {m.name}
        </option>
      ))}
      {value && value !== me.id && !others.some((m) => m.id === value) && <option value={value}>{nameOf(value)}</option>}
    </select>
  );
}
