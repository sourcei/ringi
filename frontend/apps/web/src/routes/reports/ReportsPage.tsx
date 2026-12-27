import { Alert, Button, SelectField, Tag, TextField } from "@ringi/ui";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import type { TFunction } from "i18next";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { NavLink } from "react-router";

import { api } from "../../api/client";
import { downloadWithAuth } from "../../api/download";
import { problemMessage } from "../../api/errors";
import { useAuth } from "../../auth/AuthProvider";
import { unwrap, useOrgLists } from "../../api/query";
import { formatMinutes } from "../attendance/format";
import { formatDays, todayISO } from "../leave/format";

/** The report endpoints also serve CSV; these calls always ask for JSON. */
function json<T extends object>(v: T | string): T {
  if (typeof v === "string") throw new Error("expected a JSON report");
  return v;
}

/** Builds a same-origin API URL with query parameters, skipping empty ones. */
function apiURL(path: string, query: Record<string, string | undefined>): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) if (v) q.set(k, v);
  return `/api/v1${path}?${q.toString()}`;
}

function ReportTabs() {
  const { t } = useTranslation();
  const { hasRole } = useAuth();
  return (
    <nav aria-label={t("reports.sections")} className="tabs">
      <NavLink to="/reports" end>
        {t("reports.leaveTab")}
      </NavLink>
      <NavLink to="/reports/attendance">{t("reports.attendanceTab")}</NavLink>
      <NavLink to="/reports/utilisation">{t("reports.utilisationTab")}</NavLink>
      {hasRole("hr_admin", "tenant_admin") && <NavLink to="/reports/project-hours">{t("reports.projectHoursTab")}</NavLink>}
    </nav>
  );
}

