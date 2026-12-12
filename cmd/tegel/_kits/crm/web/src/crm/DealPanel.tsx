import { useEffect, useId, useRef, useState } from "react";
import { Trans, useLingui } from "@lingui/react/macro";
import { Ellipsis, Pencil, Plus, ThumbsDown, Trash2, Trophy, X } from "lucide-react";
import { Avatar, Failure, FormDialog, link, Menu, useFormat, useLive, useLoad, useMembers, useToast, useWorkspace } from "../workspace";
import { api, TOPIC, type Deal } from "./api";
import { DealDialog, LostDialog, useReason } from "./DealForm";
import { FollowUpDialog, FollowUpList } from "./FollowUps";
import { Timeline } from "./Timeline";

// DealPanel is a deal, over the right side of the page.
export function DealPanel({ id, onClose, onChanged }: { id: string; onClose: () => void; onChanged: () => void }) {
  const { t } = useLingui();
  const heading = useId();
  const ref = useRef<HTMLDialogElement>(null);
  const { data: deal, error, reload } = useLoad(() => api.deal(id), id);
  useLive(TOPIC, () => void reload());
  useEffect(() => {
    const d = ref.current;
    d?.showModal();
    return () => d?.close();
  }, []);
  return (
    <dialog
      ref={ref}
      className="panel"
      aria-labelledby={heading}
      onCancel={(e) => {
        if (e.target !== ref.current) return; // a dialog inside, or a file picker
        e.preventDefault();
        onClose();
      }}
      onMouseDown={(e) => e.target === ref.current && onClose()}
    >
      <div className="panel-in">
        <header>
          {deal && (
            <a className="link" href={link(`customers/${deal.customer}`)}>
              {deal.customerName}
            </a>
          )}
          <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Close`} onClick={onClose}>
            <X className="ic" />
          </button>
        </header>
        <div className="panel-body">
          <Failure>{error}</Failure>
          <h1 id={heading}>{deal?.name ?? t`Deal`}</h1>
          {deal && (
            <DealBody
              deal={deal}
              changed={() => {
                void reload();
                onChanged();
              }}
              onDeleted={() => {
                onChanged();
                onClose();
              }}
            />
          )}
        </div>
      </div>
    </dialog>
  );
}

function DealBody({ deal: d, changed, onDeleted }: { deal: Deal; changed: () => void; onDeleted: () => void }) {
  const { t } = useLingui();
  const f = useFormat();
  const toast = useToast();
  const reason = useReason();
  const { can } = useWorkspace();
  const { name } = useMembers();
  const { data: setup } = useLoad(api.setup);
  const { data: followUps, reload } = useLoad(() => api.followUps({ deal: d.id }), d.id);
  useLive(TOPIC, () => void reload());
  const [open, setOpen] = useState<"edit" | "lost" | "delete" | "follow">();
  const edit = can("crm.edit");
  const move = async (status: "open" | "won", stage = d.stage) => {
    try {
      await api.move(d.id, { status, stage });
      changed();
    } catch (e) {
      toast((e as Error).message);
    }
  };
  const stages = setup?.stages ?? [];
  const at = stages.findIndex((s) => s.id === d.stage);
  const close = () => setOpen(undefined);
  return (
    <>
      <div className="stagebar" role="group" aria-label={t`Stage`}>
        {stages.map((s, i) => (
          <button
            key={s.id}
            type="button"
            className={d.status !== "open" ? "" : i < at ? "past" : i === at ? "on" : ""}
            aria-pressed={d.status === "open" && i === at}
            disabled={!edit}
            onClick={() => void move("open", s.id)}
          >
            {s.name}
          </button>
        ))}
      </div>
      {d.status !== "open" && (
        <div className={d.status === "won" ? "notice won" : "notice lost"}>
          {d.status === "won" ? <Trophy className="ic" /> : <ThumbsDown className="ic" />}
          <span>{d.status === "won" ? <Trans>Won {d.closed && f.date(d.closed)}</Trans> : <Trans>Lost {d.closed && f.date(d.closed)}: {reason(d.reason)}</Trans>}</span>
          {edit && stages.length > 0 && (
            <button type="button" className="btn" onClick={() => void move("open", at < 0 ? stages[0].id : d.stage)}>
              <Trans>Open again</Trans>
            </button>
          )}
        </div>
      )}
      {edit && (
        <div className="actions">
          {d.status === "open" && (
            <>
              <button type="button" className="btn" onClick={() => void move("won")}>
                <Trophy className="ic" />
                <Trans>Mark as won</Trans>
              </button>
              <button type="button" className="btn" onClick={() => setOpen("lost")}>
                <ThumbsDown className="ic" />
                <Trans>Mark as lost</Trans>
              </button>
            </>
          )}
          <button type="button" className="btn" onClick={() => setOpen("edit")}>
            <Pencil className="ic" />
            <Trans>Change</Trans>
          </button>
          <Menu className="btn btn-icon btn-ghost" label={t`More`} button={<Ellipsis className="ic" />}>
            <button type="button" onClick={() => setOpen("delete")}>
              <Trash2 className="ic" />
              <Trans>Delete</Trans>
            </button>
          </Menu>
        </div>
      )}
      <dl className="rail">
        <dt>
          <Trans>Value</Trans>
        </dt>
        <dd className="num">{f.money(d.value, d.currency)}</dd>
        {d.closes && (
          <>
            <dt>
              <Trans>Expected close</Trans>
            </dt>
            <dd>{f.date(d.closes)}</dd>
          </>
        )}
        <dt>
          <Trans>Responsible</Trans>
        </dt>
        <dd>
          <span className="who">
            <Avatar id={d.owner} name={name(d.owner)} />
            {name(d.owner)}
          </span>
        </dd>
        <dt>
          <Trans>Added</Trans>
        </dt>
        <dd>{f.date(d.created)}</dd>
      </dl>
      <section>
        <div className="block-head">
          <h2>
            <Trans>Follow-ups</Trans>
          </h2>
          {edit && (
            <div className="actions">
              <button type="button" className="btn btn-ghost" onClick={() => setOpen("follow")}>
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
        {followUps && followUps.length > 0 && (
          <FollowUpList
            list={followUps.map((x) => ({ ...x, dealName: "", deal: "" }))}
            where={false}
            changed={() => {
              void reload();
              changed();
            }}
          />
        )}
      </section>
      <section>
        <div className="block-head">
          <h2>
            <Trans>Timeline</Trans>
          </h2>
        </div>
        <Timeline customer={{ id: d.customer, name: d.customerName }} deal={d.id} />
      </section>
      {open === "edit" && <DealDialog deal={d} onClose={close} onSaved={changed} />}
      {open === "lost" && <LostDialog deal={d} onClose={close} onLost={changed} />}
      {open === "follow" && (
        <FollowUpDialog
          deal={d.id}
          onClose={close}
          onSaved={() => {
            void reload();
            changed();
          }}
        />
      )}
      {open === "delete" && (
        <FormDialog
          danger
          title={t`Delete ${d.name}?`}
          action={<Trans>Delete</Trans>}
          onClose={close}
          onSave={async () => {
            await api.deleteDeal(d.id);
            toast(t`Deleted`);
            onDeleted();
          }}
        >
          <p>
            <Trans>The deal is gone for good. Its follow-ups and timeline stay with the customer. If you didn't get it, mark it as lost instead.</Trans>
          </p>
        </FormDialog>
      )}
    </>
  );
}
