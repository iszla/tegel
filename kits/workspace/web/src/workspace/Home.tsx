import { Trans } from "@lingui/react/macro";
import { useWorkspace } from "./context";
import { useFormat } from "./format";
import { Empty, PageHead } from "./ui";

// Home is the first page, made of the areas' parts.
export function Home() {
  const { me, areas, can } = useWorkspace();
  const format = useFormat();
  const parts = areas.flatMap((a) => (a.home ?? []).map((h, i) => ({ ...h, key: `${a.id}-${i}` }))).filter((h) => can(h.perm));
  const at = (place: string) => parts.filter((p) => p.place === place).map((p) => <p.Part key={p.key} />);
  const name = me.name.split(" ")[0];
  const hour = new Date().getHours();
  const greeting =
    hour < 5 || hour >= 18 ? <Trans>Good evening, {name}</Trans> : hour < 10 ? <Trans>Good morning, {name}</Trans> : hour < 13 ? <Trans>Hello, {name}</Trans> : <Trans>Good afternoon, {name}</Trans>;
  return (
    <>
      <PageHead title={name ? greeting : <Trans>Hello</Trans>} sub={<span className="first-up">{format.weekday(new Date())}</span>} />
      {parts.length === 0 && (
        <Empty title={<Trans>Nothing to show yet</Trans>}>
          <Trans>Your company's customers, deals and other work show up here.</Trans>
        </Empty>
      )}
      {at("top")}
      <div className={at("side").length > 0 ? "home" : ""}>
        <div className="stack">{at("main")}</div>
        <div className="stack">{at("side")}</div>
      </div>
    </>
  );
}
