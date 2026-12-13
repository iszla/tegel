import { useState, type ReactNode } from "react";
import { Plural, Trans, useLingui } from "@lingui/react/macro";
import { Check, Ellipsis, Pencil, Plus, Trash2 } from "lucide-react";
import { CustomerPick, type Picked } from "../customers";
import { Avatar, Choice, daysFromNow, Empty, Failure, Field, FormDialog, isoDay, link, MemberSelect, Menu, PageHead, useFormat, useLive, useLoad, useMembers, useQuery, useToast, useWorkspace } from "../workspace";
import { api, TOPIC, type FollowUp } from "./api";

// FollowUpDialog adds a follow-up, or changes the one given. Without a deal
// or customer it asks for one.
export function FollowUpDialog({ followUp, customer, deal, onClose, onSaved }: { followUp?: FollowUp; customer?: Picked; deal?: string; onClose: () => void; onSaved?: () => void }) {
  const { t } = useLingui();
  const { me } = useWorkspace();
  const toast = useToast();
  const [picked, setPicked] = useState<Picked>();
  const [due, setDue] = useState(followUp?.due ?? isoDay(1));
  const [person, setPerson] = useState(followUp?.person ?? me.id);
  const about = followUp ? followUp.dealName || followUp.customerName : customer?.name;
  return (
    <FormDialog
      title={followUp ? t`Change follow-up` : t`New follow-up`}
      onClose={onClose}
      onSave={async (form) => {
        const id = customer?.id ?? picked?.id;
        if (!followUp && !deal && !id) throw new Error(t`Choose a customer.`);
        await api.putFollowUp(followUp?.id, { deal, customer: id, what: String(form.get("what")), due, person });
        toast(t`Saved`);
        onSaved?.();
      }}
    >
      {about && <p className="muted">{about}</p>}
      <Field label={t`What`}>{(id) => <input id={id} className="input" name="what" defaultValue={followUp?.what} maxLength={300} required autoFocus autoComplete="off" />}</Field>
      {!followUp && !deal && !customer && <Field label={t`Customer`}>{(id) => <CustomerPick id={id} value={picked} onChange={setPicked} />}</Field>}
      <div className="field">
        <Field label={t`When`}>{(id) => <input id={id} className="input" type="date" value={due} onChange={(e) => setDue(e.target.value)} required />}</Field>
        <Choice
          label={t`Quick dates`}
          value={due}
          options={[
            [isoDay(0), t`Today`],
            [isoDay(1), t`Tomorrow`],
            [isoDay(7), t`In a week`],
            [isoDay(30), t`In a month`],
          ]}
          onChange={setDue}
        />
      </div>
      <Field label={t`Who`}>{(id) => <MemberSelect id={id} value={person} onChange={setPerson} />}</Field>
    </FormDialog>
  );
}

// useDone marks a follow-up as done at once on the screen, with Undo.
function useDone(changed: () => void) {
  const { t } = useLingui();
  const toast = useToast();
  return async (f: FollowUp, done: boolean) => {
    try {
      await api.setDone(f.id, done);
      changed();
      if (done) toast(t`Done: ${f.what}`, () => void api.setDone(f.id, false).then(changed, (e) => toast(e.message)));
    } catch (e) {
      toast((e as Error).message);
    }
  };
}

