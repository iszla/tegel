import { useState } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { CalendarCheck, Handshake, Mail, Plus } from "lucide-react";
import type { Customer } from "../customers";
import { daysFromNow, link, useFormat, useLive, useLoad, useWorkspace } from "../workspace";
import { api, TOPIC } from "./api";
import { DealDialog } from "./DealForm";
import { Next, StageName } from "./Deals";
import { EmailDialog } from "./Email";
import { FollowUpDialog, FollowUpList } from "./FollowUps";
import { Timeline } from "./Timeline";

// Actions are the CRM's buttons on a customer's page. What they save is
// announced live, which is how the rest of the page hears of it.
export function Actions({ customer }: { customer: Customer }) {
  const [open, setOpen] = useState<"email" | "follow" | "deal">();
  const close = () => setOpen(undefined);
  return (
    <>
      <button type="button" className="btn" onClick={() => setOpen("email")}>
        <Mail className="ic" />
        <Trans>Email</Trans>
      </button>
      <button type="button" className="btn" onClick={() => setOpen("follow")}>
        <CalendarCheck className="ic" />
        <Trans>Follow up</Trans>
      </button>
      <button type="button" className="btn btn-primary" onClick={() => setOpen("deal")}>
        <Handshake className="ic" />
        <Trans>New deal</Trans>
      </button>
      {open === "email" && <EmailDialog customer={customer} onClose={close} onSent={close} />}
      {open === "follow" && <FollowUpDialog customer={customer} onClose={close} />}
      {open === "deal" && <DealDialog customer={customer} onClose={close} onSaved={close} />}
    </>
  );
}

// Main is the CRM's part of a customer's page.
export function Main({ customer: c }: { customer: Customer }) {
  const f = useFormat();
  const { can } = useWorkspace();
  const { data: setup } = useLoad(api.setup);
  const { data, reload } = useLoad(() => Promise.all([api.followUps({ customer: c.id }), api.deals({ customer: c.id }, 0, 100)]), c.id);
  useLive(TOPIC, () => void reload());
  const [adding, setAdding] = useState<"deal" | "follow">();
  const [followUps, deals] = data ?? [];
  const edit = can("crm.edit");
  const close = () => setAdding(undefined);
  return (
    <>
      <section>
        <div className="block-head">
          <h2>
            <Trans>Follow-ups</Trans>
          </h2>
          {edit && (
            <div className="actions">
              <button type="button" className="btn btn-ghost" onClick={() => setAdding("follow")}>
                <Plus className="ic" />
                <Trans>Add</Trans>
              </button>
            </div>
          )}
        </div>
        {followUps?.length === 0 && (
          <p className="muted">
            <Trans>Nothing planned.</Trans>
          </p>
        )}
        {followUps && followUps.length > 0 && <FollowUpList list={followUps} where={false} changed={() => void reload()} />}
      </section>
      <section>
        <div className="block-head">
          <h2>
            <Trans>Deals</Trans>
          </h2>
          {edit && (
            <div className="actions">
              <button type="button" className="btn btn-ghost" onClick={() => setAdding("deal")}>
                <Plus className="ic" />
                <Trans>Add</Trans>
              </button>
            </div>
          )}
        </div>
        {deals?.total === 0 && (
          <p className="muted">
            <Trans>No deals yet.</Trans>
          </p>
        )}
        {deals && deals.total > 0 && (
          <div className="list">
            {[...deals.deals].sort((a, b) => Number(b.status === "open") - Number(a.status === "open")).map((d) => (
              <a key={d.id} className="row" href={link(`deals?deal=${d.id}`)}>
                <span className="title">
                  {d.name}
                  {d.status === "open" && <Next next={d.next} more={d.more} />}
                </span>
                <span className="num nowrap">{f.money(d.value, d.currency)}</span>
                <StageName deal={d} stages={setup?.stages ?? []} />
              </a>
            ))}
          </div>
        )}
      </section>
      {adding === "deal" && <DealDialog customer={c} onClose={close} onSaved={() => void reload()} />}
      {adding === "follow" && <FollowUpDialog customer={c} onClose={close} onSaved={() => void reload()} />}
    </>
  );
}

// History is last on the page: it has no end.
export function History({ customer: c }: { customer: Customer }) {
  return (
    <section>
      <div className="block-head">
        <h2>
          <Trans>Timeline</Trans>
        </h2>
      </div>
      <Timeline customer={c} />
    </section>
  );
}

// The CRM's columns in the list of customers.
export function OpenValue({ customer }: { customer: Customer }) {
  const f = useFormat();
  const { data } = useLoad(() => api.about(customer.id), customer.id);
  const open = Object.entries(data?.open ?? {});
  return <span className="num nowrap">{open.map(([currency, value]) => f.money(value, currency)).join(" + ")}</span>;
}

export function LastContact({ customer }: { customer: Customer }) {
  const { t } = useLingui();
  const f = useFormat();
  const { data } = useLoad(() => api.about(customer.id), customer.id);
  if (!data) return null;
  return <span className="muted nowrap">{!data.lastContact ? t`Never` : daysFromNow(data.lastContact) > -7 ? f.ago(data.lastContact) : f.shortDate(data.lastContact)}</span>;
}
