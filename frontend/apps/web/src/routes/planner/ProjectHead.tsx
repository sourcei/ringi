import { Tag } from "@ringi/ui";
import { useTranslation } from "react-i18next";
import { Link, NavLink } from "react-router";

import type { Board } from "./usePlanner";

/** A project's title, its board and list tabs, and its main actions. */
export function ProjectHead({ board }: { board: Board }) {
  const { t } = useTranslation();
  const p = board.project;
  return (
    <>
      <p className="breadcrumb">
        <Link to="/projects">{t("planner.title")}</Link>
      </p>
      <div className="page-head">
        <h1 id="project-title" className="page-title">
          {p.name} {p.archived && <Tag>{t("projects.archived")}</Tag>}
        </h1>
        <div className="page-head__actions">
          {board.can_manage && (
            <Link className="hx-button hx-button--secondary" to={`/projects/${p.id}/settings`}>
              {t("planner.settings")}
            </Link>
          )}
          {!p.archived && (
            <Link className="hx-button hx-button--primary" to={`/projects/${p.id}/issues/new`}>
              {t("planner.newIssue")}
            </Link>
          )}
        </div>
      </div>
      <nav aria-label={t("planner.views")} className="tabs">
        <NavLink to={`/projects/${p.id}`} end>
          {t("planner.board")}
        </NavLink>
        <NavLink to={`/projects/${p.id}/list`}>{t("planner.list")}</NavLink>
      </nav>
    </>
  );
}
