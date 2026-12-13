import { useEffect, useState, type ReactNode } from "react";
import { plural } from "@lingui/core/macro";
import { Trans, useLingui } from "@lingui/react/macro";
import { ArrowRight, Bell, Check, Clock, Plus, Trash2, TriangleAlert, X, Zap, type LucideIcon } from "lucide-react";
import { api, type AutomationForm, type AutomationRule, type Run, type SavedRule } from "./api";
import { useCrumb, useToast, useWorkspace } from "./context";
import { daysFromNow, parseMoney, useFormat } from "./format";
import { go, link, useQuery } from "./nav";
import { useMembers } from "./people";
import { Dialog, Empty, Failure, Field, FormDialog, useLoad } from "./ui";

const HERE = "settings/automations";

type Condition = AutomationRule["conditions"][number];
type Action = AutomationRule["actions"][number];
type FormField = AutomationForm["subjects"][number]["fields"][number];
type Op = Condition["op"];

const low = (s: string) => s.charAt(0).toLowerCase() + s.slice(1);

// Amounts are stored in hundredths, whatever the currency.
const CENTS = "SEK";

// Automations is the settings section: the list, and the log next to it.
export function Automations({ rest }: { rest: string }) {
  const { t } = useLingui();
  const [creating, setCreating] = useState(false);
  const { data: form, error } = useLoad(api.automationForm);
  if (!form) return <Failure>{error}</Failure>;
  const tab = (path: string, label: ReactNode) => (
    <a href={link(path ? `${HERE}/${path}` : HERE)} className={rest === path ? "on" : ""} aria-current={rest === path ? "page" : undefined}>
      {label}
    </a>
  );
  return (
    <div>
      <nav className="tabline" aria-label={t`Automations`}>
        {tab("", <Trans>Automations</Trans>)}
        {tab("log", <Trans>Log</Trans>)}
        <button type="button" className="btn btn-primary" onClick={() => setCreating(true)}>
          <Plus className="ic" />
          <Trans>New automation</Trans>
        </button>
      </nav>
      {rest === "log" ? <Log /> : <Rules form={form} onNew={() => setCreating(true)} />}
      {creating && <Ideas form={form} onClose={() => setCreating(false)} />}
    </div>
  );
}

function useIcon() {
  const { areas } = useWorkspace();
  const icons: Record<string, LucideIcon> = Object.assign({ "workspace.notify": Bell }, ...areas.map((a) => a.actions));
  return (action?: string) => icons[action ?? ""] ?? Zap;
}

function Ideas({ form, onClose }: { form: AutomationForm; onClose: () => void }) {
  const { t } = useLingui();
  const icon = useIcon();
  return (
    <Dialog wide title={t`New automation`} onClose={onClose}>
      {form.ideas.map((idea, i) => {
        const Icon = icon(idea.rule.actions[0]?.type);
        return (
          <a key={idea.name} className="row idea" href={link(`${HERE}/new?idea=${i}`)}>
            <Icon className="ic" />
            <span className="what">
              <b>{idea.name}</b>
              <span>{idea.about}</span>
            </span>
          </a>
        );
      })}
      <a className="row idea" href={link(`${HERE}/new`)}>
        <Plus className="ic" />
        <span className="what">
          <b>
            <Trans>Start from an empty one</Trans>
          </b>
        </span>
      </a>
    </Dialog>
  );
}

function Rules({ form, onNew }: { form: AutomationForm; onNew: () => void }) {
  const { t } = useLingui();
  const toast = useToast();
  const words = useWords(form);
  const when = useWhen();
  const { data, error, reload } = useLoad(api.automations);
  const [problem, setProblem] = useState("");
  if (!data) return <Failure>{error}</Failure>;
  if (data.length === 0)
    return (
      <Empty title={<Trans>No automations yet</Trans>}>
        <Trans>Let reminders, email and other routine things happen by themselves.</Trans>
        <div>
          <button type="button" className="btn" onClick={onNew}>
            <Trans>See what it can do</Trans>
          </button>
        </div>
      </Empty>
    );
  const turn = (r: SavedRule, on: boolean) => {
    setProblem("");
    api.switchAutomation(r.id, on).then(
      () => {
        toast(on ? t`On` : t`Off. What was waiting is cancelled.`);
        void reload();
      },
      (e: Error) => setProblem(`${r.name}: ${e.message}`),
    );
  };
  return (
    <>
      <Failure>{problem}</Failure>
      <div className="list">
        {data.map((r) => (
          <div key={r.id} className="row rule">
            <input type="checkbox" role="switch" className="switch" checked={r.enabled} aria-label={r.name} onChange={(e) => turn(r, e.target.checked)} />
            <div className="what">
              <a className="name" href={link(`${HERE}/${r.id}`)}>
                {r.name}
              </a>
              <p>{words(r)}</p>
              <Warning rule={r} />
            </div>
            <span className="at">{r.latest ? t`Ran ${when(r.latest.created)}` : t`Never run`}</span>
          </div>
        ))}
      </div>
    </>
  );
}

