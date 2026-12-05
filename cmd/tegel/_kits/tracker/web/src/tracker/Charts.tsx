import { useState, type ReactNode } from "react";

// Small SVG charts for reports. Marks stretch in an SVG; text stays HTML
// so it never scales (see .plot in ui.css). Every chart has a hover layer
// and is paired with a table view by its caller.

export type Series = { name: string; colour: string; values: number[] };

export function niceTicks(max: number): number[] {
  if (max <= 0) return [0, 1];
  const raw = max / 4;
  const p = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * p).find((s) => s >= raw) ?? raw;
  const out: number[] = [];
  for (let v = 0; v <= max + step * 0.999; v += step) out.push(Math.round(v * 100) / 100);
  return out;
}

const fmt = (n: number) => (Math.round(n * 10) / 10).toLocaleString();

function Frame(props: { ticks: number[]; labels: string[]; height?: number; children: ReactNode; ends?: ReactNode; xEvery?: number }) {
  const top = props.ticks[props.ticks.length - 1];
  const every = props.xEvery ?? Math.max(1, Math.ceil(props.labels.length / 7));
  const n = props.labels.length;
  return (
    <div className="plot">
      <div className="plot-area" style={{ height: props.height ?? 260 }}>
        {props.ticks.map((t) => (
          <span key={t}>
            <i style={{ position: "absolute", left: 0, right: 0, top: `${100 - (t / top) * 100}%`, borderTop: "1px solid var(--grid)" }} />
            <span className="ax-y" style={{ top: `${100 - (t / top) * 100}%` }}>
              {fmt(t)}
            </span>
          </span>
        ))}
        {props.children}
        {props.ends && <div className="dls">{props.ends}</div>}
      </div>
      <div className="ax-xrow">
        {props.labels.map((l, i) =>
          i % every === 0 || i === n - 1 ? (
            <span key={i} className="ax-x" style={{ left: `${n === 1 ? 50 : (i / (n - 1)) * 100}%` }}>
              {l}
            </span>
          ) : null,
        )}
      </div>
    </div>
  );
}

function Tip({ x, title, rows }: { x: number; title: string; rows: { name: string; colour: string; value: string }[] }) {
  const right = x > 60;
  return (
    <>
      <i className="cross" style={{ left: `${x}%` }} />
      <div className="tip" style={right ? { right: `calc(${100 - x}% + 10px)` } : { left: `calc(${x}% + 10px)` }}>
        <div style={{ fontWeight: 650, marginBottom: 4 }}>{title}</div>
        {rows.map((r) => (
          <div key={r.name} className="tip-row">
            <i style={{ background: r.colour }} />
            {r.name}
            <b>{r.value}</b>
          </div>
        ))}
      </div>
    </>
  );
}

// hover maps the pointer to the nearest of n evenly spaced points.
function useHover(n: number) {
  const [at, setAt] = useState<number | null>(null);
  const props = {
    onPointerMove: (e: React.PointerEvent<HTMLDivElement>) => {
      const r = e.currentTarget.getBoundingClientRect();
      setAt(n <= 1 ? 0 : Math.max(0, Math.min(n - 1, Math.round(((e.clientX - r.left) / r.width) * (n - 1)))));
    },
    onPointerLeave: () => setAt(null),
  };
  return [at, props] as const;
}

export function Legend({ series }: { series: { name: string; colour: string; dash?: boolean }[] }) {
  if (series.length < 2) return null;
  return (
    <div className="legend">
      {series.map((s) => (
        <span key={s.name}>
          <i style={s.dash ? { width: 14, height: 0, borderTop: `2px dashed ${s.colour}`, borderRadius: 0 } : { background: s.colour }} />
          {s.name}
        </span>
      ))}
    </div>
  );
}

const x = (i: number, n: number) => (n === 1 ? 50 : (i / (n - 1)) * 100);

