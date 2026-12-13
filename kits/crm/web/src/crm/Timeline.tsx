import { useEffect, useRef, useState, type ReactNode } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { ArrowRight, Ellipsis, File as FileIcon, Mail, Paperclip, Pencil, Phone, StickyNote, Trash2, Users } from "lucide-react";
import type { Picked } from "../customers";
import { Choice, daysFromNow, Failure, Field, FormDialog, link, Menu, useFormat, useLive, useLoad, useMembers, useToast, useWorkspace } from "../workspace";
import { api, fileUrl, TOPIC, type Entry } from "./api";
import { useReason } from "./DealForm";

const icons = { note: StickyNote, call: Phone, meeting: Users, file: Paperclip, email: Mail, change: ArrowRight };

// Timeline is what was written and what happened about a customer, or one
// of their deals, the latest first.
export function Timeline({ customer, deal }: { customer: Picked; deal?: string }) {
  const { t } = useLingui();
  const { can } = useWorkspace();
  const [written, setWritten] = useState(false);
  const [limit, setLimit] = useState(20);
  const about = deal ? { deal } : { customer: customer.id };
  const { data, error, reload } = useLoad(() => api.entries({ ...about, written, limit }), `${customer.id} ${deal} ${written} ${limit}`);
  useLive(TOPIC, () => void reload());
  return (
    <>
      {can("crm.edit") && <Write customer={customer} deal={deal} onSaved={() => void reload()} />}
      <div className="toolbar">
        <Choice
          label={t`Which`}
          value={written ? "written" : ""}
          options={[
            ["", t({ message: "Everything", context: "the whole timeline" })],
            ["written", t`Written and sent`],
          ]}
          onChange={(v) => setWritten(v === "written")}
        />
      </div>
      <Failure>{error}</Failure>
      <ol className="timeline">
        {data?.entries.map((e) => (
          <Item key={e.id} entry={e} showDeal={!deal} changed={() => void reload()} />
        ))}
      </ol>
      {data?.next && <More limit={limit} onMore={() => setLimit(limit + 40)} about={about} written={written} after={data.next} />}
    </>
  );
}

// More fetches longer pages while the API allows it, then page by page.
function More({ limit, onMore, about, written, after }: { limit: number; onMore: () => void; about: { customer?: string; deal?: string }; written: boolean; after: string }) {
  const [older, setOlder] = useState<Entry[]>([]);
  const [next, setNext] = useState<string>();
  const [error, setError] = useState("");
  useEffect(() => {
    setOlder([]);
    setNext(undefined);
  }, [after]);
  const from = next ?? after;
  return (
    <>
      <ol className="timeline">
        {older.map((e) => (
          <Item key={e.id} entry={e} showDeal={!about.deal} />
        ))}
      </ol>
      <Failure>{error}</Failure>
      {from && (
        <button
          type="button"
          className="btn"
          onClick={() => {
            if (limit < 100) return onMore();
            api.entries({ ...about, written, after: from, limit: 100 }).then(
              (p) => {
                setOlder((o) => [...o, ...p.entries]);
                setNext(p.next);
              },
              (e) => setError(e.message),
            );
          }}
        >
          <Trans>Show more</Trans>
        </button>
      )}
    </>
  );
}

