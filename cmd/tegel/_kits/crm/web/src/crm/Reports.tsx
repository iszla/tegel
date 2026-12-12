import type { ReactNode } from "react";
import { Plural, Trans, useLingui } from "@lingui/react/macro";
import { Choice, Columns, Empty, Failure, MemberSelect, PageHead, useFormat, useLoad, useQuery } from "../workspace";
import { api, type Report } from "./api";
import { useReason } from "./DealForm";

type Show = "" | "decided" | "forecast" | "reasons";

// Reports are sums of the deals, as a chart or a table.
export function Reports() {
  const { t } = useLingui();
  const [query, set] = useQuery();
  const show = (query.get("show") ?? "") as Show;
  const owner = query.get("owner") ?? "";
  const currency = query.get("currency") ?? "";
  const table = query.has("table");
  const { data, error } = useLoad(() => api.report({ owner, currency }), `${owner} ${currency}`);
  const View = { "": ByStage, decided: Decided, forecast: Forecast, reasons: Reasons }[show] ?? ByStage;
  return (
    <div className="reports">
      <PageHead title={<Trans>Reports</Trans>} />
      <div className="toolbar">
        <Choice
          label={t`Report`}
          value={show}
          options={[
            ["", t`Open deals by stage`],
            ["decided", t`Won and lost`],
            ["forecast", t`Expected income`],
            ["reasons", t`Why deals are lost`],
          ]}
          onChange={(v) => set({ show: v })}
        />
        <MemberSelect label={t`Responsible`} value={owner} none={t`Everyone's`} onChange={(v) => set({ owner: v })} />
        {data && data.currencies.length > 1 && (
          <select className="input" aria-label={t`Currency`} value={data.currency} onChange={(e) => set({ currency: e.target.value })}>
            {data.currencies.map((c) => (
              <option key={c}>{c}</option>
            ))}
          </select>
        )}
        <Choice
          label={t`Show as`}
          value={table ? "table" : ""}
          options={[
            ["", t`Chart`],
            ["table", t`Table`],
          ]}
          onChange={(v) => set({ table: v && "1" })}
        />
      </div>
      <Failure>{error}</Failure>
      {data && <View report={data} table={table} />}
    </div>
  );
}

type View = { report: Report; table: boolean };

