import type { Role } from "@ringi/api-client";

export interface NavItem {
  to: string;
  labelKey: "nav.home" | "nav.attendance" | "nav.leave" | "nav.timesheets" | "nav.todos" | "nav.projects" | "nav.inbox" | "nav.profile" | "nav.people" | "nav.reports" | "nav.admin" | "nav.organisations";
  /** Roles that may see the item; empty means every signed-in user. */
  roles: Role[];
}

// Navigation is declared once and filtered by role. Modules add entries here
// as their screens land (leave, attendance, approvals …).
export const NAV_ITEMS: NavItem[] = [
  { to: "/", labelKey: "nav.home", roles: [] },
  { to: "/attendance", labelKey: "nav.attendance", roles: [] },
  { to: "/leave", labelKey: "nav.leave", roles: [] },
  { to: "/todos", labelKey: "nav.todos", roles: [] },
  { to: "/projects", labelKey: "nav.projects", roles: [] },
  { to: "/timesheets", labelKey: "nav.timesheets", roles: [] },
  { to: "/inbox", labelKey: "nav.inbox", roles: [] },
  { to: "/me", labelKey: "nav.profile", roles: [] },
  { to: "/people", labelKey: "nav.people", roles: ["manager", "hr_admin", "tenant_admin"] },
  { to: "/reports", labelKey: "nav.reports", roles: ["manager", "hr_admin", "tenant_admin"] },
  { to: "/admin", labelKey: "nav.admin", roles: ["hr_admin", "tenant_admin"] },
  { to: "/organisations", labelKey: "nav.organisations", roles: ["platform_admin"] },
];

export function visibleNav(roles: readonly Role[], items: NavItem[] = NAV_ITEMS): NavItem[] {
  return items.filter((item) => item.roles.length === 0 || item.roles.some((r) => roles.includes(r)));
}
