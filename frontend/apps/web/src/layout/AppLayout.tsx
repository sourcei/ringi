import { useEffect, useRef, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { NavLink, Outlet, useLocation } from "react-router";

import { useUnreadCount } from "../api/notifications";
import { useAuth } from "../auth/AuthProvider";
import { visibleNav, type NavItem } from "../nav";
import { useInstallPrompt } from "../pwa/install";
import { Mark, NavIcon } from "./icons";
import { ThemeSwitch } from "./ThemeSwitch";
import { initials } from "./initials";
import { useMedia } from "./useMedia";
import { AppVersion } from "./AppVersion";

/** Screens used every day; on phones they get the bottom tab bar. */
const PRIMARY = ["/", "/attendance", "/leave", "/inbox"];

function NavItemLink({ item, badge }: { item: NavItem; badge?: number }) {
  const { t } = useTranslation();
  return (
    <NavLink to={item.to} end={item.to === "/"} className="navlink">
      <NavIcon name={item.to} />
      <span className="navlink__label">{t(item.labelKey)}</span>
      {badge ? <span className="navlink__badge">{badge > 99 ? "99+" : badge}</span> : null}
    </NavLink>
  );
}

function Bell({ unread, withLabel }: { unread: number; withLabel?: boolean }) {
  const { t } = useTranslation();
  return (
    <NavLink
      to="/notifications"
      className={withLabel ? "navlink bell" : "bell bell--icon"}
      aria-label={unread > 0 ? t("nav.notificationsUnread", { count: unread }) : t("nav.notifications")}
    >
      <NavIcon name={"/notifications"} />
      {withLabel && <span className="navlink__label">{t("nav.notifications")}</span>}
      {unread > 0 && <span className="bell__count">{unread > 99 ? "99+" : unread}</span>}
    </NavLink>
  );
}

export function AppLayout() {
  const { t } = useTranslation();
  const { session, logout } = useAuth();
  const items = visibleNav(session?.roles ?? []);
  const unread = useUnreadCount();
  const install = useInstallPrompt();
  const compact = useMedia("(max-width: 59.99rem)");
  const name = session?.user.full_name ?? "";

  const user = (
    <div className="userchip">
      <span className="avatar" aria-hidden="true">
        {initials(name)}
      </span>
      <span className="userchip__text">
        <span className="userchip__name">{name}</span>
        <span className="userchip__org">{session?.tenant.name}</span>
      </span>
    </div>
  );

  return (
    <div className={compact ? "shell shell--compact" : "shell"}>
      <a className="skip-link" href="#main">
        {t("app.skipToContent")}
      </a>
      {compact ? (
        <header className="topbar">
          <span className="brand">
            <Mark size={30} />
            <span className="brand__text">
              <span className="wordmark">{t("app.name")}</span>
              <span className="brand__org">{session?.tenant.name}</span>
            </span>
          </span>
          <Bell unread={unread} />
        </header>
      ) : (
        <aside className="rail">
          <span className="brand">
            <Mark />
            <span className="brand__text">
              <span className="wordmark">{t("app.name")}</span>
              <span className="brand__org">{session?.tenant.name}</span>
            </span>
          </span>
          <nav aria-label={t("nav.label")} className="rail__nav">
            {items.map((item) => (
              <NavItemLink key={item.to} item={item} />
            ))}
            <Bell unread={unread} withLabel />
          </nav>
          <div className="rail__foot">
            {install && (
              <button type="button" className="navlink" onClick={() => void install()}>
                <NavIcon name="install" />
                <span className="navlink__label">{t("app.install")}</span>
              </button>
            )}
            <div className="account">
              <div className="account__row">
                {user}
                <button type="button" className="account__out" aria-label={t("nav.signOut")} title={t("nav.signOut")} onClick={() => void logout()}>
                  <NavIcon name="signOut" />
                </button>
              </div>
              <ThemeSwitch compact iconOnly />
            </div>
            <AppVersion />
          </div>
        </aside>
      )}
      <main id="main" className="shell__main" tabIndex={-1}>
        <Outlet />
      </main>
      {compact && <TabBar items={items} user={user} install={install} onSignOut={() => void logout()} />}
    </div>
  );
}

function TabBar({ items, user, install, onSignOut }: { items: NavItem[]; user: ReactNode; install: ReturnType<typeof useInstallPrompt>; onSignOut: () => void }) {
  const { t } = useTranslation();
  const location = useLocation();
  const sheet = useRef<HTMLDialogElement>(null);
  const [open, setOpen] = useState(false);
  const primary = items.filter((i) => PRIMARY.includes(i.to));
  const rest = items.filter((i) => !PRIMARY.includes(i.to));
  const restActive = rest.some((i) => location.pathname.startsWith(i.to));

  useEffect(() => {
    sheet.current?.close();
  }, [location.pathname]);

  return (
    <>
      <nav aria-label={t("nav.label")} className="tabbar">
        {primary.map((item) => (
          <NavLink key={item.to} to={item.to} end={item.to === "/"} className="tab">
            <NavIcon name={item.to} />
            <span className="tab__label">{t(item.labelKey)}</span>
          </NavLink>
        ))}
        <button
          type="button"
          className={restActive || open ? "tab active" : "tab"}
          aria-haspopup="dialog"
          aria-expanded={open}
          onClick={() => sheet.current?.showModal?.()}
        >
          <NavIcon name="more" />
          <span className="tab__label">{t("nav.more")}</span>
        </button>
      </nav>
      <dialog
        ref={sheet}
        className="sheet"
        aria-label={t("nav.more")}
        onClose={() => setOpen(false)}
        onCancel={() => setOpen(false)}
        onClick={(e) => e.target === e.currentTarget && sheet.current?.close()}
        onToggle={(e) => setOpen((e.currentTarget as HTMLDialogElement).open)}
      >
        <div className="sheet__body">
          <div className="sheet__head">
            {user}
            <button type="button" className="sheet__close" aria-label={t("nav.closeMenu")} onClick={() => sheet.current?.close()}>
              <NavIcon name="close" />
            </button>
          </div>
          <div className="sheet__nav">
            {rest.map((item) => (
              <NavItemLink key={item.to} item={item} />
            ))}
            {install && (
              <button type="button" className="navlink" onClick={() => void install()}>
                <NavIcon name="install" />
                <span className="navlink__label">{t("app.install")}</span>
              </button>
            )}
            <ThemeSwitch compact />
            <button type="button" className="navlink navlink--quiet" onClick={onSignOut}>
              <NavIcon name="signOut" />
              <span className="navlink__label">{t("nav.signOut")}</span>
            </button>
            <AppVersion />
          </div>
        </div>
      </dialog>
    </>
  );
}
