import { useState, type CSSProperties, type ReactNode } from "react";
import { useFormat } from "./format";

// ticks are round numbers from 0 to at least top.
function ticks(top: number): number[] {
  const step = [1, 2, 2.5, 5, 10].map((n) => n * 10 ** Math.floor(Math.log10(top / 4))).find((s) => s * 4 >= top) ?? top;
  return [0, 1, 2, 3, 4].map((i) => i * step).filter((_, i, all) => i === 0 || all[i - 1] < top);
}

// Series are the chart's one or two kinds of amounts. Look is their colour.
export type Series = { name: string; look?: "won" | "lost" };

// Columns shows amounts for twelve months. What a month holds is shown when
// it is pointed at or focused; note adds to it.
export function Columns({ label, series, months, currency }: { label: string; series: Series[]; months: { month: string; values: number[]; note?: (series: number) => ReactNode }[]; currency: string }) {
  const f = useFormat();
  const [at, setAt] = useState<number>();
  const money = (v: number) => f.money(v, currency, true);
  const scale = ticks(Math.max(...months.flatMap((m) => m.values), 100));
  const top = scale[scale.length - 1];
  const look = (i: number) => series[i].look ?? "won";
  const shown = at === undefined ? undefined : months[at];
  return (
    <>
      {series.length > 1 && (
        <div className="legend">
          {series.map((s, i) => (
            <span key={s.name}>
              <i className={look(i)} />
              {s.name}
            </span>
          ))}
        </div>
      )}
      <div className="columns" role="group" aria-label={label} onPointerLeave={() => setAt(undefined)}>
        {scale.map((v) => (
          <span key={v} className="grid-line" style={{ bottom: `calc(24px + (100% - 24px) * ${v / top})` }}>
            <span className="num">{money(v)}</span>
          </span>
        ))}
        {months.map((m, i) => (
          <div
            key={m.month}
            className={at === i ? "column on" : "column"}
            tabIndex={0}
            aria-label={`${f.month(m.month)}: ${series.map((s, n) => `${s.name} ${money(m.values[n])}`).join(", ")}`}
            onPointerEnter={() => setAt(i)}
            onFocus={() => setAt(i)}
            onBlur={() => setAt(undefined)}
          >
            <div className="pair">
              {m.values.map((v, n) => (
                <i key={n} className={look(n)} style={{ height: `${(Math.max(v, 0) / top) * 100}%` }} />
              ))}
            </div>
            <span className="muted sm">{f.shortMonth(m.month)}</span>
          </div>
        ))}
        {shown && at !== undefined && (
          <div className={at > 6 ? "column-tip left" : "column-tip"} style={{ "--at": at } as CSSProperties}>
            <b className="first-up">{f.month(shown.month)}</b>
            {shown.values.map((v, i) => (
              <span key={i}>
                {series.length > 1 && <i className={look(i)} />}
                {money(v)}
                {shown.note && <> · {shown.note(i)}</>}
              </span>
            ))}
          </div>
        )}
      </div>
    </>
  );
}
