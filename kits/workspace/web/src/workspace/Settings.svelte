<!-- @component The workspace's own sections of the settings, and those of its areas. -->
<script lang="ts">
  import Failure from "../tegel/ui/Failure.svelte";
  import PageHead from "../tegel/ui/PageHead.svelte";
  import SubNav from "../tegel/ui/SubNav.svelte";
  import type { Area } from "./area";
  import { title, workspace } from "./current.svelte";
  import { msg, t } from "./language.svelte";
  import { link, path } from "./nav";

  const own = $derived.by(() => {
    const sections: NonNullable<Area["settings"]> = [
      { path: "", label: msg("General"), load: () => import("./General.svelte") },
      { path: "members", label: msg("Members"), load: () => import("./Members.svelte") },
      { path: "notifications", label: msg("Notifications"), load: () => import("./NoticeSettings.svelte") },
    ];
    if (workspace.me.assists) sections.push({ path: "assistants", label: msg("AI assistants"), load: () => import("./Assistants.svelte") });
    if (workspace.me.automates) sections.push({ path: "automations", label: msg("Automations"), wide: true, load: () => import("./Automations.svelte") });
    return sections;
  });
  // Areas without a heading of their own come first, right after these.
  const { areas } = workspace;
  const groups = $derived(
    [{ label: undefined, settings: own }, ...areas.filter((area) => !area.label), ...areas.filter((area) => area.label)]
      .map(({ label, settings = [] }) => ({ label, settings: settings.filter((s) => workspace.can(s.perm)) }))
      .filter((group) => group.settings.length > 0),
  );
  const sections = $derived(groups.flatMap((group) => group.settings));
  const address = (section: string) => link(section ? `settings/${section}` : "settings");

  const parts = $derived(path().split("/").slice(1));
  const chosen = $derived(parts[0] ?? "");
  // By its path: the sections are made anew when somebody's settings change.
  const at = $derived((sections.find((s) => s.path === chosen) ?? sections[0]).path);
  const current = $derived(sections.find((s) => s.path === at)!);
  const section = $derived.by(() => {
    void at;
    return current.load();
  });
  title(() => `${t(current.label)} · ${t("Settings")}`);
</script>

<div class="ui-stack">
  <PageHead title={t("Settings")} />
  <SubNav label={t("Settings")} path={address(at)} groups={groups.map((group) => ({ label: group.label && t(group.label), items: group.settings.map((s) => ({ href: address(s.path), label: t(s.label) })) }))}>
    {#key at}
      <div class={["section", current.wide && "wide"]}>
        {#await section then { default: Section }}
          <Section rest={parts.slice(1).join("/")} />
        {:catch}
          <Failure text={t("The server didn't answer")} onretry={() => window.location.reload()} />
        {/await}
      </div>
    {/key}
  </SubNav>
</div>

<style>
  .section {
    max-width: 46rem;
  }
  .wide {
    max-width: 58rem;
  }
</style>