function DepartmentFilter({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { t } = useTranslation();
  const org = useOrgLists();
  return (
    <SelectField
      label={t("employee.department")}
      value={value}
      onChange={(e) => onChange(e.target.value)}
      options={[{ value: "", label: t("attendance.allDepartments") }, ...org.departments.map((d) => ({ value: d.id, label: d.name }))]}
    />
  );
}

export function LeaveReportPage() {
  const { t } = useTranslation();
  const [asOf, setAsOf] = useState(todayISO());
  const [dept, setDept] = useState("");
  const q = useInfiniteQuery({
    queryKey: ["reports", "leave", asOf, dept],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(api.GET("/reports/leave-balances", { params: { query: { as_of: asOf || undefined, department_id: dept || undefined, cursor: pageParam, limit: 50 } } })).then(json),
    getNextPageParam: (last) => last.next_cursor,
  });
  const rows = q.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <section aria-labelledby="reports-title">
      <h1 id="reports-title" className="page-title">
        {t("reports.title")}
      </h1>
      <ReportTabs />
      <div className="report-filters">
        <TextField type="date" label={t("reports.asOf")} value={asOf} onChange={(e) => setAsOf(e.target.value)} />
        <DepartmentFilter value={dept} onChange={setDept} />
        <a
          className="hx-button hx-button--secondary"
          href={apiURL("/reports/leave-balances", { format: "csv", as_of: asOf, department_id: dept })}
          onClick={downloadWithAuth}
        >
          {t("reports.downloadCsv")}
        </a>
      </div>
      {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
      {q.isPending && <p role="status">{t("app.loading")}</p>}
      {q.isSuccess && rows.length === 0 && <p className="empty">{t("reports.empty")}</p>}
      {rows.length > 0 && (
        <div className="table-scroll">
          <table className="report-table">
            <caption className="hx-visually-hidden">{t("reports.leaveCaption", { date: q.data?.pages[0]?.as_of ?? asOf })}</caption>
            <thead>
              <tr>
                <th scope="col">{t("reports.person")}</th>
                <th scope="col">{t("reports.leaveType")}</th>
                <th scope="col" className="num">
                  {t("reports.available")}
                </th>
                <th scope="col" className="num">
                  {t("reports.accrued")}
                </th>
                <th scope="col" className="num">
                  {t("reports.taken")}
                </th>
                <th scope="col" className="num">
                  {t("reports.pending")}
                </th>
                <th scope="col" className="num">
                  {t("reports.balance")}
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r, i) => {
                const first = i === 0 || rows[i - 1]?.employee_id !== r.employee_id;
                return (
                  <tr key={`${r.employee_id}-${r.leave_type_code}`} className={first ? "starts-person" : undefined}>
                    <th scope="row">
                      {first ? (
                        <>
                          <span className="report-table__name">{r.employee_name}</span>
                          <span className="report-table__meta">
                            {r.employee_code}
                            {r.department_name && <>, {r.department_name}</>}
                          </span>
                        </>
                      ) : (
                        <span className="hx-visually-hidden">{r.employee_name}</span>
                      )}
                    </th>
                    <td>{r.leave_type_name}</td>
                    <td className="num strong">{formatDays(t, r.available)}</td>
                    <td className="num">{formatDays(t, r.accrued_this_year)}</td>
                    <td className="num">{formatDays(t, r.taken_this_year)}</td>
                    <td className="num">{formatDays(t, r.pending)}</td>
                    <td className="num">{formatDays(t, r.balance)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {q.hasNextPage && (
        <Button variant="secondary" busy={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
          {t("reports.more")}
        </Button>
      )}
    </section>
  );
}

function monthStart(): string {
  return `${todayISO().slice(0, 8)}01`;
}

export function AttendanceReportPage() {
  const { t } = useTranslation();
  const [from, setFrom] = useState(monthStart());
  const [to, setTo] = useState(todayISO());
  const [dept, setDept] = useState("");
  const valid = from !== "" && to !== "" && from <= to;
  const q = useInfiniteQuery({
    queryKey: ["reports", "attendance", from, to, dept],
    enabled: valid,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(api.GET("/reports/attendance-summary", { params: { query: { from, to, department_id: dept || undefined, cursor: pageParam, limit: 50 } } })).then(json),
    getNextPageParam: (last) => last.next_cursor,
  });
  const rows = q.data?.pages.flatMap((p) => p.items) ?? [];
  const cols = ["present", "late", "half_day", "absent", "on_leave"] as const;
  return (
    <section aria-labelledby="reports-title">
      <h1 id="reports-title" className="page-title">
        {t("reports.title")}
      </h1>
      <ReportTabs />
      <div className="report-filters">
        <TextField type="date" label={t("reports.from")} value={from} max={to} onChange={(e) => setFrom(e.target.value)} />
        <TextField type="date" label={t("reports.to")} value={to} min={from} onChange={(e) => setTo(e.target.value)} />
        <DepartmentFilter value={dept} onChange={setDept} />
        <a
          className="hx-button hx-button--secondary"
          href={apiURL("/reports/attendance-summary", { format: "csv", from, to, department_id: dept })}
          onClick={downloadWithAuth}
          aria-disabled={!valid}
        >
          {t("reports.downloadCsv")}
        </a>
      </div>
      {!valid && <Alert tone="info">{t("reports.badRange")}</Alert>}
      {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
      {valid && q.isPending && <p role="status">{t("app.loading")}</p>}
      {q.isSuccess && rows.length === 0 && <p className="empty">{t("reports.empty")}</p>}
      {rows.length > 0 && (
        <div className="table-scroll">
          <table className="report-table">
            <caption className="hx-visually-hidden">{t("reports.attendanceCaption", { from, to })}</caption>
            <thead>
              <tr>
                <th scope="col">{t("reports.person")}</th>
                {cols.map((c) => (
                  <th key={c} scope="col" className="num">
                    {t(`attendance.status.${c}`)}
                  </th>
                ))}
                <th scope="col" className="num">
                  {t("reports.worked")}
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.employee_id}>
                  <th scope="row">
                    <span className="report-table__name">{r.employee_name}</span>
                    <span className="report-table__meta">
                      {r.employee_code}
                      {r.department_name && <>, {r.department_name}</>}
                    </span>
                  </th>
                  {cols.map((c) => (
                    <td key={c} className={`num${c === "absent" && r.summary.absent > 0 ? " flag" : ""}`}>
                      {r.summary[c]}
                    </td>
                  ))}
                  <td className="num strong">{formatMinutes(t, r.summary.worked_minutes)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {q.hasNextPage && (
        <Button variant="secondary" busy={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
          {t("reports.more")}
        </Button>
      )}
    </section>
  );
}

function pct(t: TFunction, v: number | undefined): string {
  return v === undefined ? "" : t("reports.percent", { value: v });
}

/** Approved timesheet time by person: logged, billable, attended. */
export function UtilisationReportPage() {
  const { t } = useTranslation();
  const [from, setFrom] = useState(monthStart());
  const [to, setTo] = useState(todayISO());
  const [dept, setDept] = useState("");
  const valid = from !== "" && to !== "" && from <= to;
  const q = useInfiniteQuery({
    queryKey: ["reports", "utilisation", from, to, dept],
    enabled: valid,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(api.GET("/reports/timesheet-utilisation", { params: { query: { from, to, department_id: dept || undefined, cursor: pageParam, limit: 50 } } })).then(json),
    getNextPageParam: (last) => last.next_cursor,
  });
  const rows = q.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <section aria-labelledby="reports-title">
      <h1 id="reports-title" className="page-title">
        {t("reports.title")}
      </h1>
      <ReportTabs />
      <p className="muted">{t("reports.utilisationHint")}</p>
      <div className="report-filters">
        <TextField type="date" label={t("reports.from")} value={from} max={to} onChange={(e) => setFrom(e.target.value)} />
        <TextField type="date" label={t("reports.to")} value={to} min={from} onChange={(e) => setTo(e.target.value)} />
        <DepartmentFilter value={dept} onChange={setDept} />
        <a
          className="hx-button hx-button--secondary"
          href={apiURL("/reports/timesheet-utilisation", { format: "csv", from, to, department_id: dept })}
          onClick={downloadWithAuth}
          aria-disabled={!valid}
        >
          {t("reports.downloadCsv")}
        </a>
      </div>
      {!valid && <Alert tone="info">{t("reports.badRange")}</Alert>}
      {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
      {valid && q.isPending && <p role="status">{t("app.loading")}</p>}
      {q.isSuccess && rows.length === 0 && <p className="empty">{t("reports.empty")}</p>}
      {rows.length > 0 && (
        <div className="table-scroll">
          <table className="report-table">
            <caption className="hx-visually-hidden">{t("reports.utilisationCaption", { from, to })}</caption>
            <thead>
              <tr>
                <th scope="col">{t("reports.person")}</th>
                <th scope="col" className="num">{t("reports.logged")}</th>
                <th scope="col" className="num">{t("reports.billable")}</th>
                <th scope="col" className="num">{t("reports.nonBillable")}</th>
                <th scope="col" className="num">{t("reports.attended")}</th>
                <th scope="col" className="num">{t("reports.utilisation")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.employee_id}>
                  <th scope="row">
                    <span className="report-table__name">{r.employee_name}</span>
                    <span className="report-table__meta">
                      {r.employee_code}
                      {r.department_name && <>, {r.department_name}</>}
                    </span>
                  </th>
                  <td className="num">{formatMinutes(t, r.logged_minutes)}</td>
                  <td className="num">{formatMinutes(t, r.billable_minutes)}</td>
                  <td className="num">{formatMinutes(t, r.non_billable_minutes)}</td>
                  <td className="num">{formatMinutes(t, r.attended_minutes)}</td>
                  <td className="num strong">{pct(t, r.utilisation_percent)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {q.hasNextPage && (
        <Button variant="secondary" busy={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
          {t("reports.more")}
        </Button>
      )}
    </section>
  );
}

/** Approved hours per project, against budget. HR only. */
export function ProjectHoursReportPage() {
  const { t } = useTranslation();
  const [from, setFrom] = useState(monthStart());
  const [to, setTo] = useState(todayISO());
  const valid = from !== "" && to !== "" && from <= to;
  const q = useQuery({
    queryKey: ["reports", "project-hours", from, to],
    enabled: valid,
    queryFn: () => unwrap(api.GET("/reports/project-hours", { params: { query: { from, to } } })).then(json),
  });
  const rows = q.data?.items ?? [];
  return (
    <section aria-labelledby="reports-title">
      <h1 id="reports-title" className="page-title">
        {t("reports.title")}
      </h1>
      <ReportTabs />
      <p className="muted">{t("reports.projectHoursHint")}</p>
      <div className="report-filters">
        <TextField type="date" label={t("reports.from")} value={from} max={to} onChange={(e) => setFrom(e.target.value)} />
        <TextField type="date" label={t("reports.to")} value={to} min={from} onChange={(e) => setTo(e.target.value)} />
        <a className="hx-button hx-button--secondary" href={apiURL("/reports/project-hours", { format: "csv", from, to })} onClick={downloadWithAuth} aria-disabled={!valid}>
          {t("reports.downloadCsv")}
        </a>
      </div>
      {!valid && <Alert tone="info">{t("reports.badRange")}</Alert>}
      {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
      {valid && q.isPending && <p role="status">{t("app.loading")}</p>}
      {q.isSuccess && rows.length === 0 && <p className="empty">{t("reports.noProjects")}</p>}
      {rows.length > 0 && (
        <div className="table-scroll">
          <table className="report-table">
            <caption className="hx-visually-hidden">{t("reports.projectHoursCaption", { from, to })}</caption>
            <thead>
              <tr>
                <th scope="col">{t("reports.project")}</th>
                <th scope="col" className="num">{t("reports.inRange")}</th>
                <th scope="col" className="num">{t("reports.billable")}</th>
                <th scope="col" className="num">{t("reports.toDate")}</th>
                <th scope="col" className="num">{t("reports.budget")}</th>
                <th scope="col" className="num">{t("reports.budgetUsed")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.project_id}>
                  <th scope="row">
                    <span className="report-table__name">
                      {r.project_name} {r.archived && <Tag>{t("reports.archived")}</Tag>}
                    </span>
                    <span className="report-table__meta">
                      {[r.project_code, r.client_name].filter(Boolean).join(", ")}
                    </span>
                  </th>
                  <td className="num">{formatMinutes(t, r.logged_minutes)}</td>
                  <td className="num">{formatMinutes(t, r.billable_minutes)}</td>
                  <td className="num">{formatMinutes(t, r.total_logged_minutes)}</td>
                  <td className="num">{r.budget_minutes ? formatMinutes(t, r.budget_minutes) : ""}</td>
                  <td className={`num strong${(r.budget_used_percent ?? 0) > 100 ? " flag" : ""}`}>{pct(t, r.budget_used_percent)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
