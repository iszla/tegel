// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:a37fe0032bcb16ae96894a4841810576da71aed7d73ac5741d065998f523ff1d
/** Round numbers for an axis, from 0 to at or just above `most`; `whole` for what is counted, such as books. */
export function ticks(most: number, whole = false, count = 4) {
  if (!(most > 0)) return [0, 1]
  const rough = most / count
  const unit = 10 ** Math.floor(Math.log10(rough))
  const step = [1, 2, 2.5, 5, 10].map((n) => n * unit).find((n) => n >= rough * 0.999 && (!whole || Number.isInteger(n)))!
  return Array.from({ length: Math.ceil(most / step - 1e-9) + 1 }, (_, i) => Number((i * step).toPrecision(12)))
}

/** The theme has six colours. A seventh series belongs in "Other". */
export const seriesColor = (index: number) => `var(--chart-${Math.min(index, 5) + 1})`
