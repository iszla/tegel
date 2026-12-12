import { Fragment, useEffect, useState, type ReactNode } from "react";
import { useLingui, Trans } from "@lingui/react/macro";
import { Check, ChevronDown, ChevronRight, House, LogOut, Menu as MenuIcon, Plus, Search as SearchIcon, Settings, X, type LucideIcon } from "lucide-react";
import { api, type Company } from "./api";
import type { MenuItem } from "./area";
import { useWorkspace, type Crumb } from "./context";
import { Inbox } from "./Inbox";
import { link, usePath } from "./nav";
import { Avatar, Menu } from "./ui";

// Shell is the frame around every page: the menu to the left (a drawer on
// phones, with the first four pages at the bottom), and the bar with
// search and New on top.
export function Shell({ crumb, onSearch, onCreate, children }: { crumb: Crumb; onSearch: () => void; onCreate: (Dialog: CreateDialog) => void; children: ReactNode }) {
  const { t } = useLingui();
  const { me, areas, can } = useWorkspace();
  const path = usePath();
  const [drawer, setDrawer] = useState(false);
  useEffect(() => setDrawer(false), [path]);
  const items = areas.flatMap((a) => a.menu ?? []).filter((m) => can(m.perm));
  const create = areas.flatMap((a) => a.create ?? []).filter((c) => can(c.perm));
  const on = (p: string) => (p ? path === p || path.startsWith(p + "/") : path === "");
  const item = items.find((m) => on(m.path));
  const section = crumb.under ?? (item ? t(item.label) : on("settings") ? t`Settings` : path === "" ? t`Home` : "");
  const sectionPath = crumb.path ?? item?.path;
  useEffect(() => {
    document.title = [crumb.name, section, me.company.name].filter(Boolean).join(" · ");
  }, [crumb.name, section, me.company.name]);
  return (
    <div className="shell">
      <nav className={drawer ? "side open" : "side"} aria-label={t`Menu`} onKeyDown={(e) => e.key === "Escape" && setDrawer(false)}>
        <div className="company">
          <CompanySwitcher />
          <button type="button" className="btn btn-icon btn-ghost phone-only" aria-label={t`Close menu`} onClick={() => setDrawer(false)}>
            <X className="ic" />
          </button>
        </div>
        <Link path="" icon={House} on={on("")}>
          <Trans>Home</Trans>
        </Link>
        {areas.map((a) => (
          <Fragment key={a.id}>
            {a.label && (a.menu ?? []).some((m) => can(m.perm)) && <div className="side-head">{t(a.label)}</div>}
            {(a.menu ?? [])
              .filter((m) => can(m.perm))
              .map((m) => (
                <ItemLink key={m.path} item={m} on={on(m.path)} />
              ))}
            {a.Side && <a.Side />}
          </Fragment>
        ))}
        <div className="side-foot">
          <Link path="settings" icon={Settings} on={on("settings")}>
            <Trans>Settings</Trans>
          </Link>
          <div className="side-item me">
            <Avatar id={me.id} name={me.name || me.id} />
            <span className="side-name">{me.name || me.id}</span>
            <button type="button" className="btn btn-icon btn-ghost" aria-label={t`Sign out`} title={t`Sign out`} onClick={() => void api.signOut()}>
              <LogOut className="ic" />
            </button>
          </div>
        </div>
      </nav>
      {drawer && <div className="scrim" onClick={() => setDrawer(false)} />}
      <div className="main">
        <header className="top">
          <button type="button" className="btn btn-icon btn-ghost phone-only" aria-label={t`Open menu`} onClick={() => setDrawer(true)}>
            <MenuIcon className="ic" />
          </button>
          <div className="crumbs">
            {crumb.name && sectionPath !== undefined ? (
              <>
                <a href={link(sectionPath)}>{section}</a>
                <ChevronRight className="ic" />
                <b>{crumb.name}</b>
              </>
            ) : (
              <b>{section}</b>
            )}
          </div>
          <button type="button" className="search" aria-label={t`Search`} onClick={onSearch}>
            <SearchIcon className="ic" />
            <span className="desk-only">
              <Trans>Search</Trans>
            </span>
            <span className="kbd desk-only">Ctrl K</span>
          </button>
          <Inbox />
          {create.length > 0 && (
            <Menu
              className="btn btn-primary"
              label={t`New`}
              button={
                <>
                  <Plus className="ic" />
                  <span className="desk-only">
                    <Trans>New</Trans>
                  </span>
                </>
              }
            >
              {create.map((c) => (
                <button type="button" key={t(c.label)} onClick={() => onCreate(c.Dialog)}>
                  <c.icon className="ic" />
                  {t(c.label)}
                </button>
              ))}
            </Menu>
          )}
        </header>
        <main className="content" key={path}>
          {children}
        </main>
        {items.length > 0 && (
          <nav className="tabs" aria-label={t`Pages`}>
            <Link path="" icon={House} on={on("")}>
              <Trans>Home</Trans>
            </Link>
            {items.slice(0, 3).map((m) => (
              <ItemLink key={m.path} item={m} on={on(m.path)} />
            ))}
          </nav>
        )}
      </div>
    </div>
  );
}

export type CreateDialog = NonNullable<ReturnType<typeof useWorkspace>["areas"][number]["create"]>[number]["Dialog"];

function Link({ path, icon: Icon, on, children }: { path: string; icon: LucideIcon; on: boolean; children: ReactNode }) {
  return (
    <a href={link(path)} className={on ? "side-item on" : "side-item"} aria-current={on ? "page" : undefined}>
      <Icon className="ic" />
      {children}
    </a>
  );
}

const noCount = () => 0;

function ItemLink({ item, on }: { item: MenuItem; on: boolean }) {
  const { t } = useLingui();
  const useCount = item.useCount ?? noCount; // the same hook on every render
  const count = useCount();
  return (
    <Link path={item.path} icon={item.icon} on={on}>
      {t(item.label)}
      {count > 0 && <span className="count">{count}</span>}
    </Link>
  );
}

// companyUrl is the workspace of another company. A host's address comes
// without a port, so a development server's is kept.
function companyUrl(c: Company): string {
  const port = window.location.port;
  return c.base.startsWith("//") && port ? `${c.base}:${port}/app` : `${c.base}/app`;
}

function CompanySwitcher() {
  const { t } = useLingui();
  const { me } = useWorkspace();
  const name = (c: Company) => c.name || t`Your company`;
  const badge = (c: Company) => (
    <span className="logo" aria-hidden="true">
      {(c.name || c.id)[0].toUpperCase()}
    </span>
  );
  if (me.companies.length < 2)
    return (
      <div className="company-name">
        {badge(me.company)}
        <span className="side-name">{name(me.company)}</span>
      </div>
    );
  return (
    <Menu
      align="left"
      className="company-name"
      label={t`${name(me.company)}, switch company`}
      button={
        <>
          {badge(me.company)}
          <span className="side-name">{name(me.company)}</span>
          <ChevronDown className="ic" />
        </>
      }
    >
      {me.companies.map((c) => (
        <a key={c.id} href={companyUrl(c)} aria-current={c.id === me.company.id ? "true" : undefined}>
          {badge(c)}
          {/* Without a name, the id tells companies apart. */}
          {c.name || c.id}
          {c.id === me.company.id && <Check className="ic end" />}
        </a>
      ))}
    </Menu>
  );
}
