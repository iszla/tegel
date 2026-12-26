<!-- @component The frame around every page: the menu, and the bar with search, New and notifications on top. -->
<script lang="ts">
  import House from "@lucide/svelte/icons/house";
  import Settings from "@lucide/svelte/icons/settings";
  import type { Component } from "svelte";
  import AppShell from "../tegel/ui/AppShell.svelte";
  import Button from "../tegel/ui/Button.svelte";
  import Empty from "../tegel/ui/Empty.svelte";
  import Icon from "../tegel/ui/Icon.svelte";
  import Menu from "../tegel/ui/Menu.svelte";
  import MenuItem from "../tegel/ui/MenuItem.svelte";
  import type { NavGroup, NavItem } from "../tegel/ui/nav";
  import { theme } from "../tegel/ui/page.svelte";
  import Pages from "../tegel/ui/Pages.svelte";
  import SearchButton from "../tegel/ui/SearchButton.svelte";
  import { toast } from "../tegel/ui/toast.svelte";
  import UserMenu from "../tegel/ui/UserMenu.svelte";
  import { api, type Company } from "./api";
  import { workspace } from "./current.svelte";
  import { t } from "./language.svelte";
  import { link, openPages } from "./nav";
  import Notices from "./Notices.svelte";
  import Search from "./Search.svelte";

  const { areas, can } = workspace;
  const me = $derived(workspace.me);
  const settings = () => import("./Settings.svelte");
  const router = openPages([
    { path: "", load: () => import("./Home.svelte") },
    // svelte-ignore state_referenced_locally (what the service has doesn't change)
    ...(me.automates ? [{ path: "settings/automations/log", load: settings }, { path: "settings/automations/:id", perm: "workspace.admin", load: () => import("./Automation.svelte") }] : []),
    { path: "settings/:section?/:rest?", load: settings },
    ...areas.flatMap((area) => area.pages),
  ]);
  for (const { start } of areas) start?.();

  let searching = $state(false);
  let creating = $state.raw<Component<{ onclose: () => void }>>();
  const create = $derived(areas.flatMap((area) => area.create ?? []).filter((c) => can(c.perm)));
  const home = $derived<NavItem>({ href: link(""), label: t("Home"), icon: House, exact: true });
  const groups = $derived<NavGroup[]>([
    { items: [home] },
    ...areas
      .map(({ label, menu = [] }) => ({
        label: label && t(label),
        items: menu.filter((m) => can(m.perm)).map((m) => ({ href: link(m.path), label: t(m.label), icon: m.icon, count: m.count?.() })),
      }))
      .filter((group) => group.items.length > 0),
    { items: [{ href: link("settings"), label: t("Settings"), icon: Settings }] },
  ]);
  const dock = $derived([home, ...groups.slice(1, -1).flatMap((group) => group.items).slice(0, 3)]);

  // The menu changes the theme here; the server keeps it for the next time.
  // svelte-ignore state_referenced_locally (what it is from the start)
  let kept = me.theme;
  $effect(() => {
    const chosen = theme.choice === "system" ? "" : theme.choice;
    if (chosen === kept) return;
    kept = chosen;
    api.setChoices({ language: workspace.me.chosenLanguage, email: workspace.me.email, theme: chosen }).catch((e: Error) => toast.bad(e.message));
  });

  function onkeydown(event: KeyboardEvent) {
    if (!(event.metaKey || event.ctrlKey) || event.key.toLowerCase() !== "k") return;
    event.preventDefault();
    searching = !searching;
  }

  const nameOf = (company: Company) => company.name || t("Your company");
  /** The workspace of another company. A host's address comes without a port, so a development server's is kept. */
  const addressOf = ({ base }: Company) => (base.startsWith("//") && window.location.port ? `${base}:${window.location.port}/app` : `${base}/app`);
</script>

<svelte:window {onkeydown} />

{#snippet down()}<Icon name="down" />{/snippet}
{#snippet plus()}<Icon name="plus" /><span class="wide">{t("New")}</span>{/snippet}
{#snippet nowhere()}
  <Empty title={t("This page doesn't exist")}>
    {#snippet actions()}<Button href={link("")}>{t("Go to the first page")}</Button>{/snippet}
  </Empty>
{/snippet}
{#snippet companies()}
  <Menu button={down} label={t("{company}, switch company", { company: nameOf(me.company) })} variant="ghost" small square>
    <!-- Without a name, the id tells companies apart. -->
    {#each me.companies as company (company.id)}<MenuItem href={addressOf(company)} checked={company.id === me.company.id}>{company.name || company.id}</MenuItem>{/each}
  </Menu>
{/snippet}
{#snippet sides()}
  {#each areas as { id, Side } (id)}{#if Side}<Side />{/if}{/each}
{/snippet}

<AppShell home={link("")} {groups} dock={dock.length > 1 ? dock : undefined} path={router.path} switcher={me.companies.length > 1 ? companies : undefined} more={areas.some((area) => area.Side) ? sides : undefined}>
  {#snippet brand()}<span class="logo" aria-hidden="true">{(me.company.name || me.company.id)[0].toUpperCase()}</span><span class="name">{nameOf(me.company)}</span>{/snippet}
  {#snippet search()}<SearchButton label={t("Search")} onclick={() => { searching = true; }} />{/snippet}
  {#snippet tools()}
    {#if create.length}
      <Menu button={plus} label={t("New")} align="end">
        {#each create as { label, icon, Dialog } (label.message)}<MenuItem {icon} onclick={() => { creating = Dialog; }}>{t(label)}</MenuItem>{/each}
      </Menu>
    {/if}
    <Notices />
    <UserMenu name={me.name || me.id} id={me.id} sub={me.email} onsignout={() => void api.signOut()} />
  {/snippet}
  {#if can(router.page?.route.perm)}<Pages {router} missing={nowhere} />{:else}{@render nowhere()}{/if}
</AppShell>
<Search bind:open={searching} />
{#if creating}{const Dialog = $derived(creating)}<Dialog onclose={() => { creating = undefined; }} />{/if}

<style>
  .logo {
    display: grid;
    place-items: center;
    flex: none;
    width: 1.6rem;
    height: 1.6rem;
    border-radius: var(--radius);
    background: var(--ink);
    color: var(--bg);
    font-size: 0.8rem;
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  @media (max-width: 48rem) {
    .wide {
      display: none;
    }
  }
</style>
