import { Button, SelectField, Tag, TextField } from "@ringi/ui";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useDeferredValue, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../../api/client";
import { problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { useAuth } from "../../auth/AuthProvider";

export function PeoplePage() {
  const { t } = useTranslation();
  const { hasRole } = useAuth();
  const isHR = hasRole("hr_admin", "tenant_admin");
  const [q, setQ] = useState("");
  const [status, setStatus] = useState<"" | "active" | "exited">("active");
  const query = useDeferredValue(q.trim());

  const list = useInfiniteQuery({
    queryKey: ["employees", { query, status }],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET("/employees", {
          params: { query: { q: query || undefined, status: status || undefined, cursor: pageParam, limit: 50 } },
        }),
      ),
    getNextPageParam: (last) => last.next_cursor,
  });
  const rows = list.data?.pages.flatMap((p) => p.items) ?? [];

  return (
    <section aria-labelledby="people-title">
      <header className="page-head">
        <div>
          <h1 id="people-title" className="page-title">
            {t("people.title")}
          </h1>
          <p className="lede">{isHR ? t("people.ledeHR") : t("people.ledeTeam")}</p>
        </div>
        {isHR && (
          <div className="page-head__actions">
            <Link className="hx-button hx-button--secondary" to="/people/import">
              {t("people.import")}
            </Link>
            <Link className="hx-button hx-button--primary" to="/people/new">
              {t("people.add")}
            </Link>
          </div>
        )}
      </header>

      <div className="filters">
        <TextField label={t("people.search")} type="search" value={q} onChange={(e) => setQ(e.target.value)} />
        <SelectField
          label={t("people.statusFilter")}
          value={status}
          onChange={(e) => setStatus(e.target.value as typeof status)}
          options={[
            { value: "active", label: t("employee.status.active") },
            { value: "exited", label: t("employee.status.exited") },
            { value: "", label: t("people.allStatuses") },
          ]}
        />
      </div>

      {list.isError && <p className="form-error">{problemMessage(t, list.error)}</p>}
      {list.isSuccess && rows.length === 0 && <p className="empty">{query ? t("people.noMatches") : t("people.empty")}</p>}
      {rows.length > 0 && (
        <div className="hx-table-wrap">
          <table className="hx-table">
            <thead>
              <tr>
                <th scope="col">{t("employee.name")}</th>
                <th scope="col">{t("employee.code")}</th>
                <th scope="col">{t("employee.designation")}</th>
                <th scope="col">{t("employee.department")}</th>
                <th scope="col">{t("employee.manager")}</th>
                <th scope="col">{t("employee.statusLabel")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((e) => (
                <tr key={e.id}>
                  <td>
                    <Link to={`/people/${e.id}`}>{e.full_name}</Link>
                  </td>
                  <td>{e.employee_code}</td>
                  <td>{e.designation_name}</td>
                  <td>{e.department_name}</td>
                  <td>{e.manager_name}</td>
                  <td>
                    <Tag tone={e.status === "active" ? "positive" : "neutral"}>{t(`employee.status.${e.status}`)}</Tag>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {list.hasNextPage && (
        <Button variant="secondary" busy={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
          {t("common.loadMore")}
        </Button>
      )}
    </section>
  );
}
