import { useMemo } from "react";
import { plural } from "@lingui/core/macro";
import { useLingui } from "@lingui/react/macro";
import { useFormat } from "../workspace";

const tenth = (n: number) => Math.round(n * 10) / 10;

// useWords writes counts, with at most one decimal, and dates in the
// reader's language.
export function useWords() {
  const { t } = useLingui();
  const f = useFormat();
  return useMemo(
    () => ({
      num: (n: number) => f.number(tenth(n)),
      percent: f.percent,
      day: f.shortDate,
      range: (from: string, to: string) => `${f.shortDate(from)} – ${f.shortDate(to)}`,
      tasks: (n: number) => t`${plural(tenth(n), { one: "# task", other: "# tasks" })}`,
      points: (n: number) => t`${plural(tenth(n), { one: "# point", other: "# points" })}`,
      days: (n: number) => t`${plural(tenth(n), { one: "# day", other: "# days" })}`,
    }),
    [t, f],
  );
}
