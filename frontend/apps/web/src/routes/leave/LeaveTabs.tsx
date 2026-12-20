import { useTranslation } from "react-i18next";
import { NavLink } from "react-router";

/** Switches between my leave and the team calendar. */
export function LeaveTabs() {
  const { t } = useTranslation();
  return (
    <nav aria-label={t("leave.sections")} className="tabs">
      <NavLink to="/leave" end>
        {t("leave.mine")}
      </NavLink>
      <NavLink to="/leave/team">{t("leave.team")}</NavLink>
    </nav>
  );
}