function Write({ customer, deal, onSaved }: { customer: Picked; deal?: string; onSaved: () => void }) {
  const { t } = useLingui();
  const [kind, setKind] = useState<"note" | "call" | "meeting" | "file">("note");
  const [text, setText] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [over, setOver] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const pick = useRef<HTMLInputElement>(null);
  async function save() {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      if (files.length) await api.upload(files, { customer: customer.id, deal, text });
      else await api.write({ customer: customer.id, deal, kind: kind === "file" ? "note" : kind, text });
      setText("");
      setFiles([]);
      setKind("note");
      onSaved();
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(false);
  }
  const hint = { note: t`Write a note…`, call: t`What was said?`, meeting: t`What was decided?`, file: t`About the files (optional)` }[kind];
  return (
    <form
      className={over ? "write over" : "write"}
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
      onDragOver={(e) => {
        if (!e.dataTransfer.types.includes("Files")) return;
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => {
        setOver(false);
        if (!e.dataTransfer.files.length) return;
        e.preventDefault();
        setKind("file");
        setFiles([...e.dataTransfer.files]);
      }}
    >
      <Choice
        label={t`What to write`}
        value={kind}
        options={[
          ["note", t`Note`],
          ["call", t`Call`],
          ["meeting", t`Meeting`],
          ["file", t`File`],
        ]}
        onChange={(k) => {
          setKind(k);
          if (k === "file") pick.current?.click();
          else setFiles([]);
        }}
      />
      <input ref={pick} type="file" multiple hidden onChange={(e) => setFiles([...(e.target.files ?? [])])} />
      {kind === "file" && (
        <div className="picked-files">
          {files.map((f, i) => (
            <span key={i} className="tag">
              {f.name}
            </span>
          ))}
          <button type="button" className="link" onClick={() => pick.current?.click()}>
            {files.length ? <Trans>Choose others</Trans> : <Trans>Choose files, or drop them here</Trans>}
          </button>
        </div>
      )}
      <textarea
        className="input"
        rows={2}
        aria-label={hint}
        placeholder={hint}
        value={text}
        maxLength={20_000}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) void save();
        }}
      />
      <Failure>{error}</Failure>
      {(text.trim() || kind === "file") && (
        <div className="write-foot">
          <button type="submit" className="btn btn-primary" disabled={busy || (kind === "file" && !files.length)}>
            <Trans>Save</Trans>
          </button>
        </div>
      )}
    </form>
  );
}

// useHappened puts an entry in a sentence, with who did it first.
function useHappened() {
  const { t } = useLingui();
  const f = useFormat();
  const reason = useReason();
  const money = (s = "") => {
    const [value, currency] = s.split(" ");
    return currency ? f.money(Number(value), currency) : s;
  };
  return (e: Entry, who: string): ReactNode => {
    const { what, deal, from, to, automation } = e.data;
    // What an automation did, it did in its owner's name.
    const name = automation ? <Trans>The automation {<b>{automation}</b>}</Trans> : <b>{who}</b>;
    if (e.kind !== "change")
      return {
        note: <Trans>{name} wrote</Trans>,
        call: <Trans>{name} called</Trans>,
        meeting: <Trans>{name} had a meeting</Trans>,
        file: <Trans>{name} added files</Trans>,
        email: <Trans>{name} emailed {e.data.to}</Trans>,
      }[e.kind];
    switch (what) {
      case "deal_created":
        return <Trans>{name} added the deal {deal}</Trans>;
      case "deal_deleted":
        return <Trans>{name} deleted the deal {deal}</Trans>;
      case "stage":
        return <Trans>{name} moved {deal} from {from} to {to}</Trans>;
      case "reopened":
        return <Trans>{name} opened {deal} again, in {to}</Trans>;
      case "won":
        return <Trans>{name} won {deal}</Trans>;
      case "lost":
        return <Trans>{name} lost {deal}: {reason(e.data.reason)}</Trans>;
      case "value":
        return <Trans>{name} changed the value of {deal} from {money(from)} to {money(to)}</Trans>;
      case "customer_created":
        return <Trans>{name} added the customer</Trans>;
      case "customer_archived":
        return <Trans>{name} archived the customer</Trans>;
      case "customer_restored":
        return <Trans>{name} brought the customer back</Trans>;
    }
    return <>{name}: {t`something changed`}</>;
  };
}