function Warning({ rule: r }: { rule: SavedRule }) {
  const failed = r.latest?.status === "failed" ? r.latest.message : undefined;
  if (r.paused !== "limit" && failed === undefined) return null;
  return (
    <div className="problem">
      <TriangleAlert className="ic" />
      <span>{r.paused === "limit" ? <Trans>Paused: it ran too many times in an hour. Turn it on again when you have checked it.</Trans> : failed ? <Trans>Failed last time: {failed}</Trans> : <Trans>Failed last time</Trans>}</span>
    </div>
  );
}

// useWhen writes a moment briefly: the time today, else the date.
function useWhen() {
  const f = useFormat();
  return (at: string) => (daysFromNow(at) === 0 ? f.time(new Date(at)) : f.shortDate(new Date(at)));
}

function Log() {
  const { t } = useLingui();
  const [query, setQuery] = useQuery();
  const status = query.get("status") ?? "";
  const rule = query.get("rule") ?? "";
  const rules = useLoad(api.automations);
  const statuses = useStatuses();
  return (
    <>
      <div className="toolbar">
        <select className="input" aria-label={t`Result`} value={status} onChange={(e) => setQuery({ status: e.target.value })}>
          <option value="">{t`Everything`}</option>
          {Object.entries(statuses).map(([id, [name]]) => (
            <option key={id} value={id}>
              {name}
            </option>
          ))}
        </select>
        <select className="input" aria-label={t`Automation`} value={rule} onChange={(e) => setQuery({ rule: e.target.value })}>
          <option value="">{t`All automations`}</option>
          {rules.data?.map((r) => (
            <option key={r.id} value={r.id}>
              {r.name}
            </option>
          ))}
        </select>
      </div>
      <Runs key={`${status} ${rule}`} status={status as Run["status"]} rule={rule} />
    </>
  );
}

function Runs({ status, rule, brief }: { status?: Run["status"]; rule: string; brief?: boolean }) {
  const [runs, setRuns] = useState<Run[]>();
  const [more, setMore] = useState(false);
  const [error, setError] = useState("");
  const load = (before?: Run) =>
    api.automationRuns({ status: status || undefined, rule: rule || undefined, before: before?.id }).then(
      (page) => {
        setRuns((had) => [...((before && had) || []), ...page]);
        setMore(page.length === 50);
      },
      (e: Error) => setError(e.message),
    );
  useEffect(() => void load(), []);
  if (!runs) return <Failure>{error}</Failure>;
  if (runs.length === 0)
    return brief ? null : (
      <Empty title={<Trans>Nothing here</Trans>}>
        <Trans>What the automations do is shown here.</Trans>
      </Empty>
    );
  return (
    <section>
      {brief && (
        <div className="block-head">
          <h2>
            <Trans>Latest</Trans>
          </h2>
        </div>
      )}
      <div className="list">
        {(brief ? runs.slice(0, 10) : runs).map((r) => (
          <RunRow key={r.id} run={r} brief={brief} />
        ))}
      </div>
      {!brief && more && (
        <div className="pages">
          <span />
          <button type="button" className="btn" onClick={() => void load(runs[runs.length - 1])}>
            <Trans>Show more</Trans>
          </button>
        </div>
      )}
      <Failure>{error}</Failure>
    </section>
  );
}