// StackedArea stacks series bottom-up (first series at the bottom).
export function StackedArea({ series, labels, unit, label }: { series: Series[]; labels: string[]; unit: string; label: string }) {
  const n = labels.length;
  const totals = labels.map((_, i) => series.reduce((s, x) => s + x.values[i], 0));
  const ticks = niceTicks(Math.max(...totals, 0));
  const top = ticks[ticks.length - 1];
  const y = (v: number) => 100 - (v / top) * 100;
  const [at, hover] = useHover(n);
  const base = labels.map(() => 0);
  const shapes = series.map((s) => {
    const lo = [...base];
    s.values.forEach((v, i) => (base[i] += v));
    const upper = base.map((v, i) => `${x(i, n)},${y(v)}`);
    const lower = lo.map((v, i) => `${x(i, n)},${y(v)}`).reverse();
    return { s, points: [...upper, ...lower].join(" ") };
  });
  let cum = 0;
  return (
    <div role="img" aria-label={label} {...hover}>
      <Frame
        ticks={ticks}
        labels={labels}
        ends={series.map((s) => {
          const v = s.values[n - 1] ?? 0;
          const mid = cum + v / 2;
          cum += v;
          return v > top * 0.06 ? (
            <span key={s.name} className="dl" style={{ top: `${y(mid)}%` }}>
              {s.name} <b>{fmt(v)}</b>
            </span>
          ) : null;
        })}
      >
        <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
          {shapes.map(({ s, points }) => (
            <polygon
              key={s.name}
              points={points}
              fill={s.colour}
              fillOpacity={0.85}
              stroke="var(--surface)"
              strokeWidth={2}
              vectorEffect="non-scaling-stroke"
            />
          ))}
        </svg>
        {at !== null && (
          <Tip
            x={x(at, n)}
            title={labels[at]}
            rows={[...series].reverse().map((s) => ({ name: s.name, colour: s.colour, value: `${fmt(s.values[at])} ${unit}` }))}
          />
        )}
      </Frame>
    </div>
  );
}

// Lines draws each series as a 2px line; dashed series are references.
export function Lines({ series, labels, unit, label, dashed = [] }: { series: Series[]; labels: string[]; unit: string; label: string; dashed?: string[] }) {
  const n = labels.length;
  const ticks = niceTicks(Math.max(0, ...series.flatMap((s) => s.values)));
  const top = ticks[ticks.length - 1];
  const y = (v: number) => 100 - (v / top) * 100;
  const [at, hover] = useHover(n);
  return (
    <div role="img" aria-label={label} {...hover}>
      <Frame
        ticks={ticks}
        labels={labels}
        ends={series.map((s) => (
          <span key={s.name} className="dl" style={{ top: `${y(s.values[n - 1] ?? 0)}%` }}>
            {s.name} <b>{fmt(s.values[n - 1] ?? 0)}</b>
          </span>
        ))}
      >
        <svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
          {series.map((s) => (
            <polyline
              key={s.name}
              points={s.values.map((v, i) => `${x(i, n)},${y(v)}`).join(" ")}
              fill="none"
              stroke={s.colour}
              strokeWidth={2}
              strokeDasharray={dashed.includes(s.name) ? "5 4" : undefined}
              vectorEffect="non-scaling-stroke"
              strokeLinejoin="round"
            />
          ))}
        </svg>
        {at !== null && (
          <Tip x={x(at, n)} title={labels[at]} rows={series.map((s) => ({ name: s.name, colour: s.colour, value: `${fmt(s.values[at])} ${unit}` }))} />
        )}
      </Frame>
    </div>
  );
}