// Item is an entry. where shows the customer, for lists about several.
export function Item({ entry: e, showDeal, where, changed }: { entry: Entry; showDeal?: boolean; where?: boolean; changed?: () => void }) {
  const { t } = useLingui();
  const f = useFormat();
  const toast = useToast();
  const { me, can } = useWorkspace();
  const { name } = useMembers();
  const happened = useHappened();
  const [open, setOpen] = useState<"edit" | "delete">();
  const Icon = icons[e.kind];
  const time = (
    <time className="muted sm" dateTime={e.at} title={`${f.date(e.at)} ${f.time(e.at)}`}>
      {daysFromNow(e.at) > -2 ? f.ago(e.at) : f.shortDate(e.at)} {f.time(e.at)}
    </time>
  );
  const mine = changed && e.kind !== "change" && can("crm.edit") && (e.author === me.id || can("workspace.admin"));
  return (
    <li className={e.kind === "change" ? "entry small" : "entry"}>
      <span className="ci">
        <Icon className="ic" />
      </span>
      <div className="entry-in">
        <div className="entry-head">
          <span>{happened(e, name(e.author))}</span>
          {!where && time}
        </div>
        {where && (
          <span className="under">
            <a href={link(`customers/${e.customer}`)}>{e.customerName}</a>
            {time}
          </span>
        )}
        {e.kind === "email" && <b className="entry-subject">{e.data.subject}</b>}
        {e.text && <p className={where ? "entry-text clamp" : "entry-text"}>{e.text}</p>}
        {e.files.length > 0 && (
          <div className="files">
            {e.files.map((file) => (
              <a key={file.id} className="file" href={fileUrl(file.id)} target="_blank" rel="noreferrer">
                <FileIcon className="ic" />
                <span>{file.name}</span>
                <span className="muted sm">{f.size(file.size)}</span>
              </a>
            ))}
          </div>
        )}
        {showDeal && e.kind !== "change" && e.dealName && (
          <a className="link sm" href={link(`deals?deal=${e.deal}`)}>
            {e.dealName}
          </a>
        )}
        {e.mail === "queued" && (
          <span className="muted sm">
            <Trans>On its way</Trans>
          </span>
        )}
        {e.mail === "failed" && (
          <span className="late sm">
            <Trans>It couldn't be sent.</Trans>{" "}
            {mine && (
              <button type="button" className="link" onClick={() => void api.retryEmail(e.id).then(changed, (err) => toast(err.message))}>
                <Trans>Try again</Trans>
              </button>
            )}
          </span>
        )}
      </div>
      {mine && (
        <Menu className="btn btn-icon btn-ghost" label={t`More`} button={<Ellipsis className="ic" />}>
          {e.kind !== "email" && (
            <button type="button" onClick={() => setOpen("edit")}>
              <Pencil className="ic" />
              <Trans>Change</Trans>
            </button>
          )}
          <button type="button" onClick={() => setOpen("delete")}>
            <Trash2 className="ic" />
            <Trans>Delete</Trans>
          </button>
        </Menu>
      )}
      {open === "edit" && (
        <FormDialog
          title={t`Change text`}
          onClose={() => setOpen(undefined)}
          onSave={async (form) => {
            await api.rewrite(e.id, String(form.get("text")));
            changed?.();
          }}
        >
          <Field label={t`Text`}>{(id) => <textarea id={id} className="input" name="text" rows={6} defaultValue={e.text} maxLength={20_000} autoFocus />}</Field>
        </FormDialog>
      )}
      {open === "delete" && (
        <FormDialog
          danger
          title={t`Delete this from the timeline?`}
          action={<Trans>Delete</Trans>}
          onClose={() => setOpen(undefined)}
          onSave={async () => {
            await api.deleteEntry(e.id);
            changed?.();
          }}
        >
          <p>{e.kind === "email" ? <Trans>The email stays sent. Only the trace of it here is deleted.</Trans> : <Trans>It is gone for good, with any files.</Trans>}</p>
        </FormDialog>
      )}
    </li>
  );
}