function useStatuses(): Record<Run["status"], [string, LucideIcon]> {
  const { t } = useLingui();
  return { done: [t`Done`, Check], waiting: [t`Waiting`, Clock], skipped: [t`Skipped`, ArrowRight], failed: [t`Failed`, TriangleAlert], stopped: [t`Stopped`, X] };
}

function RunRow({ run: r, brief }: { run: Run; brief?: boolean }) {
  const when = useWhen();
  const why = useWhy();
  const [name, Icon] = useStatuses()[r.status];
  return (
    <div className="row run">
      <Icon className={`ic run-${r.status}`} />
      <div className="what">
        <div>
          <b>{name}</b> · {r.record ? <a href={link(r.path)}>{r.record}</a> : <Trans>No longer there</Trans>}
          {!brief && (
            <>
              {" · "}
              <a className="muted" href={link(`${HERE}/${r.rule}`)}>
                {r.ruleName}
              </a>
            </>
          )}
        </div>
        <p>{why(r)}</p>
      </div>
      <time dateTime={r.created}>{when(r.created)}</time>
    </div>
  );
}

// useWhy says what a run did, or why it didn't.
function useWhy() {
  const { t } = useLingui();
  const f = useFormat();
  return (r: Run): string => {
    const did = r.did.map((s, i) => (i ? low(s) : s)).join(", ");
    const reasons: Record<Exclude<Run["reason"], "">, string> = {
      gone: t`What it was about is gone`,
      conditions: t`The conditions no longer matched after the wait`,
      again: t`It happened again, so the wait started over`,
      refused: r.message,
      error: t`Something went wrong, also when it was tried again`,
      unknown: t`The service can't do this any more`,
      paused: t`The automation was turned off`,
      deleted: t`The automation was removed`,
      changed: t`The automation got another start`,
      access: t`The member who made the automation isn't allowed to see this`,
      loop: t`The automation had set itself off`,
      limit: t`It ran too many times in an hour, and was turned off`,
    };
    if (r.status === "waiting") {
      const at = new Date(r.at);
      return at > new Date() ? t`Runs on ${f.date(at)} at ${f.time(at)}, if it still matches` : t`Will run soon`;
    }
    const why = r.reason ? reasons[r.reason] : "";
    return [did, [r.action, why].filter(Boolean).join(": ")].filter(Boolean).join(" · ");
  };
}

// useWords puts a rule into words.
function useWords(form: AutomationForm) {
  const { t } = useLingui();
  const f = useFormat();
  const ops = useOps();
  const { name } = useMembers();
  return (r: AutomationRule): string => {
    const event = form.events.find((e) => e.id === r.event);
    const fields = form.subjects.find((s) => s.id === event?.subject)?.fields ?? [];
    const list = new Intl.ListFormat(f.locale, { type: "conjunction" });
    const value = (field: FormField, v: string) => {
      switch (field.kind) {
        case "choice":
          return field.options.find((o) => o.id === v)?.name ?? "?";
        case "person":
          return name(v);
        case "money":
          return f.amount(Number(v), CENTS);
        case "date":
          return f.date(v);
        default:
          return v;
      }
    };
    const conds = r.conditions.flatMap((c) => {
      const field = fields.find((x) => x.id === c.field);
      if (!field || (!noValue(c.op) && !c.value)) return [];
      return [[low(field.label), ops(field.kind)[c.op], noValue(c.op) ? "" : value(field, c.value)].filter(Boolean).join(" ")];
    });
    const actions = r.actions.flatMap((a) => form.actions.find((x) => x.id === a.type)?.label ?? []).map(low);
    if (!event || actions.length === 0) return "";
    const what = low(event.label);
    const match = list.format(conds);
    const start = conds.length ? t`When ${what}, if ${match}` : t`When ${what}`;
    const then = list.format(actions);
    if (!r.waitMs) return t`${start}: ${then}.`;
    const [n, unit] = split(r.waitMs);
    const wait = unit === "day" ? t`${plural(n, { one: "# day", other: "# days" })}` : new Intl.NumberFormat(f.locale, { style: "unit", unit, unitDisplay: "long" }).format(n);
    return conds.length ? t`${start}, wait ${wait}, check again and then ${then}.` : t`${start}, wait ${wait} and then ${then}.`;
  };
}

