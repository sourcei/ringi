import { Alert, Button, CheckboxField, SelectField, TextField } from "@ringi/ui";
import { keepPreviousData, useInfiniteQuery } from "@tanstack/react-query";
import { useDeferredValue, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useParams } from "react-router";

import { api } from "../../api/client";
import { problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { DueDate, Labels, PriorityTag } from "./IssueBits";
import { ProjectHead } from "./ProjectHead";
import { PRIORITIES, TYPES, useBoard, type Board, type Issue } from "./usePlanner";

/** Every issue of a project, finished ones included, with filters. */
export function IssueListPage() {
  const { t } = useTranslation();
  const { id = "" } = useParams();
  const board = useBoard(id);
  return (
    <section aria-labelledby="project-title">
      {board.isPending && <p role="status">{t("app.loading")}</p>}
      {board.isError && <Alert tone="error">{problemMessage(t, board.error)}</Alert>}
      {board.data && (
        <>
          <ProjectHead board={board.data} />
          <IssueList board={board.data} />
        </>
      )}
    </section>
  );
}

function IssueList({ board }: { board: Board }) {
  const { t } = useTranslation();
  const [f, setF] = useState({ q: "", column: "", assignee: "", type: "", priority: "", label: "", open: true });
  const filters = useDeferredValue(f);
  const projectId = board.project.id;
  const q = useInfiniteQuery({
    queryKey: ["issues", projectId, filters],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET("/projects/{id}/issues", {
          params: {
            path: { id: projectId },
            query: {
              cursor: pageParam,
              q: filters.q.trim() || undefined,
              column_id: filters.column || undefined,
              assignee_id: filters.assignee || undefined,
              type: (filters.type || undefined) as Issue["type"] | undefined,
              priority: (filters.priority || undefined) as Issue["priority"] | undefined,
              label: filters.label.trim() || undefined,
              open_only: filters.open || undefined,
            },
          },
        }),
      ),
    getNextPageParam: (p) => p.next_cursor,
    placeholderData: keepPreviousData,
  });
  const items = q.data?.pages.flatMap((p) => p.items) ?? [];
  const columnName = new Map(board.columns.map((c) => [c.id, c.name]));
  const any = { value: "", label: t("planner.any") };
  return (
    <>
      <div className="issue-filters" role="search">
        <TextField label={t("planner.search")} type="search" value={f.q} maxLength={200} onChange={(e) => setF({ ...f, q: e.target.value })} />
        <SelectField label={t("planner.column")} value={f.column} onChange={(e) => setF({ ...f, column: e.target.value })} options={[any, ...board.columns.map((c) => ({ value: c.id, label: c.name }))]} />
        <SelectField label={t("planner.assignee")} value={f.assignee} onChange={(e) => setF({ ...f, assignee: e.target.value })} options={[any, ...board.members.map((m) => ({ value: m.employee_id, label: m.employee_name }))]} />
        <SelectField label={t("planner.typeLabel")} value={f.type} onChange={(e) => setF({ ...f, type: e.target.value })} options={[any, ...TYPES.map((x) => ({ value: x, label: t(`planner.type.${x}`) }))]} />
        <SelectField label={t("planner.priorityLabel")} value={f.priority} onChange={(e) => setF({ ...f, priority: e.target.value })} options={[any, ...PRIORITIES.map((x) => ({ value: x, label: t(`planner.priority.${x}`) }))]} />
        <TextField label={t("planner.label")} value={f.label} maxLength={30} onChange={(e) => setF({ ...f, label: e.target.value })} />
      </div>
      <CheckboxField label={t("planner.openOnly")} checked={f.open} onChange={(e) => setF({ ...f, open: e.target.checked })} />
      {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
      {q.isPending && <p role="status">{t("app.loading")}</p>}
      {q.isSuccess && items.length === 0 && <p className="empty">{t("planner.noMatches")}</p>}
      {items.length > 0 && (
        <div className="hx-table-wrap">
          <table className="hx-table hx-table--stack">
            <thead>
              <tr>
                <th scope="col">{t("planner.issue")}</th>
                <th scope="col">{t("planner.column")}</th>
                <th scope="col">{t("planner.assignee")}</th>
                <th scope="col">{t("planner.dueDate")}</th>
              </tr>
            </thead>
            <tbody>
              {items.map((i) => (
                <tr key={i.id}>
                  <td>
                    <span className="issue-row">
                      <span className="issue-key">{i.key}</span>
                      <Link to={`/projects/${projectId}/issues/${i.id}`}>{i.title}</Link>
                      <PriorityTag priority={i.priority} />
                      <Labels labels={i.labels} />
                    </span>
                  </td>
                  <td>{columnName.get(i.column_id)}</td>
                  <td>{i.assignee_name ?? t("planner.unassigned")}</td>
                  <td>
                    <DueDate issue={i} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {q.hasNextPage && (
        <Button variant="secondary" busy={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
          {t("common.loadMore")}
        </Button>
      )}
    </>
  );
}