function Table({ heads, rows }: { heads: string[]; rows: { key: string; cells: ReactNode[] }[] }) {
  return (
    <table className="tbl">
      <thead>
        <tr>
          {heads.map((h, i) => (
            <th key={h} className={i ? "r" : ""}>
              {h}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.map((r) => (
          <tr key={r.key}>
            {r.cells.map((c, i) => (
              <td key={i} className={i ? "r num nowrap" : ""}>
                {c}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

const Deals = ({ n }: { n: number }) => <Plural value={n} one="# deal" other="# deals" />;

// Bars are horizontal bars with the value at the end. More about one shows
// when it is pointed at or focused.
function Bars({ label, rows }: { label: string; rows: { key: string; name: ReactNode; value: number; text: string; tip: ReactNode }[] }) {
  const top = Math.max(...rows.map((r) => r.value), 1);
  return (
    <div className="hbars" role="list" aria-label={label}>
      {rows.map((r) => (
        <div key={r.key} className="hbar" role="listitem" tabIndex={0}>
          <span>{r.name}</span>
          <span className="hbar-track">
            <i style={{ width: `calc((100% - 120px) * ${r.value / top})` }} />
            <b className="num">{r.text}</b>
          </span>
          <span className="tip">{r.tip}</span>
        </div>
      ))}
    </div>
  );
}

function ByStage({ report: r, table }: View) {
  const { t } = useLingui();
  const f = useFormat();
  if (!r.stages.some((s) => s.sum.count)) return <Empty title={<Trans>No open deals</Trans>} />;
  if (table) {
    return (
      <Table
        heads={[t`Stage`, t`Deals`, t`Value`, t`Probability`, t`Expected`]}
        rows={r.stages.map((s) => ({ key: s.id, cells: [s.name, s.sum.count, f.money(s.sum.value, r.currency, true), `${s.probability} %`, f.money(Math.round((s.sum.value * s.probability) / 100), r.currency, true)] }))}
      />
    );
  }
  return (
    <Bars
      label={t`Open deals by stage`}
      rows={r.stages.map((s) => ({
        key: s.id,
        name: s.name,
        value: s.sum.value,
        text: f.money(s.sum.value, r.currency, true),
        tip: (
          <>
            <Deals n={s.sum.count} /> · <Trans>{s.probability} % probable</Trans>
          </>
        ),
      }))}
    />
  );
}

function Forecast({ report: r, table }: View) {
  const { t } = useLingui();
  const f = useFormat();
  if (!r.forecast.length) return <Empty title={<Trans>No open deals</Trans>} />;
  const month = (m: string) => (m ? <span className="first-up">{f.month(m)}</span> : t`No date`);
  if (table) {
    return <Table heads={[t`Month`, t`Deals`, t`Value`, t`Expected`]} rows={r.forecast.map((x) => ({ key: x.month, cells: [month(x.month), x.sum.count, f.money(x.sum.value, r.currency, true), f.money(x.expected, r.currency, true)] }))} />;
  }
  return (
    <>
      <p className="muted report-note">
        <Trans>The value of open deals times the probability of their stage, in the month they are expected to close.</Trans>
      </p>
      <Bars
        label={t`Expected income`}
        rows={r.forecast.map((x) => ({
          key: x.month,
          name: month(x.month),
          value: x.expected,
          text: f.money(x.expected, r.currency, true),
          tip: (
            <>
              <Deals n={x.sum.count} /> · <Trans>{f.money(x.sum.value, r.currency, true)} if all are won</Trans>
            </>
          ),
        }))}
      />
    </>
  );
}

function Reasons({ report: r, table }: View) {
  const { t } = useLingui();
  const f = useFormat();
  const reason = useReason();
  if (!r.reasons.length) return <Empty title={<Trans>No lost deals in the last 12 months</Trans>} />;
  if (table) return <Table heads={[t`Reason`, t`Deals`, t`Value`]} rows={r.reasons.map((x) => ({ key: x.reason, cells: [reason(x.reason), x.sum.count, f.money(x.sum.value, r.currency, true)] }))} />;
  return (
    <>
      <p className="muted report-note">
        <Trans>Number of deals lost in the last 12 months.</Trans>
      </p>
      <Bars label={t`Why deals are lost`} rows={r.reasons.map((x) => ({ key: x.reason, name: reason(x.reason), value: x.sum.count, text: f.number(x.sum.count), tip: f.money(x.sum.value, r.currency, true) }))} />
    </>
  );
}

function Decided({ report: r, table }: View) {
  const { t } = useLingui();
  const f = useFormat();
  if (!r.months.some((m) => m.won.count || m.lost.count)) return <Empty title={<Trans>No deals decided in the last 12 months</Trans>} />;
  if (table) {
    return (
      <Table
        heads={[t`Month`, t({ message: "Won", context: "several deals" }), t`Value won`, t({ message: "Lost", context: "several deals" }), t`Value lost`]}
        rows={r.months.map((m) => ({ key: m.month, cells: [<span className="first-up">{f.month(m.month)}</span>, m.won.count, f.money(m.won.value, r.currency, true), m.lost.count, f.money(m.lost.value, r.currency, true)] }))}
      />
    );
  }
  return (
    <Columns
      label={t`Won and lost`}
      currency={r.currency}
      series={[
        { name: t({ message: "Won", context: "several deals" }), look: "won" },
        { name: t({ message: "Lost", context: "several deals" }), look: "lost" },
      ]}
      months={r.months.map((m) => ({ month: m.month, values: [m.won.value, m.lost.value], note: (i) => <Deals n={i ? m.lost.count : m.won.count} /> }))}
    />
  );
}