// Bars draws one or more series as grouped bars per label.
export function Bars({ series, labels, unit, label }: { series: Series[]; labels: string[]; unit: string; label: string }) {
  const n = labels.length;
  const ticks = niceTicks(Math.max(0, ...series.flatMap((s) => s.values)));
  const top = ticks[ticks.length - 1];
  const [at, setAt] = useState<number | null>(null);
  const slot = 100 / n;
  return (
    <div role="img" aria-label={label}>
      <div className="plot">
        <div className="plot-area" style={{ height: 240 }} onPointerLeave={() => setAt(null)}>
          {ticks.map((t) => (
            <span key={t}>
              <i style={{ position: "absolute", left: 0, right: 0, top: `${100 - (t / top) * 100}%`, borderTop: "1px solid var(--grid)" }} />
              <span className="ax-y" style={{ top: `${100 - (t / top) * 100}%` }}>
                {fmt(t)}
              </span>
            </span>
          ))}
          {labels.map((l, i) => (
            <div
              key={l + i}
              className="bar-slot"
              style={{ left: `${i * slot}%`, width: `${slot}%` }}
              onPointerEnter={() => setAt(i)}
              aria-label={`${l}: ${series.map((s) => `${s.name} ${fmt(s.values[i])}`).join(", ")}`}
            >
              {series.map((s) => (
                <i
                  key={s.name}
                  className="bar"
                  style={{
                    height: `${(s.values[i] / top) * 100}%`,
                    background: s.colour,
                    opacity: at === null || at === i ? 1 : 0.55,
                  }}
                />
              ))}
            </div>
          ))}
          {at !== null && (
            <div className="tip" style={(at + 0.5) * slot > 60 ? { right: `calc(${100 - at * slot}% + 6px)` } : { left: `calc(${(at + 1) * slot}% + 6px)` }}>
              <div style={{ fontWeight: 650, marginBottom: 4 }}>{labels[at]}</div>
              {series.map((s) => (
                <div key={s.name} className="tip-row">
                  <i style={{ background: s.colour }} />
                  {s.name}
                  <b>
                    {fmt(s.values[at])} {unit}
                  </b>
                </div>
              ))}
            </div>
          )}
        </div>
        <div className="ax-xrow">
          {labels.map((l, i) =>
            i % Math.max(1, Math.ceil(n / 8)) === 0 ? (
              <span key={l + i} className="ax-x" style={{ left: `${(i + 0.5) * slot}%` }}>
                {l}
              </span>
            ) : null,
          )}
        </div>
      </div>
    </div>
  );
}

// Dots is a scatter of points over time, with horizontal reference lines.
export function Dots(props: {
  points: { x: number; y: number; label: string }[];
  from: number;
  to: number;
  refs: { name: string; value: number }[];
  xLabels: { at: number; text: string }[];
  unit: string;
  label: string;
}) {
  const ticks = niceTicks(Math.max(1, ...props.points.map((p) => p.y), ...props.refs.map((r) => r.value)));
  const top = ticks[ticks.length - 1];
  const px = (v: number) => ((v - props.from) / Math.max(1, props.to - props.from)) * 100;
  const [at, setAt] = useState<number | null>(null);
  return (
    <div role="img" aria-label={props.label}>
      <div className="plot">
        <div className="plot-area" style={{ height: 260 }}>
          {ticks.map((t) => (
            <span key={t}>
              <i style={{ position: "absolute", left: 0, right: 0, top: `${100 - (t / top) * 100}%`, borderTop: "1px solid var(--grid)" }} />
              <span className="ax-y" style={{ top: `${100 - (t / top) * 100}%` }}>
                {fmt(t)}
              </span>
            </span>
          ))}
          {props.refs.map((r) => (
            <span key={r.name}>
              <i style={{ position: "absolute", left: 0, right: 0, top: `${100 - (r.value / top) * 100}%`, borderTop: "1.5px dashed var(--ink-2)" }} />
              <span className="dl" style={{ left: "calc(100% + 8px)", top: `${100 - (r.value / top) * 100}%` }}>
                {r.name} <b>{fmt(r.value)}</b>
              </span>
            </span>
          ))}
          {props.points.map((p, i) => (
            <i
              key={i}
              className="dot"
              style={{ left: `${px(p.x)}%`, top: `${100 - (p.y / top) * 100}%` }}
              onPointerEnter={() => setAt(i)}
              onPointerLeave={() => setAt(null)}
              aria-label={p.label}
            />
          ))}
          {at !== null && props.points[at] && (
            <div
              className="tip"
              style={
                px(props.points[at].x) > 60 ? { right: `calc(${100 - px(props.points[at].x)}% + 10px)` } : { left: `calc(${px(props.points[at].x)}% + 10px)` }
              }
            >
              {props.points[at].label}
              <div className="tip-row">
                <b style={{ marginLeft: 0 }}>
                  {fmt(props.points[at].y)} {props.unit}
                </b>
              </div>
            </div>
          )}
        </div>
        <div className="ax-xrow">
          {props.xLabels.map((l) => (
            <span key={l.at} className="ax-x" style={{ left: `${px(l.at)}%` }}>
              {l.text}
            </span>
          ))}
        </div>
      </div>
    </div>
  );
}
