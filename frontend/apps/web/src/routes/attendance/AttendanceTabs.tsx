import { useTranslation } from "react-i18next";
import { NavLink } from "react-router";

import { useAuth } from "../../auth/AuthProvider";

/** Switches between my attendance and the team view (managers and HR). */
export function AttendanceTabs() {
  const { t } = useTranslation();
  const { hasRole } = useAuth();
  if (!hasRole("manager", "hr_admin", "tenant_admin")) return null;
  return (
    <nav aria-label={t("attendance.sections")} className="tabs">
      <NavLink to="/attendance" end>
        {t("attendance.mine")}
      </NavLink>
      <NavLink to="/attendance/team">{t("attendance.team")}</NavLink>
    </nav>
  );
}
