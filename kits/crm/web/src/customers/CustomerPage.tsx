import { useState, type ReactNode } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { Archive, ArchiveRestore, Building2, Download, Ellipsis, Pencil, Plus, Trash2, User } from "lucide-react";
import { Avatar, Empty, Failure, Field, FormDialog, Slot, go, languageName, Menu, PageHead, useCrumb, useFormat, useLoad, useMembers, useToast, useWorkspace } from "../workspace";
import { api, type Contact, type Customer } from "./api";
import { CustomerDialog } from "./CustomerForm";

export function CustomerPage({ params }: { params: Record<string, string> }) {
  const { id } = params;
  const { t } = useLingui();
  const { can } = useWorkspace();
  const toast = useToast();
  const { data: c, error, reload } = useLoad(() => api.get(id), id);
  const [open, setOpen] = useState<"edit" | "erase">();
  useCrumb(c?.name ?? "");
  if (error && !c) {
    return (
      <Empty title={<Trans>The customer can't be shown</Trans>}>
        <Failure>{error}</Failure>
      </Empty>
    );
  }
  if (!c) return null;
  const edit = can("customers.edit");
  const erase = can("customers.erase");
  const archive = async (archived: boolean) => {
    try {
      await api.archive(id, archived);
      await reload();
      toast(archived ? t`Archived` : t`Back among your customers`, archived ? () => void archive(false) : undefined);
    } catch (e) {
      toast((e as Error).message);
    }
  };
  return (
    <>
      <div className="with-icon">
        <span className="ci big">{c.kind === "person" ? <User className="ic" /> : <Building2 className="ic" />}</span>
        <PageHead title={c.name} sub={[c.city, c.kind === "person" ? t({ message: "Person", context: "a kind of customer" }) : t`Company`].filter(Boolean).join(" · ")}>
          <Slot name="customer.actions" props={{ customer: c }} />
          {edit && (
            <button type="button" className="btn" onClick={() => setOpen("edit")}>
              <Pencil className="ic" />
              <Trans>Edit</Trans>
            </button>
          )}
          {(edit || erase) && (
            <Menu className="btn btn-icon btn-ghost" label={t`More`} button={<Ellipsis className="ic" />}>
              {edit && (
                <button type="button" onClick={() => void archive(!c.archived)}>
                  {c.archived ? <ArchiveRestore className="ic" /> : <Archive className="ic" />}
                  {c.archived ? <Trans>Bring back</Trans> : <Trans>Archive</Trans>}
                </button>
              )}
              {erase && (
                <button type="button" onClick={() => void download(c.id, "", toast)}>
                  <Download className="ic" />
                  <Trans>Download everything about them</Trans>
                </button>
              )}
              {erase && (
                <button type="button" onClick={() => setOpen("erase")}>
                  <Trash2 className="ic" />
                  <Trans>Erase</Trans>
                </button>
              )}
            </Menu>
          )}
        </PageHead>
      </div>
      {c.archived && (
        <div className="notice">
          <Trans>This customer is archived and left out of lists and searches.</Trans>
          {edit && (
            <button type="button" className="btn" onClick={() => void archive(false)}>
              <Trans>Bring back</Trans>
            </button>
          )}
        </div>
      )}
      <div className="record">
        <div>
          <Slot name="customer.main" props={{ customer: c }} />
          <Slot name="customer.end" props={{ customer: c }} />
        </div>
        <aside className="record-side">
          <Details customer={c} />
          <Contacts customer={c} edit={edit} erase={erase} reload={reload} />
        </aside>
      </div>
      {open === "edit" && <CustomerDialog customer={c} onClose={() => setOpen(undefined)} onSaved={reload} />}
      {open === "erase" && (
        <FormDialog
          danger
          title={t`Erase ${c.name}?`}
          action={<Trans>Erase</Trans>}
          onClose={() => setOpen(undefined)}
          onSave={async () => {
            await api.erase(c.id);
            toast(t`Erased`);
            go("customers");
          }}
        >
          <p>
            <Trans>The customer and everything about it is deleted for good. To only hide it, archive it instead.</Trans>
          </p>
        </FormDialog>
      )}
    </>
  );
}

// download saves everything held about a customer or a contact as a file,
// for the person it is about.
async function download(id: string, contact: string, toast: (text: string) => void) {
  try {
    const about = await api.about(id, contact);
    const url = URL.createObjectURL(new Blob([JSON.stringify(about, null, 2)], { type: "application/json" }));
    Object.assign(document.createElement("a"), { href: url, download: `${contact || id}.json` }).click();
    URL.revokeObjectURL(url);
  } catch (e) {
    toast((e as Error).message);
  }
}

function Details({ customer: c }: { customer: Customer }) {
  const { t } = useLingui();
  const f = useFormat();
  const { name } = useMembers();
  const { data: fields } = useLoad(api.fields);
  const row = (label: string, value: ReactNode) =>
    value ? (
      <>
        <dt>{label}</dt>
        <dd>{value}</dd>
      </>
    ) : null;
  const place = [c.address, [c.postcode, c.city].filter(Boolean).join(" "), c.country === "SE" ? "" : c.country].filter(Boolean).join("\n");
  return (
    <dl className="rail">
      {row(
        t`Responsible`,
        c.owner && (
          <span className="who">
            <Avatar id={c.owner} name={name(c.owner)} />
            {name(c.owner)}
          </span>
        ),
      )}
      {row(t`Email`, c.email && <a href={`mailto:${c.email}`}>{c.email}</a>)}
      {row(t`Phone`, c.phone && <a href={`tel:${c.phone.replace(/[^+\d]/g, "")}`}>{c.phone}</a>)}
      {row(
        t`Website`,
        c.website && (
          <a href={c.website} target="_blank" rel="noreferrer">
            {c.website.replace(/^https?:\/\//, "")}
          </a>
        ),
      )}
      {row(t`Address`, place)}
      {row(t`Company number`, c.number)}
      {row(t`VAT number`, c.vatNumber)}
      {row(t`Language`, c.language && languageName(c.language))}
      {row(
        t`Tags`,
        c.tags.length > 0 && (
          <span className="tags">
            {c.tags.map((tag) => (
              <span key={tag} className="tag">
                {tag}
              </span>
            ))}
          </span>
        ),
      )}
      {fields?.map((field) => {
        const v = c.values[field.id];
        return v ? (
          <div key={field.id} className="rail-own">
            <dt>{field.name}</dt>
            <dd>{field.kind === "number" ? f.number(Number(v)) : field.kind === "date" ? f.date(v) : v}</dd>
          </div>
        ) : null;
      })}
      {row(t`Added`, f.date(c.created))}
    </dl>
  );
}

function Contacts({ customer, edit, erase, reload }: { customer: Customer; edit: boolean; erase: boolean; reload: () => Promise<void> }) {
  const { t } = useLingui();
  const toast = useToast();
  const [editing, setEditing] = useState<Contact>();
  const [removing, setRemoving] = useState<Contact>();
  if (customer.kind === "person" && !customer.contacts.length) return null;
  return (
    <section>
      <div className="block-head">
        <h2>
          <Trans>Contact people</Trans>
        </h2>
        {edit && (
          <div className="actions">
            <button type="button" className="btn btn-ghost" onClick={() => setEditing({ name: "", title: "", email: "", phone: "" })}>
              <Plus className="ic" />
              <Trans>Add</Trans>
            </button>
          </div>
        )}
      </div>
      {customer.contacts.length > 0 ? (
        <div className="list">
          {customer.contacts.map((p) => (
            <div className="row" key={p.id}>
              <Avatar id={p.id ?? ""} name={p.name} large />
              <span className="title">
                {p.name}
                <span className="contact-line">
                  {p.title && <span>{p.title}</span>}
                  {p.email && <a href={`mailto:${p.email}`}>{p.email}</a>}
                  {p.phone && <a href={`tel:${p.phone.replace(/[^+\d]/g, "")}`}>{p.phone}</a>}
                </span>
              </span>
              {(edit || erase) && (
                <Menu className="btn btn-icon btn-ghost" label={t`More about ${p.name}`} button={<Ellipsis className="ic" />}>
                  {edit && (
                    <button type="button" onClick={() => setEditing(p)}>
                      <Pencil className="ic" />
                      <Trans>Edit</Trans>
                    </button>
                  )}
                  {erase && (
                    <button type="button" onClick={() => void download(customer.id, p.id ?? "", toast)}>
                      <Download className="ic" />
                      <Trans>Download everything about them</Trans>
                    </button>
                  )}
                  {edit && (
                    <button type="button" onClick={() => setRemoving(p)}>
                      <Trash2 className="ic" />
                      <Trans>Remove</Trans>
                    </button>
                  )}
                </Menu>
              )}
            </div>
          ))}
        </div>
      ) : (
        <p className="muted">
          <Trans>Nobody yet.</Trans>
        </p>
      )}
      {editing && (
        <FormDialog
          title={editing.id ? editing.name : t`New contact person`}
          onClose={() => setEditing(undefined)}
          onSave={async (form) => {
            const text = (k: string) => String(form.get(k) ?? "");
            await api.saveContact(customer.id, { id: editing.id, name: text("name"), title: text("title"), email: text("email"), phone: text("phone") });
            await reload();
          }}
        >
          <Field label={t`Name`}>{(id) => <input id={id} className="input" name="name" defaultValue={editing.name} maxLength={200} required autoFocus autoComplete="off" />}</Field>
          <Field label={t`Title or role`}>{(id) => <input id={id} className="input" name="title" defaultValue={editing.title} maxLength={200} autoComplete="off" />}</Field>
          <div className="two">
            <Field label={t`Email`}>{(id) => <input id={id} className="input" name="email" type="email" defaultValue={editing.email} autoComplete="off" />}</Field>
            <Field label={t`Phone`}>{(id) => <input id={id} className="input" name="phone" type="tel" defaultValue={editing.phone} autoComplete="off" />}</Field>
          </div>
        </FormDialog>
      )}
      {removing && (
        <FormDialog
          danger
          title={t`Remove ${removing.name}?`}
          action={<Trans>Remove</Trans>}
          onClose={() => setRemoving(undefined)}
          onSave={async () => {
            await api.eraseContact(customer.id, removing.id ?? "");
            await reload();
          }}
        >
          <p>
            <Trans>Their contact details are deleted for good.</Trans>
          </p>
        </FormDialog>
      )}
    </section>
  );
}