const noValue = (op: Op) => op === "empty" || op === "not_empty";

function useOps() {
  const { t } = useLingui();
  return (kind: FormField["kind"]): Record<Op, string> => ({
    is: t`is`,
    is_not: t`is not`,
    over: kind === "date" ? t`is after` : t`is over`,
    under: kind === "date" ? t`is before` : t`is under`,
    contains: t`contains`,
    empty: t`is empty`,
    not_empty: t`is filled in`,
  });
}

const units = { day: 86_400_000, hour: 3_600_000, minute: 60_000 } as const;
type Unit = keyof typeof units;

// split writes a wait in the largest unit that divides it.
function split(ms: number): [number, Unit] {
  const unit = (Object.keys(units) as Unit[]).find((u) => ms % units[u] === 0) ?? "minute";
  return [Math.max(1, Math.round(ms / units[unit])), unit];
}

// AutomationPage is the form for one automation, "new" for another one.
export function AutomationPage({ params }: { params: Record<string, string> }) {
  const [query] = useQuery();
  const idea = query.get("idea");
  const { data, error } = useLoad(async () => {
    const [form, rule] = await Promise.all([api.automationForm(), params.id === "new" ? undefined : api.automation(params.id)]);
    return { form, rule };
  });
  if (!data) return <Failure>{error}</Failure>;
  const start = data.rule ?? (idea && data.form.ideas[Number(idea)]?.rule) ?? undefined;
  return <Editor form={data.form} saved={data.rule} start={start || undefined} />;
}

