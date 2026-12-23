import { Alert, Button, SelectField } from "@ringi/ui";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { api } from "../../api/client";
import { problemMessage } from "../../api/errors";
import { unwrap, useOrgLists } from "../../api/query";
import { formatDate } from "../../i18n/format";
import { formatLocale } from "../../i18n/formatLocale";
import { todayISO } from "../leave/format";
import { AttendanceTabs } from "./AttendanceTabs";
import { DaySheet } from "./DaySheet";
import { formatMinutes, iso } from "./format";

/** A month of attendance for the caller's reports, one row per person. */
export function TeamAttendancePage() {
  const { t } = useTranslation();
  const org = useOrgLists();
  const now = todayISO();
  const [month, setMonth] = useState({ y: Number(now.slice(0, 4)), m: Number(now.slice(5, 7)) });
  const [dept, setDept] = useState("");
  const [open, setOpen] = useState<{ id: string; name: string; date: string } | null>(null);
  const days = new Date(Date.UTC(month.y, month.m, 0)).getUTCDate();
  const from = iso(month.y, month.m, 1);
  const to = iso(month.y, month.m, days);
  const q = useInfiniteQuery({
    queryKey: ["attendance", "team", from, dept],
    queryFn: ({ pageParam }) =>
      unwrap(api.GET("/attendance", { params: { query: { from, to, department_id: dept || undefined, cursor: pageParam, limit: 50 } } })),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor,
  });
  const people = q.data?.pages.flatMap((pg) => pg.items) ?? [];
  const shift = (n: number) => {
    setMonth(({ y, m }) => ({ y: m + n > 12 ? y + 1 : m + n < 1 ? y - 1 : y, m: ((m + n + 11) % 12) + 1 }));
  };
  const title = new Intl.DateTimeFormat(formatLocale(), { month: "long", year: "numeric", timeZone: "UTC" }).format(new Date(Date.UTC(month.y, month.m - 1, 1)));
  return (
    <section aria-labelledby="team-att-title">
      <h1 id="team-att-title" className="page-title">
        {t("attendance.title")}
      </h1>
      <AttendanceTabs />
      <div className="team-att__bar">
        <div className="month-nav">
          <Button variant="ghost" onClick={() => shift(-1)} aria-label={t("leave.prevMonth")}>
            ←
          </Button>
          <h2 className="month-nav__title" aria-live="polite">
            {title}
          </h2>
          <Button variant="ghost" onClick={() => shift(1)} aria-label={t("leave.nextMonth")}>
            →
          </Button>
        </div>
        <SelectField
          label={t("employee.department")}
          value={dept}
          onChange={(e) => setDept(e.target.value)}
          options={[{ value: "", label: t("attendance.allDepartments") }, ...org.departments.map((d) => ({ value: d.id, label: d.name }))]}
        />
      </div>
      {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
      {q.isSuccess && people.length === 0 && <p className="empty">{t("attendance.noTeam")}</p>}
      {people.length > 0 && (
        <div className="leave-grid-wrap att-grid-wrap">
          <table className="leave-grid att-grid" style={{ ["--days" as string]: days }}>
            <caption className="hx-visually-hidden">{t("attendance.teamCaption", { month: title })}</caption>
            <thead>
              <tr>
                <th scope="col" className="leave-grid__name">
                  {t("leave.person")}
                </th>
                {Array.from({ length: days }, (_, i) => {
                  const date = iso(month.y, month.m, i + 1);
                  return (
                    <th key={date} scope="col" className={`leave-grid__day${date === now ? " is-today" : ""}`}>
                      {i + 1}
                    </th>
                  );
                })}
                <th scope="col" className="att-grid__sum">
                  <abbr title={t("attendance.status.absent")}>{t("attendance.short.absent")}</abbr>
                </th>
                <th scope="col" className="att-grid__sum">
                  <abbr title={t("attendance.status.late")}>{t("attendance.short.late")}</abbr>
                </th>
                <th scope="col" className="att-grid__sum att-grid__hours">
                  {t("attendance.hours")}
                </th>
              </tr>
            </thead>
            <tbody>
              {people.map((p) => {
                const byDate = new Map(p.days.map((d) => [d.date, d]));
                return (
                  <tr key={p.employee_id}>
                    <th scope="row" className="leave-grid__name">
                      {p.employee_name}
                    </th>
                    {Array.from({ length: days }, (_, i) => {
                      const date = iso(month.y, month.m, i + 1);
                      const d = byDate.get(date);
                      if (!d) return <td key={date} />;
                      const label = `${p.employee_name}, ${formatDate(date)}: ${t(`attendance.status.${d.status}`)}`;
                      return (
                        <td key={date} className={`att-cell is-${d.status}`} title={label}>
                          <button
                            type="button"
                            className="att-cell__open"
                            aria-haspopup="dialog"
                            aria-label={t("attendance.openDay", { name: p.employee_name, date: formatDate(date), status: t(`attendance.status.${d.status}`) })}
                            onClick={() => setOpen({ id: p.employee_id, name: p.employee_name, date })}
                          >
                            <span aria-hidden="true">{t(`attendance.short.${d.status}`)}</span>
                          </button>
                        </td>
                      );
                    })}
                    <td className="num att-grid__sum">{p.summary.absent}</td>
                    <td className="num att-grid__sum">{p.summary.late}</td>
                    <td className="num att-grid__sum att-grid__hours">{formatMinutes(t, p.summary.worked_minutes)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          <Legend />
        </div>
      )}
      {open && <DaySheet employeeId={open.id} name={open.name} date={open.date} onClose={() => setOpen(null)} />}
      {q.hasNextPage && (
        <Button variant="secondary" busy={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
          {t("common.loadMore")}
        </Button>
      )}
    </section>
  );
}

function Legend() {
  const { t } = useTranslation();
  return (
    <ul className="att-legend">
      {(["present", "late", "half_day", "absent", "on_leave", "holiday", "weekly_off"] as const).map((s) => (
        <li key={s}>
          <span className={`att-cell att-legend__swatch is-${s}`} aria-hidden="true">
            {t(`attendance.short.${s}`)}
          </span>{" "}
          {t(`attendance.status.${s}`)}
        </li>
      ))}
    </ul>
  );
}