// FollowUpList is rows of follow-ups with their round Done buttons.
export function FollowUpList({ list, where = true, who = true, changed }: { list: FollowUp[]; where?: boolean; who?: boolean; changed: () => void }) {
  const { t } = useLingui();
  const f = useFormat();
  const toast = useToast();
  const { can } = useWorkspace();
  const { name } = useMembers();
  const [editing, setEditing] = useState<FollowUp>();
  const setDone = useDone(changed);
  const edit = can("crm.edit");
  return (
    <div className="list">
      {list.map((x) => {
        const late = !x.done && daysFromNow(x.due) < 0;
        return (
          <div className="row" key={x.id}>
            {edit && (
              <button type="button" className={x.done ? "round on" : "round"} aria-pressed={Boolean(x.done)} aria-label={t`Done: ${x.what}`} onClick={() => void setDone(x, !x.done)}>
                <Check className="ic" />
              </button>
            )}
            <span className="title">
              {x.what}
              {(where || x.dealName) && (
                <span className="under">
                  {where && <a href={link(`customers/${x.customer}`)}>{x.customerName}</a>}
                  {x.deal && <a href={link(`deals?deal=${x.deal}`)}>{x.dealName}</a>}
                </span>
              )}
            </span>
            <span className={late ? "late nowrap" : "muted nowrap"} title={f.date(x.due)}>
              {Math.abs(daysFromNow(x.due)) <= 1 ? <span className="first-up">{f.ago(x.due)}</span> : f.shortDate(x.due)}
            </span>
            {who && <Avatar id={x.person} name={name(x.person)} />}
            {edit && (
              <Menu className="btn btn-icon btn-ghost" label={t`More about ${x.what}`} button={<Ellipsis className="ic" />}>
                <button type="button" onClick={() => setEditing(x)}>
                  <Pencil className="ic" />
                  <Trans>Change</Trans>
                </button>
                <button
                  type="button"
                  onClick={() =>
                    void api.deleteFollowUp(x.id).then(
                      () => {
                        changed();
                        toast(t`Deleted`);
                      },
                      (e) => toast(e.message),
                    )
                  }
                >
                  <Trash2 className="ic" />
                  <Trans>Delete</Trans>
                </button>
              </Menu>
            )}
          </div>
        );
      })}
      {editing && <FollowUpDialog followUp={editing} onClose={() => setEditing(undefined)} onSaved={changed} />}
    </div>
  );
}

// groups are the late ones, today's and the rest.
export function ByDue({ list, children }: { list: FollowUp[]; children: (part: FollowUp[]) => ReactNode }) {
  const parts: [ReactNode, FollowUp[]][] = [
    [<Trans context="several follow-ups">Late</Trans>, list.filter((f) => daysFromNow(f.due) < 0)],
    [<Trans>Today</Trans>, list.filter((f) => daysFromNow(f.due) === 0)],
    [<Trans>Coming up</Trans>, list.filter((f) => daysFromNow(f.due) > 0)],
  ];
  return parts.map(
    ([heading, part], i) =>
      part.length > 0 && (
        <section key={i}>
          <div className="block-head">
            <h2>{heading}</h2>
            <span className="muted num">{part.length}</span>
          </div>
          {children(part)}
        </section>
      ),
  );
}

// FollowUps is the page with everything there is to do.
export function FollowUps() {
  const { t } = useLingui();
  const { me, can } = useWorkspace();
  const [query, set] = useQuery();
  const everyone = query.has("everyone");
  const done = query.has("done");
  const { data, error, reload } = useLoad(() => api.followUps({ person: everyone ? "" : me.id, done }), query.toString());
  useLive(TOPIC, () => void reload());
  const [adding, setAdding] = useState(false);
  const changed = () => void reload();
  return (
    <div className="narrow">
      <PageHead title={<Trans>Follow-ups</Trans>} sub={data && !done && <Plural value={data.length} one="# to do" other="# to do" />}>
        {can("crm.edit") && (
          <button type="button" className="btn btn-primary desk-only" onClick={() => setAdding(true)}>
            <Plus className="ic" />
            <Trans>New follow-up</Trans>
          </button>
        )}
      </PageHead>
      <div className="toolbar">
        <Choice
          label={t`Whose`}
          value={everyone ? "all" : "me"}
          options={[
            ["me", t`Mine`],
            ["all", t`Everyone's`],
          ]}
          onChange={(v) => set({ everyone: v === "all" ? "1" : "" })}
        />
        <Choice
          label={t`Which`}
          value={done ? "done" : "open"}
          options={[
            ["open", t`To do`],
            ["done", t`Done`],
          ]}
          onChange={(v) => set({ done: v === "done" ? "1" : "" })}
        />
      </div>
      <Failure>{error}</Failure>
      {data?.length === 0 && (
        <Empty title={done ? <Trans>Nothing done yet</Trans> : <Trans>Nothing to follow up</Trans>}>{!done && <Trans>Add follow-ups to your deals and customers, and you are reminded the same morning.</Trans>}</Empty>
      )}
      {data && data.length > 0 && (done ? <FollowUpList list={data} who={everyone} changed={changed} /> : <ByDue list={data}>{(part) => <FollowUpList list={part} who={everyone} changed={changed} />}</ByDue>)}
      {adding && <FollowUpDialog onClose={() => setAdding(false)} onSaved={changed} />}
    </div>
  );
}