function Editor({ form, saved, start }: { form: AutomationForm; saved?: SavedRule; start?: AutomationRule }) {
  const { t } = useLingui();
  const toast = useToast();
  const words = useWords(form);
  const { me } = useWorkspace();
  const subjectOf = (event: string) => form.subjects.find((s) => s.id === form.events.find((e) => e.id === event)?.subject);
  const usable = (event: string) => {
    const s = subjectOf(event);
    const about = s ? [s.id, ...s.about] : [];
    return form.actions.filter((a) => a.subjects.length === 0 || a.subjects.some((x) => about.includes(x)));
  };
  // fresh is an action with something sensible chosen.
  const fresh = (type: string, event: string): Action => {
    const params: Action["params"] = {};
    for (const p of form.actions.find((a) => a.id === type)?.params ?? []) {
      const ref = subjectOf(event)?.fields.find((x) => x.kind === p.kind);
      if (p.kind === "person") params[p.id] = ref ? `{${ref.id}}` : me.id;
      else if (p.kind === "choice" && p.options.length && p.required) params[p.id] = p.options[0].id;
    }
    return { type, params };
  };
  const [rule, setRule] = useState<AutomationRule>(() => {
    if (start) return { name: start.name, event: start.event, conditions: start.conditions, waitMs: start.waitMs, actions: start.actions, enabled: start.enabled, version: start.version };
    const event = form.events[0].id;
    return { name: "", event, conditions: [], waitMs: 0, actions: [fresh(usable(event)[0].id, event)], enabled: true, version: 0 };
  });
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  const [deleting, setDeleting] = useState(false);
  useCrumb(saved?.name ?? t`New automation`, t`Automations`, HERE);
  const change = (c: Partial<AutomationRule>) => setRule((r) => ({ ...r, ...c }));
  const subject = subjectOf(rule.event);
  const fields = subject?.fields ?? [];
  const setEvent = (event: string) => {
    if (subjectOf(event)?.id === subject?.id) return change({ event });
    // Conditions and values belong to another sort of record.
    change({ event, conditions: [], actions: rule.actions.map((a) => fresh(usable(event).some((x) => x.id === a.type) ? a.type : usable(event)[0].id, event)) });
  };
  const setCondition = (i: number, c: Condition) => change({ conditions: rule.conditions.map((x, n) => (n === i ? c : x)) });
  const setAction = (i: number, a: Action) => change({ actions: rule.actions.map((x, n) => (n === i ? a : x)) });
  const firstCondition = (id: string): Condition => ({ field: id, op: (fields.find((f) => f.id === id)?.ops[0] ?? "is") as Op, value: "" });
  async function save() {
    if (busy) return;
    setBusy(true);
    setProblem("");
    try {
      if (saved) await api.setAutomation(saved.id, rule);
      else await api.addAutomation(rule);
      toast(rule.enabled ? t`Saved` : t`Saved, but still off`);
      go(HERE);
    } catch (e) {
      setProblem((e as Error).message);
      setBusy(false);
    }
  }
  const bySubject = form.subjects.filter((s) => form.events.some((e) => e.subject === s.id));
  return (
    <div className="editor">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <input className="input name-in" aria-label={t`Name`} placeholder={t`Name`} value={rule.name} maxLength={200} required autoFocus={!saved} autoComplete="off" onChange={(e) => change({ name: e.target.value })} />
        <section className="step">
          <h2>
            <Trans>When</Trans>
          </h2>
          <div className="lines">
            <select className="input" aria-label={t`When`} value={rule.event} onChange={(e) => setEvent(e.target.value)}>
              {bySubject.map((s) => (
                <optgroup key={s.id} label={s.label}>
                  {form.events
                    .filter((e) => e.subject === s.id)
                    .map((e) => (
                      <option key={e.id} value={e.id}>
                        {e.label}
                      </option>
                    ))}
                </optgroup>
              ))}
            </select>
          </div>
        </section>
        <section className="step">
          <h2>
            <Trans>If</Trans>
          </h2>
          <div className="lines">
            {rule.conditions.length === 0 && (
              <p className="muted always">
                <Trans>Always</Trans>
              </p>
            )}
            {rule.conditions.map((c, i) => (
              <ConditionLine key={i} condition={c} fields={fields} onField={(id) => setCondition(i, firstCondition(id))} onChange={(x) => setCondition(i, x)} onRemove={() => change({ conditions: rule.conditions.filter((_, n) => n !== i) })} />
            ))}
            {fields.length > 0 && rule.conditions.length < 20 && (
              <button type="button" className="btn btn-ghost" onClick={() => change({ conditions: [...rule.conditions, firstCondition(fields[0].id)] })}>
                <Plus className="ic" />
                <Trans>Add a condition</Trans>
              </button>
            )}
            {rule.conditions.length > 1 && (
              <span className="help">
                <Trans>All of them must match.</Trans>
              </span>
            )}
          </div>
        </section>
        <Wait ms={rule.waitMs} onChange={(waitMs) => change({ waitMs })} />
        <section className="step">
          <h2>
            <Trans>Then</Trans>
          </h2>
          <div className="lines">
            {rule.actions.map((a, i) => (
              <ActionCard
                key={i}
                action={a}
                usable={usable(rule.event)}
                fields={fields}
                onType={(type) => setAction(i, fresh(type, rule.event))}
                onChange={(params) => setAction(i, { ...a, params })}
                onRemove={rule.actions.length > 1 ? () => change({ actions: rule.actions.filter((_, n) => n !== i) }) : undefined}
              />
            ))}
            {rule.actions.length < 10 && (
              <button type="button" className="btn btn-ghost" onClick={() => change({ actions: [...rule.actions, fresh(usable(rule.event)[0].id, rule.event)] })}>
                <Plus className="ic" />
                <Trans>Do one more thing</Trans>
              </button>
            )}
          </div>
        </section>
        <p className="reads">{words(rule)}</p>
        <Failure>{problem}</Failure>
        <div className="actions">
          <button type="submit" className="btn btn-primary" disabled={busy}>
            {saved ? <Trans>Save</Trans> : <Trans>Save and turn on</Trans>}
          </button>
          <a className="btn btn-ghost" href={link(HERE)}>
            <Trans>Cancel</Trans>
          </a>
          {saved && (
            <button type="button" className="btn btn-ghost away" onClick={() => setDeleting(true)}>
              <Trash2 className="ic" />
              <Trans>Remove</Trans>
            </button>
          )}
        </div>
        <p className="help">
          <Trans>It can do what you are allowed to do, and runs in your name until somebody else saves it.</Trans>
        </p>
      </form>
      {saved && <Runs rule={saved.id} brief />}
      {saved && deleting && (
        <FormDialog
          danger
          title={t`Remove ${saved.name}?`}
          action={<Trans>Remove</Trans>}
          onClose={() => setDeleting(false)}
          onSave={async () => {
            await api.deleteAutomation(saved.id);
            go(HERE);
          }}
        >
          <p>
            <Trans>What is waiting is cancelled. What it has done stays.</Trans>
          </p>
        </FormDialog>
      )}
    </div>
  );
}

