import { useState } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { Bot, Check, Copy, Trash2 } from "lucide-react";
import { api, type Assistant } from "./api";
import { useWorkspace } from "./context";
import { useFormat } from "./format";
import { Choice, Dialog, Failure, Field, FormDialog, useLoad } from "./ui";

// Assistants is the settings section for what AI assistants a person has
// connected, each with a key of its own.
export function Assistants() {
  const { t } = useLingui();
  const f = useFormat();
  const { data, error, reload } = useLoad(api.assistants);
  const [adding, setAdding] = useState(false);
  const [made, setMade] = useState<{ name: string; key: string }>();
  const [removing, setRemoving] = useState<Assistant>();
  const about = (a: Assistant) => [
    a.writes ? t`Looks and changes` : t`Only looks`,
    a.used ? t`used ${f.shortDate(new Date(a.used))}` : t`never used`,
    ...(a.expires ? [new Date(a.expires) < new Date() ? t`stopped working ${f.shortDate(new Date(a.expires))}` : t`works until ${f.shortDate(new Date(a.expires))}`] : []),
  ];
  return (
    <div className="stack">
      <div>
        <h2>
          <Trans>AI assistants</Trans>
        </h2>
        <p className="help">
          <Trans>
            Let an assistant such as Claude find things here and write for you. It sees what you see, and what it changes is written down as yours. The last step, such as sending
            something to a customer, stays with you.
          </Trans>
        </p>
      </div>
      {!!data?.length && (
        <div className="list">
          {data.map((a) => (
            <div className="row" key={a.id}>
              <Bot className="ic muted" />
              <span className="what">
                <span className="title">{a.name}</span>
                <span className="under">
                  {about(a).map((x) => (
                    <span key={x}>{x}</span>
                  ))}
                </span>
              </span>
              <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Remove ${a.name}`} onClick={() => setRemoving(a)}>
                <Trash2 className="ic" />
              </button>
            </div>
          ))}
        </div>
      )}
      <Failure>{error}</Failure>
      <div>
        <button type="button" className="btn" onClick={() => setAdding(true)}>
          <Bot className="ic" />
          <Trans>Connect an assistant</Trans>
        </button>
      </div>
      {adding && (
        <Connect
          onClose={() => setAdding(false)}
          onMade={async (name, key) => {
            setMade({ name, key });
            await reload();
          }}
        />
      )}
      {made && <HowToConnect name={made.name} secret={made.key} onClose={() => setMade(undefined)} />}
      {removing && (
        <FormDialog
          title={t`Remove ${removing.name}?`}
          action={<Trans>Remove</Trans>}
          onClose={() => setRemoving(undefined)}
          onSave={async () => {
            await api.removeAssistant(removing.id);
            await reload();
          }}
        >
          <p>
            <Trans>Its key stops working at once. What it has written stays.</Trans>
          </p>
        </FormDialog>
      )}
    </div>
  );
}

function Connect({ onClose, onMade }: { onClose: () => void; onMade: (name: string, key: string) => Promise<void> }) {
  const { t } = useLingui();
  const [may, setMay] = useState<"look" | "change">("look");
  return (
    <FormDialog
      title={t`Connect an assistant`}
      action={<Trans>Make a key</Trans>}
      onClose={onClose}
      onSave={async (form) => {
        const name = String(form.get("name")).trim();
        const { key } = await api.addAssistant({ name, writes: may === "change", days: Number(form.get("days")) });
        await onMade(name, key);
      }}
    >
      <Field label={t`Name`} help={t`So that you know it in the list.`}>
        {(id) => <input id={id} className="input" name="name" defaultValue="Claude" maxLength={100} autoFocus required />}
      </Field>
      <div className="field">
        <span className="label">
          <Trans>It may</Trans>
        </span>
        <div>
          <Choice
            label={t`It may`}
            value={may}
            options={[
              ["look", t`Only look`],
              ["change", t`Look and change`],
            ]}
            onChange={setMay}
          />
        </div>
        <span className="help">
          {may === "look" ? <Trans>It answers questions about what is here.</Trans> : <Trans>It can also add and change things, as far as you may yourself.</Trans>}
        </span>
      </div>
      <Field label={t`The key works for`}>
        {(id) => (
          <select id={id} className="input" name="days" defaultValue="90">
            <option value="30">{t`30 days`}</option>
            <option value="90">{t`90 days`}</option>
            <option value="365">{t`A year`}</option>
            <option value="0">{t`Until I remove it`}</option>
          </select>
        )}
      </Field>
    </FormDialog>
  );
}

// slug is a company's id as a name for the server in the assistant's
// settings.
const slug = (s: string) => s.toLowerCase().replace(/[^a-z0-9-]+/g, "-") || "workspace";

function HowToConnect({ name, secret, onClose }: { name: string; secret: string; onClose: () => void }) {
  const { t } = useLingui();
  const { me } = useWorkspace();
  const command = `claude mcp add --transport http ${slug(me.company.id)} ${api.assistantUrl} --header "Authorization: Bearer ${secret}"`;
  return (
    <Dialog title={t`Connect ${name}`} wide onClose={onClose}>
      <div className="dialog-body">
        <p>
          <Trans>The key is only shown now. Whoever has it can use it as you do, so keep it to yourself.</Trans>
        </p>
        <Copied label={t`For Claude Code, run this in a terminal`} value={command} tall />
        <h3>
          <Trans>For another assistant</Trans>
        </h3>
        <p className="help">
          <Trans>Choose a remote MCP server (HTTP) in its settings, with this address and the key as a bearer token.</Trans>
        </p>
        <Copied label={t`Address`} value={api.assistantUrl} />
        <Copied label={t`Key`} value={secret} />
      </div>
      <footer>
        <button type="button" className="btn btn-primary" onClick={onClose}>
          <Trans>Done</Trans>
        </button>
      </footer>
    </Dialog>
  );
}

// Copied is a text to copy, not to change.
function Copied({ label, value, tall }: { label: string; value: string; tall?: boolean }) {
  const { t } = useLingui();
  const [copied, setCopied] = useState(false);
  const copy = () => void navigator.clipboard.writeText(value).then(() => setCopied(true));
  return (
    <Field label={label}>
      {(id) => (
        <div className="copied">
          {tall ? (
            <textarea id={id} className="input" readOnly rows={4} value={value} onFocus={(e) => e.target.select()} />
          ) : (
            <input id={id} className="input" readOnly value={value} onFocus={(e) => e.target.select()} />
          )}
          <button type="button" className="btn btn-icon" aria-label={t`Copy ${label}`} onClick={copy}>
            {copied ? <Check className="ic" /> : <Copy className="ic" />}
          </button>
        </div>
      )}
    </Field>
  );
}
