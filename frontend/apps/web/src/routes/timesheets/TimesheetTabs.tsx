import { useTranslation } from "react-i18next";
import { NavLink } from "react-router";

import { useAuth } from "../../auth/AuthProvider";

/** Switches between my week and the team view (managers and HR). */
export function TimesheetTabs() {
  const { t } = useTranslation();
  const { hasRole } = useAuth();
  if (!hasRole("manager", "hr_admin", "tenant_admin")) return null;
  return (
    <nav aria-label={t("timesheets.sections")} className="tabs">
      <NavLink to="/timesheets" end>
        {t("timesheets.mine")}
      </NavLink>
      <NavLink to="/timesheets/team">{t("timesheets.team")}</NavLink>
    </nav>
  );
}
