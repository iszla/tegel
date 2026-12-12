import { useState } from "react";
import { useLingui } from "@lingui/react/macro";
import { CustomerPick, type Picked } from "../customers";
import { Field, FormDialog, go, MemberSelect, parseMoney, useFormat, useLoad, useToast, useWorkspace } from "../workspace";
import { api, type Deal } from "./api";

// DealDialog adds a deal, or changes the one given.
export function DealDialog({ deal, customer, onClose, onSaved }: { deal?: Deal; customer?: Picked; onClose: () => void; onSaved?: () => void }) {
  const { t } = useLingui();
  const { me } = useWorkspace();
  const f = useFormat();
  const toast = useToast();
  const { data: setup } = useLoad(api.setup);
  const [picked, setPicked] = useState(customer);
  const [owner, setOwner] = useState(deal?.owner ?? me.id);
  if (!setup) return null;
  const currency = deal?.currency ?? setup.currency;
  return (
    <FormDialog
      title={deal ? t`Change deal` : t`New deal`}
      onClose={onClose}
      onSave={async (form) => {
        const text = (k: string) => String(form.get(k) ?? "").trim();
        const unit = text("currency").toUpperCase();
        if (!/^[A-Z]{3}$/.test(unit)) throw new Error(t`The currency must be three letters, such as SEK.`);
        const value = text("value") ? parseMoney(text("value"), unit) : 0;
        if (value === null) throw new Error(t`Write the value as a number, such as 12 500.`);
        const body = { name: text("name"), value, currency: unit, closes: text("closes"), owner };
        if (deal) {
          await api.updateDeal(deal.id, { ...body, version: deal.version });
          toast(t`Saved`);
        } else {
          if (!picked) throw new Error(t`Choose a customer.`);
          const { id } = await api.createDeal({ ...body, customer: picked.id, stage: text("stage") });
          toast(t`Deal added`);
          if (!onSaved) go(`deals?deal=${id}`);
        }
        onSaved?.();
      }}
    >
      {!deal && !customer && <Field label={t`Customer`}>{(id) => <CustomerPick id={id} value={picked} onChange={setPicked} autoFocus />}</Field>}
      {customer && <p className="muted">{customer.name}</p>}
      <Field label={t`What`} help={t`What it is about, such as “New windows”.`}>
        {(id) => <input id={id} className="input" name="name" defaultValue={deal?.name} maxLength={200} required autoFocus={Boolean(deal || customer)} autoComplete="off" />}
      </Field>
      <div className="two">
        <Field label={t`Value without VAT`}>
          {(id) => (
            <span className="joined">
              <input id={id} className="input" name="value" inputMode="decimal" defaultValue={deal && f.amount(deal.value, deal.currency)} autoComplete="off" />
              <input className="input" name="currency" aria-label={t`Currency`} defaultValue={currency} maxLength={3} autoComplete="off" />
            </span>
          )}
        </Field>
        <Field label={t`Expected close`}>{(id) => <input id={id} className="input" type="date" name="closes" defaultValue={deal?.closes} />}</Field>
      </div>
      <div className="two">
        {!deal && (
          <Field label={t`Stage`}>
            {(id) => (
              <select id={id} className="input" name="stage">
                {setup.stages.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </select>
            )}
          </Field>
        )}
        <Field label={t`Responsible`}>{(id) => <MemberSelect id={id} value={owner} onChange={setOwner} />}</Field>
      </div>
    </FormDialog>
  );
}

// useReason gives the reasons for a lost deal in the reader's language.
export function useReason() {
  const { t } = useLingui();
  return (id: string) =>
    ({ price: t`The price`, competitor: t`Chose someone else`, not_needed: t`No longer needed`, no_answer: t`No answer`, other: t`Something else` })[id] ?? id;
}

// LostDialog asks why, then marks the deal as lost.
export function LostDialog({ deal, onClose, onLost }: { deal: { id: string; name: string }; onClose: () => void; onLost: () => void }) {
  const { t } = useLingui();
  const reason = useReason();
  const toast = useToast();
  const { data: setup } = useLoad(api.setup);
  return (
    <FormDialog
      title={t`Why was it lost?`}
      action={t`Mark as lost`}
      onClose={onClose}
      onSave={async (form) => {
        await api.move(deal.id, { status: "lost", reason: String(form.get("reason") ?? "") });
        toast(t`Marked as lost`);
        onLost();
      }}
    >
      <p className="muted">{deal.name}</p>
      <fieldset className="reasons">
        <legend className="unseen">{t`Why was it lost?`}</legend>
        {setup?.reasons.map((r) => (
          <label key={r} className="check">
            <input type="radio" name="reason" value={r} required />
            {reason(r)}
          </label>
        ))}
      </fieldset>
    </FormDialog>
  );
}
