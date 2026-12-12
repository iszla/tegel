import { useState, type ReactNode } from "react";
import { Plural, Trans, useLingui } from "@lingui/react/macro";
import { Choice, Empty, Failure, MemberSelect, PageHead, useFormat, useLoad, useQuery } from "../workspace";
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

// ticks are round numbers from 0 to at least top.
function ticks(top: number): number[] {
  const step = [1, 2, 2.5, 5, 10].map((n) => n * 10 ** Math.floor(Math.log10(top / 4))).find((s) => s * 4 >= top) ?? top;
  return [0, 1, 2, 3, 4].map((i) => i * step).filter((_, i, all) => i === 0 || all[i - 1] < top);
}

function Decided({ report: r, table }: View) {
  const { t } = useLingui();
  const f = useFormat();
  const [at, setAt] = useState<number>();
  if (!r.months.some((m) => m.won.count || m.lost.count)) return <Empty title={<Trans>No deals decided in the last 12 months</Trans>} />;
  if (table) {
    return (
      <Table
        heads={[t`Month`, t({ message: "Won", context: "several deals" }), t`Value won`, t({ message: "Lost", context: "several deals" }), t`Value lost`]}
        rows={r.months.map((m) => ({ key: m.month, cells: [<span className="first-up">{f.month(m.month)}</span>, m.won.count, f.money(m.won.value, r.currency, true), m.lost.count, f.money(m.lost.value, r.currency, true)] }))}
      />
    );
  }
  const scale = ticks(Math.max(...r.months.flatMap((m) => [m.won.value, m.lost.value]), 100));
  const top = scale[scale.length - 1];
  const height = (v: number) => `${(v / top) * 100}%`;
  const shown = at === undefined ? undefined : r.months[at];
  return (
    <>
      <div className="legend">
        <span>
          <i className="won" />
          <Trans context="several deals">Won</Trans>
        </span>
        <span>
          <i className="lost" />
          <Trans context="several deals">Lost</Trans>
        </span>
      </div>
      <div className="columns" role="group" aria-label={t`Won and lost`} onPointerLeave={() => setAt(undefined)}>
        {scale.map((v) => (
          <span key={v} className="grid-line" style={{ bottom: `calc(24px + (100% - 24px) * ${v / top})` }}>
            <span className="num">{f.money(v, r.currency, true)}</span>
          </span>
        ))}
        {r.months.map((m, i) => (
          <div
            key={m.month}
            className={at === i ? "column on" : "column"}
            tabIndex={0}
            aria-label={`${f.month(m.month)}: ${t({ message: "Won", context: "several deals" })} ${f.money(m.won.value, r.currency, true)}, ${t({ message: "Lost", context: "several deals" })} ${f.money(m.lost.value, r.currency, true)}`}
            onPointerEnter={() => setAt(i)}
            onFocus={() => setAt(i)}
            onBlur={() => setAt(undefined)}
          >
            <div className="pair">
              <i className="won" style={{ height: height(m.won.value) }} />
              <i className="lost" style={{ height: height(m.lost.value) }} />
            </div>
            <span className="muted sm">{f.shortMonth(m.month)}</span>
          </div>
        ))}
        {shown && at !== undefined && (
          <div className={at > 6 ? "column-tip left" : "column-tip"} style={{ "--at": at } as React.CSSProperties}>
            <b className="first-up">{f.month(shown.month)}</b>
            <span>
              <i className="won" />
              {f.money(shown.won.value, r.currency, true)} · <Deals n={shown.won.count} />
            </span>
            <span>
              <i className="lost" />
              {f.money(shown.lost.value, r.currency, true)} · <Deals n={shown.lost.count} />
            </span>
          </div>
        )}
      </div>
    </>
  );
}
