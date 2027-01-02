import { Alert, Button, CheckboxField, Tag } from "@ringi/ui";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate } from "react-router";

import { api } from "../../api/client";
import { problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { ProjectForm } from "../admin/ProjectsPage";

/** The projects whose board the caller can open. */
export function PlannerProjectsPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [archived, setArchived] = useState(false);
  const [adding, setAdding] = useState(false);
  const q = useInfiniteQuery({
    queryKey: ["projects", "planner", archived],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => unwrap(api.GET("/planner/projects", { params: { query: { cursor: pageParam, include_archived: archived || undefined } } })),
    getNextPageParam: (p) => p.next_cursor,
  });
  const items = q.data?.pages.flatMap((p) => p.items) ?? [];
  const canCreate = q.data?.pages[0]?.can_create ?? false;
  return (
    <section aria-labelledby="planner-title">
      <div className="page-head">
        <h1 id="planner-title" className="page-title">
          {t("planner.title")}
        </h1>
        {canCreate && !adding && (
          <div className="page-head__actions">
            <Button onClick={() => setAdding(true)}>{t("planner.newProject")}</Button>
          </div>
        )}
      </div>
      <p className="lede">{t("planner.lede")}</p>
      {adding && (
        <section className="panel" aria-label={t("planner.newProject")}>
          <ProjectForm onDone={(p) => (p ? navigate(`/projects/${p.id}`) : setAdding(false))} />
        </section>
      )}
      {q.isPending && <p role="status">{t("app.loading")}</p>}
      {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
      {q.isSuccess && items.length === 0 && <p className="empty">{t(canCreate ? "planner.noProjectsCreate" : "planner.noProjects")}</p>}
      {items.length > 0 && (
        <ul className="project-list">
          {items.map((p) => (
            <li key={p.id}>
              <Link to={`/projects/${p.id}`} className="project-list__link">
                <span className="project-list__key">{p.key}</span>
                <span className="project-list__name">{p.name}</span>
                {p.client_name && <span className="muted">{p.client_name}</span>}
                {p.archived && <Tag>{t("projects.archived")}</Tag>}
              </Link>
            </li>
          ))}
        </ul>
      )}
      {q.hasNextPage && (
        <Button variant="secondary" busy={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
          {t("common.loadMore")}
        </Button>
      )}
      <CheckboxField label={t("projects.showArchived")} checked={archived} onChange={(e) => setArchived(e.target.checked)} />
    </section>
  );
}
