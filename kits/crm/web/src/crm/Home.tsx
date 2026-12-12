import { Plural, Trans } from "@lingui/react/macro";
import { link, isoDay, useFormat, useLive, useLoad, useWorkspace } from "../workspace";
import { api, TOPIC } from "./api";
import { StageName } from "./Deals";
import { ByDue, FollowUpList } from "./FollowUps";
import { Item } from "./Timeline";

// Figures are the first page's three numbers, in the configured currency.
export function Figures() {
  const f = useFormat();
  const { data: r, reload } = useLoad(() => api.report({}));
  useLive(TOPIC, () => void reload());
  if (!r) return null;
  const open = r.stages.reduce((a, s) => ({ value: a.value + s.sum.value, count: a.count + s.sum.count }), { value: 0, count: 0 });
  const month = r.months[r.months.length - 1];
  const expected = r.forecast.find((x) => x.month === month.month);
  const figures = [
    { label: <Trans>Open deals</Trans>, value: open.value, count: open.count, href: "deals" },
    { label: <Trans>Expected this month</Trans>, value: expected?.expected ?? 0, count: expected?.sum.count ?? 0, href: "reports?show=forecast" },
    { label: <Trans>Won this month</Trans>, value: month.won.value, count: month.won.count, href: "reports?show=decided" },
  ];
  return (
    <div className="figs">
      {figures.map((x) => (
        <a key={x.href} href={link(x.href)} className="fig">
          <span className="muted">{x.label}</span>
          <b className="num">{f.money(x.value, r.currency, true)}</b>
          <span className="muted sm">
            <Plural value={x.count} one="# deal" other="# deals" />
          </span>
        </a>
      ))}
    </div>
  );
}

// Mine is what the reader has to do: late, today, and a few to come.
export function Mine() {
  const { me } = useWorkspace();
  const { data, reload } = useLoad(() => api.followUps({ person: me.id }));
  useLive(TOPIC, () => void reload());
  if (!data) return null;
  const today = isoDay();
  const shown = [...data.filter((x) => x.due <= today), ...data.filter((x) => x.due > today).slice(0, 5)];
  return (
    <section className="home-part">
      <div className="block-head">
        <h2>
          <Trans>My follow-ups</Trans>
        </h2>
        <div className="actions">
          <a className="link sm" href={link("followups")}>
            <Trans>Show all</Trans>
          </a>
        </div>
      </div>
      {data.length === 0 ? (
        <p className="muted">
          <Trans>Nothing to follow up.</Trans>
        </p>
      ) : (
        <ByDue list={shown}>{(part) => <FollowUpList list={part} who={false} changed={() => void reload()} />}</ByDue>
      )}
    </section>
  );
}

// Closing is the open deals expected to be decided this month, or earlier.
export function Closing() {
  const f = useFormat();
  const { data: setup } = useLoad(api.setup);
  const now = new Date();
  const last = isoDay(new Date(now.getFullYear(), now.getMonth() + 1, 0).getDate() - now.getDate());
  const { data, reload } = useLoad(() => api.deals({ status: "open", closesBy: last }, 0, 8));
  useLive(TOPIC, () => void reload());
  if (!data?.total) return null;
  return (
    <section>
      <div className="block-head">
        <h2>
          <Trans>Deals closing this month</Trans>
        </h2>
        <span className="muted num">{data.total}</span>
      </div>
      <div className="list">
        {data.deals.map((d) => (
          <a key={d.id} className="row" href={link(`deals?deal=${d.id}`)}>
            <span className="title">
              {d.name}
              <span className="under">{d.customerName}</span>
            </span>
            <span className="desk-only">
              <StageName deal={d} stages={setup?.stages ?? []} />
            </span>
            <span className="num nowrap">{f.money(d.value, d.currency)}</span>
            <span className={d.closes < isoDay() ? "late nowrap" : "muted nowrap"}>{f.shortDate(d.closes)}</span>
          </a>
        ))}
      </div>
    </section>
  );
}

// Activity is the latest from all customers.
export function Activity() {
  const { data, reload } = useLoad(() => api.entries({ limit: 10 }));
  useLive(TOPIC, () => void reload());
  if (!data?.entries.length) return null;
  return (
    <section>
      <div className="block-head">
        <h2>
          <Trans>Recent activity</Trans>
        </h2>
      </div>
      <ol className="timeline">
        {data.entries.map((e) => (
          <Item key={e.id} entry={e} where />
        ))}
      </ol>
    </section>
  );
}