function Wait({ ms, onChange }: { ms: number; onChange: (ms: number) => void }) {
  const { t } = useLingui();
  const [n, setN] = useState(ms ? String(split(ms)[0]) : "");
  const [unit, setUnit] = useState<Unit>(ms ? split(ms)[1] : "day");
  const set = (n: string, unit: Unit) => {
    setN(n);
    setUnit(unit);
    onChange(Math.max(1, Math.round(Number(n)) || 1) * units[unit]);
  };
  return (
    <section className="step">
      <h2>
        <Trans>Wait</Trans>
      </h2>
      <div className="lines">
        <div className="line">
          <select
            className="input"
            aria-label={t`Wait`}
            value={ms ? "yes" : ""}
            onChange={(e) => {
              if (e.target.value) set("7", "day");
              else onChange(0);
            }}
          >
            <option value="">{t`No, at once`}</option>
            <option value="yes">{t`For a while`}</option>
          </select>
          {ms > 0 && (
            <>
              <input className="input num count-in" type="number" min={1} max={unit === "day" ? 366 : 9999} required aria-label={t`How long`} value={n} onChange={(e) => set(e.target.value, unit)} />
              <select className="input" aria-label={t`Unit`} value={unit} onChange={(e) => set(n, e.target.value as Unit)}>
                <option value="minute">{t`minutes`}</option>
                <option value="hour">{t`hours`}</option>
                <option value="day">{t`days`}</option>
              </select>
            </>
          )}
        </div>
        {ms > 0 && (
          <span className="help">
            <Trans>The conditions are checked again afterwards. If the same thing happens again meanwhile, the wait starts over.</Trans>
          </span>
        )}
      </div>
    </section>
  );
}

