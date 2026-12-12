import { useEffect, useState, type DragEvent } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { ArrowDown, ArrowUp, GripVertical, Pencil, Plus, Trash2, Webhook } from "lucide-react";
import { Choice, Dialog, Failure, Field, FormDialog, languageName, useLoad, useToast, useWorkspace } from "../workspace";
import { api, type Hook, type Stage, type Template } from "./api";

// Stages is the settings section for the steps of a deal.
export function Stages() {
  const { t } = useLingui();
  const toast = useToast();
  const { data, error, reload } = useLoad(api.setup);
  const [stages, setStages] = useState<(Stage & { key: string })[]>();
  const [problem, setProblem] = useState("");
  const [dragged, setDragged] = useState<number>();
  useEffect(() => setStages(data?.stages.map((s) => ({ ...s, key: s.id }))), [data]);
  if (!stages) return <Failure>{error}</Failure>;
  const change = (i: number, c: Partial<Stage>) => setStages(stages.map((s, n) => (n === i ? { ...s, ...c } : s)));
  const move = (from: number, to: number) => {
    const next = [...stages];
    next.splice(to, 0, ...next.splice(from, 1));
    setStages(next);
  };
  return (
    <form
      className="stack"
      onSubmit={(e) => {
        e.preventDefault();
        setProblem("");
        api.setStages(stages.map(({ key: _, ...s }) => s)).then(
          () => {
            toast(t`Saved`);
            void reload();
          },
          (err) => setProblem(err.message),
        );
      }}
    >
      <div>
        <h2>
          <Trans>Deal stages</Trans>
        </h2>
        <p className="help">
          <Trans>The columns of the board. The probability is used for expected income. A stage with open deals can't be removed.</Trans>
        </p>
      </div>
      <div className="list">
        {stages.map((s, i) => (
          <div
            key={s.key}
            className="row"
            onDragOver={(e: DragEvent) => {
              if (dragged === undefined) return;
              e.preventDefault();
              if (dragged !== i) {
                move(dragged, i);
                setDragged(i);
              }
            }}
          >
            <span className="grip desk-only" draggable onDragStart={() => setDragged(i)} onDragEnd={() => setDragged(undefined)} aria-hidden="true">
              <GripVertical className="ic" />
            </span>
            <input className="input" aria-label={t`Name`} value={s.name} maxLength={40} required onChange={(e) => change(i, { name: e.target.value })} />
            <span className="percent">
              <input className="input num" type="number" min={0} max={100} required aria-label={t`Probability, percent`} value={s.probability} onChange={(e) => change(i, { probability: e.target.valueAsNumber || 0 })} />%
            </span>
            <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Move ${s.name} up`} disabled={i === 0} onClick={() => move(i, i - 1)}>
              <ArrowUp className="ic" />
            </button>
            <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Move ${s.name} down`} disabled={i === stages.length - 1} onClick={() => move(i, i + 1)}>
              <ArrowDown className="ic" />
            </button>
            <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Remove ${s.name}`} disabled={stages.length === 1} onClick={() => setStages(stages.filter((_, n) => n !== i))}>
              <Trash2 className="ic" />
            </button>
          </div>
        ))}
      </div>
      <Failure>{problem}</Failure>
      <div className="actions">
        <button type="submit" className="btn btn-primary">
          <Trans>Save</Trans>
        </button>
        <button type="button" className="btn" disabled={stages.length >= 12} onClick={() => setStages([...stages, { id: "", key: crypto.getRandomValues(new Uint32Array(1)).join(), name: "", probability: 50 }])}>
          <Plus className="ic" />
          <Trans>Add a stage</Trans>
        </button>
      </div>
    </form>
  );
}

// Templates is the settings section for texts to email.
export function Templates() {
  const { t } = useLingui();
  const toast = useToast();
  const { data, error, reload } = useLoad(api.templates);
  const [editing, setEditing] = useState<{ at: number; template: Template }>();
  const [removing, setRemoving] = useState<number>();
  if (!data) return <Failure>{error}</Failure>;
  const save = async (next: Template[]) => {
    await api.setTemplates(next);
    await reload();
    toast(t`Saved`);
  };
  return (
    <div className="stack">
      <div>
        <h2>
          <Trans>Email templates</Trans>
        </h2>
        <p className="help">
          <Trans>Texts to start from when you email a customer, in the customer's language.</Trans>
        </p>
      </div>
      {data.length > 0 && (
        <div className="list">
          {data.map((x, i) => (
            <div key={x.id} className="row">
              <span className="title">
                {x.name}
                <span className="under">{Object.keys(x.texts).map(languageName).join(", ")}</span>
              </span>
              <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Change ${x.name}`} onClick={() => setEditing({ at: i, template: x })}>
                <Pencil className="ic" />
              </button>
              <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Remove ${x.name}`} onClick={() => setRemoving(i)}>
                <Trash2 className="ic" />
              </button>
            </div>
          ))}
        </div>
      )}
      <div>
        <button type="button" className="btn" onClick={() => setEditing({ at: data.length, template: { name: "", texts: {} } })}>
          <Plus className="ic" />
          <Trans>Add a template</Trans>
        </button>
      </div>
      {editing && <TemplateDialog template={editing.template} onClose={() => setEditing(undefined)} onSave={(x) => save(Object.assign([...data], { [editing.at]: x }))} />}
      {removing !== undefined && (
        <FormDialog danger title={t`Remove ${data[removing].name}?`} action={<Trans>Remove</Trans>} onClose={() => setRemoving(undefined)} onSave={() => save(data.filter((_, i) => i !== removing))}>
          <p>
            <Trans>Email that has been sent isn't affected.</Trans>
          </p>
        </FormDialog>
      )}
    </div>
  );
}

function TemplateDialog({ template, onClose, onSave }: { template: Template; onClose: () => void; onSave: (t: Template) => Promise<void> }) {
  const { t } = useLingui();
  const { me } = useWorkspace();
  const [lang, setLang] = useState(me.companyLanguage || me.language);
  const [texts, setTexts] = useState(template.texts);
  const words = texts[lang] ?? { subject: "", text: "" };
  const change = (c: Partial<typeof words>) => setTexts({ ...texts, [lang]: { ...words, ...c } });
  return (
    <FormDialog wide title={template.name || t`New template`} onClose={onClose} onSave={(form) => onSave({ ...template, name: String(form.get("name")), texts })}>
      <Field label={t`Name`}>{(id) => <input id={id} className="input" name="name" defaultValue={template.name} maxLength={80} required autoFocus autoComplete="off" />}</Field>
      <Choice label={t`Language`} value={lang} options={me.languages.map((l): [string, string] => [l, languageName(l)])} onChange={setLang} />
      <Field label={t`Subject`}>{(id) => <input id={id} className="input" value={words.subject} maxLength={200} onChange={(e) => change({ subject: e.target.value })} autoComplete="off" />}</Field>
      <Field label={t`Text`} help={t`These are filled in: ${"{contact}"} with the first name of who it is to, ${"{customer}"} and ${"{me}"}.`}>
        {(id) => <textarea id={id} className="input" rows={9} value={words.text} maxLength={20_000} onChange={(e) => change({ text: e.target.value })} />}
      </Field>
    </FormDialog>
  );
}

// Webhooks is the settings section for telling other systems about events.
export function Webhooks() {
  const { t } = useLingui();
  const { data, error, reload } = useLoad(api.hooks);
  const kinds: Record<string, string> = { "deal.*": t`Deals`, "followup.*": t`Follow-ups`, "activity.*": t`Notes, calls, meetings and email`, "customer.*": t`Customers` };
  const events = (kind: string) => kinds[kind] ?? kind;
  const [adding, setAdding] = useState(false);
  const [secret, setSecret] = useState("");
  const [removing, setRemoving] = useState<Hook>();
  if (!data) return <Failure>{error}</Failure>;
  return (
    <div className="stack">
      <div>
        <h2>
          <Trans>Webhooks</Trans>
        </h2>
        <p className="help">
          <Trans>Tell another system when something happens, such as a deal being won.</Trans>
        </p>
      </div>
      {data.length > 0 && (
        <div className="list">
          {data.map((h) => (
            <div key={h.id} className="row">
              <span className="ci">
                <Webhook className="ic" />
              </span>
              <span className="title">
                {h.url}
                <span className="under">{h.events.map(events).join(", ")}</span>
              </span>
              {!h.enabled && (
                <span className="late sm">
                  <Trans>Stopped: it didn't answer</Trans>
                </span>
              )}
              <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Remove ${h.url}`} onClick={() => setRemoving(h)}>
                <Trash2 className="ic" />
              </button>
            </div>
          ))}
        </div>
      )}
      <div>
        <button type="button" className="btn" onClick={() => setAdding(true)}>
          <Plus className="ic" />
          <Trans>Add a webhook</Trans>
        </button>
      </div>
      {adding && (
        <FormDialog
          title={t`New webhook`}
          onClose={() => setAdding(false)}
          onSave={async (form) => {
            const chosen = form.getAll("events").map(String);
            if (!chosen.length) throw new Error(t`Choose at least one.`);
            const made = await api.addHook({ url: String(form.get("url")).trim(), events: chosen });
            await reload();
            setSecret(made.secret);
          }}
        >
          <Field label={t`Address`}>{(id) => <input id={id} className="input" name="url" type="url" placeholder="https://" required autoFocus autoComplete="off" />}</Field>
          <fieldset className="reasons">
            <legend className="label">
              <Trans>Tell it about</Trans>
            </legend>
            {Object.keys(kinds).map((kind) => (
              <label key={kind} className="check">
                <input type="checkbox" name="events" value={kind} defaultChecked={kind === "deal.*"} />
                {events(kind)}
              </label>
            ))}
          </fieldset>
        </FormDialog>
      )}
      {secret && (
        <Dialog title={t`The webhook's secret`} onClose={() => setSecret("")}>
          <div className="dialog-body">
            <p>
              <Trans>The receiver uses it to check that a message is from here. Copy it now; it isn't shown again.</Trans>
            </p>
            <input className="input" readOnly aria-label={t`The webhook's secret`} value={secret} onFocus={(e) => e.target.select()} autoFocus />
          </div>
        </Dialog>
      )}
      {removing && (
        <FormDialog
          danger
          title={t`Remove the webhook?`}
          action={<Trans>Remove</Trans>}
          onClose={() => setRemoving(undefined)}
          onSave={async () => {
            await api.deleteHook(removing.id);
            await reload();
          }}
        >
          <p>{removing.url}</p>
        </FormDialog>
      )}
    </div>
  );
}
