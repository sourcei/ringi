import { Alert, Button } from "@ringi/ui";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { Link, useParams } from "react-router";

import { api } from "../../api/client";
import { problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { formatDate } from "../../i18n/format";
import { addDays, formatHours, weekDates } from "./format";
import { rowsFromEntries, useWeekParam } from "./rows";
import { WeekNav } from "./TimesheetPage";
import { TimesheetTabs } from "./TimesheetTabs";
import { StatusTag, WarningList, WeekTable } from "./WeekTable";

/** A week's timesheets for the caller's reports, or everyone for HR. */
export function TeamTimesheetsPage() {
  const { t } = useTranslation();
  const [week, setWeek] = useWeekParam();
  const q = useInfiniteQuery({
    queryKey: ["timesheets", "team", week],
    queryFn: ({ pageParam }) => unwrap(api.GET("/timesheets", { params: { query: { week_start: week, cursor: pageParam, limit: 50 } } })),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor,
  });
  const rows = q.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <section aria-labelledby="ts-team-title">
      <h1 id="ts-team-title" className="page-title">
        {t("timesheets.title")}
      </h1>
      <TimesheetTabs />
      <WeekNav week={week} onChange={setWeek} />
      {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
      {q.isPending && <p role="status">{t("app.loading")}</p>}
      {q.isSuccess && rows.length === 0 && <p className="empty">{t("timesheets.noTeam")}</p>}
      {rows.length > 0 && (
        <div className="hx-table-wrap">
          <table className="hx-table hx-table--stack">
            <caption className="hx-visually-hidden">{t("timesheets.teamCaption", { week: formatDate(week) })}</caption>
            <thead>
              <tr>
                <th scope="col">{t("timesheets.person")}</th>
                <th scope="col">{t("timesheets.statusHeading")}</th>
                <th scope="col" className="num">
                  {t("timesheets.logged")}
                </th>
                <th scope="col" className="num">
                  {t("timesheets.billable")}
                </th>
                <th scope="col">{t("timesheets.warnings")}</th>
                <th scope="col">
                  <span className="hx-visually-hidden">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.employee_id}>
                  <td>{r.employee_name}</td>
                  <td>
                    <StatusTag status={r.status} />
                  </td>
                  <td className="num">{formatHours(r.logged_minutes)}</td>
                  <td className="num">{formatHours(r.billable_minutes)}</td>
                  <td>{r.warnings > 0 ? <span className="ts-week__flag">{t("timesheets.warningCount", { count: r.warnings })}</span> : ""}</td>
                  <td className="row-actions">
                    {r.id && (
                      <Link to={`/timesheets/${r.id}`} aria-label={`${t("timesheets.open")}: ${r.employee_name}`}>
                        {t("timesheets.open")}
                      </Link>
                    )}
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
    </section>
  );
}

/** One saved week, read-only, for its owner's managers and HR. */
export function TimesheetViewPage() {
  const { t } = useTranslation();
  const { id = "" } = useParams();
  const q = useQuery({ queryKey: ["timesheets", "one", id], queryFn: () => unwrap(api.GET("/timesheets/{id}", { params: { path: { id } } })) });
  const s = q.data;
  const dates = useMemo(() => (s ? weekDates(s.week_start) : []), [s]);
  return (
    <section aria-labelledby="ts-view-title">
      <p className="breadcrumb">
        <Link to={s ? `/timesheets/team?week=${s.week_start}` : "/timesheets/team"}>{t("timesheets.team")}</Link>
      </p>
      {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
      {q.isPending && <p role="status">{t("app.loading")}</p>}
      {s && (
        <>
          <h1 id="ts-view-title" className="page-title">
            {t("timesheets.viewTitle", { name: s.employee_name })}
          </h1>
          <p className="lede">{t("timesheets.weekOf", { start: formatDate(s.week_start), end: formatDate(addDays(s.week_start, 6)) })}</p>
          <div className="ts-week__status">
            <StatusTag status={s.status} />
            {s.approval_id && s.status === "submitted" && <Link to={`/approvals/${s.approval_id}`}>{t("timesheets.openApproval")}</Link>}
          </div>
          {s.status === "rejected" && s.decision_note && <Alert tone="error">{t("timesheets.sentBack", { note: s.decision_note })}</Alert>}
          <WeekTable dates={dates} rows={rowsFromEntries(dates, s.entries)} days={s.days} />
          <WarningList days={s.days} />
        </>
      )}
    </section>
  );
}