function ConditionLine({ condition: c, fields, onField, onChange, onRemove }: { condition: Condition; fields: FormField[]; onField: (id: string) => void; onChange: (c: Condition) => void; onRemove: () => void }) {
  const { t } = useLingui();
  const ops = useOps();
  const field = fields.find((f) => f.id === c.field);
  const names = ops(field?.kind ?? "text");
  return (
    <div className="line">
      <select className="input" aria-label={t`Field`} value={c.field} onChange={(e) => onField(e.target.value)}>
        {!field && <option value={c.field}>?</option>}
        {fields.map((f) => (
          <option key={f.id} value={f.id}>
            {f.label}
          </option>
        ))}
      </select>
      <select className="input" aria-label={t`Comparison`} value={c.op} onChange={(e) => onChange({ ...c, op: e.target.value as Op, value: noValue(e.target.value as Op) ? "" : c.value })}>
        {(field?.ops ?? [c.op]).map((op) => (
          <option key={op} value={op}>
            {names[op as Op]}
          </option>
        ))}
      </select>
      {field && !noValue(c.op) && (
        <div className="grow">
          <Value field={field} value={c.value} label={t`Value`} onChange={(value) => onChange({ ...c, value })} />
        </div>
      )}
      <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Remove the condition`} onClick={onRemove}>
        <X className="ic" />
      </button>
    </div>
  );
}

// Value is the control for one value. refs are the record's own values it
// can be instead.
function Value({ id, field, value, label, refs = [], onChange }: { id?: string; field: FormField; value: string; label?: string; refs?: FormField[]; onChange: (v: string) => void }) {
  const { t } = useLingui();
  const { members } = useMembers();
  const options: [string, string][] | undefined =
    field.kind === "person" ? members.filter((m) => m.name).map((m) => [m.id, m.name]) : field.kind === "choice" ? field.options.map((o) => [o.id, o.name]) : undefined;
  if (options) {
    const all: [string, string][] = [...refs.map((r): [string, string] => [`{${r.id}}`, r.ref]), ...options];
    const known = !value || all.some(([v]) => v === value);
    return (
      <select id={id} className="input" aria-label={label} value={value} onChange={(e) => onChange(e.target.value)}>
        {(!value || !field.required) && <option value="">{field.required || label ? t`Choose…` : "–"}</option>}
        {!known && <option value={value}>{t`No longer there`}</option>}
        {all.map(([v, name]) => (
          <option key={v} value={v}>
            {name}
          </option>
        ))}
      </select>
    );
  }
  if (field.kind === "money") return <Amount id={id} label={label} value={value} onChange={onChange} />;
  const type = field.kind === "date" ? "date" : field.kind === "number" ? "number" : "text";
  return <input id={id} className="input" aria-label={label} type={type} step="any" value={value} autoComplete="off" maxLength={1000} onChange={(e) => onChange(e.target.value)} />;
}

// Amount is written as people write amounts, and kept in hundredths.
function Amount({ id, label, value, onChange }: { id?: string; label?: string; value: string; onChange: (v: string) => void }) {
  const f = useFormat();
  const [text, setText] = useState(value && f.amount(Number(value), CENTS));
  return (
    <input
      id={id}
      className="input num"
      aria-label={label}
      inputMode="decimal"
      autoComplete="off"
      value={text}
      onChange={(e) => {
        setText(e.target.value);
        const amount = parseMoney(e.target.value, CENTS);
        onChange(amount === null ? "" : String(amount));
      }}
    />
  );
}

function ActionCard({ action: a, usable, fields, onType, onChange, onRemove }: { action: Action; usable: AutomationForm["actions"]; fields: FormField[]; onType: (type: string) => void; onChange: (params: Action["params"]) => void; onRemove?: () => void }) {
  const { t } = useLingui();
  const Icon = useIcon()(a.type);
  const type = usable.find((x) => x.id === a.type);
  return (
    <div className="do">
      <div className="do-head">
        <Icon className="ic" />
        <select className="input" aria-label={t`What to do`} value={a.type} onChange={(e) => onType(e.target.value)}>
          {!type && <option value={a.type}>{t`No longer there`}</option>}
          {usable.map((x) => (
            <option key={x.id} value={x.id}>
              {x.label}
            </option>
          ))}
        </select>
        {onRemove && (
          <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Remove`} onClick={onRemove}>
            <X className="ic" />
          </button>
        )}
      </div>
      {Boolean(type?.params.length) && (
        <div className="do-body">
          {type?.params.map((p) => {
            const value = a.params[p.id] ?? "";
            const set = (v: string) => onChange({ ...a.params, [p.id]: v });
            if (p.kind === "text") return <TextParam key={`${a.type}.${p.id}`} param={p} value={value} fields={fields} onChange={set} />;
            return (
              <Field key={`${a.type}.${p.id}`} label={p.label}>
                {(id) => <Value id={id} field={p} value={value} refs={p.kind === "person" || p.kind === "date" ? fields.filter((f) => f.kind === p.kind) : []} onChange={set} />}
              </Field>
            );
          })}
        </div>
      )}
    </div>
  );
}

// TextParam is a text in which the record's values can be put.
function TextParam({ param: p, value, fields, onChange }: { param: FormField; value: string; fields: FormField[]; onChange: (v: string) => void }) {
  const insert = (id: string, field: FormField) => {
    const el = document.getElementById(id) as HTMLInputElement | HTMLTextAreaElement;
    const what = `{${field.id}}`;
    const from = el.selectionStart ?? value.length;
    onChange(value.slice(0, from) + what + value.slice(el.selectionEnd ?? from));
    window.requestAnimationFrame(() => {
      el.focus();
      el.setSelectionRange(from + what.length, from + what.length);
    });
  };
  return (
    <Field label={p.label}>
      {(id) => {
        const props = { id, className: "input", value, required: p.required, autoComplete: "off", onChange: (e: { target: { value: string } }) => onChange(e.target.value) };
        return (
          <>
            {p.long ? <textarea {...props} rows={5} maxLength={20_000} /> : <input {...props} maxLength={1000} />}
            {fields.length > 0 && (
              <div className="insert">
                <Trans>Insert</Trans>
                {fields.map((f) => (
                  <button type="button" key={f.id} onClick={() => insert(id, f)}>
                    {f.label}
                  </button>
                ))}
              </div>
            )}
          </>
        );
      }}
    </Field>
  );
}
