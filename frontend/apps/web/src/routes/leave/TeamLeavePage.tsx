import type { Schemas } from "@ringi/api-client";
import { Alert, Button, Tag } from "@ringi/ui";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";

import { api } from "../../api/client";
import { problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { useAuth } from "../../auth/AuthProvider";
import { formatLocale } from "../../i18n/formatLocale";
import { formatDays, formatSpan, todayISO } from "./format";
import { leaveTone } from "./tones";
import { LeaveTabs } from "./LeaveTabs";

const iso = (y: number, m: number, d: number) => `${y}-${String(m).padStart(2, "0")}-${String(d).padStart(2, "0")}`;

/** Who is away this month: one row per person, one column per day. */
export function TeamLeavePage() {
  const { t } = useTranslation();
  const { session } = useAuth();
  const now = todayISO();
  const [month, setMonth] = useState({ y: Number(now.slice(0, 4)), m: Number(now.slice(5, 7)) });
  const days = new Date(Date.UTC(month.y, month.m, 0)).getUTCDate();
  const from = iso(month.y, month.m, 1);
  const to = iso(month.y, month.m, days);
  const cal = useQuery({
    queryKey: ["leave", "calendar", from],
    queryFn: () => unwrap(api.GET("/team/leave-calendar", { params: { query: { from, to } } })),
  });
  const shift = (n: number) => setMonth(({ y, m }) => ({ y: m + n > 12 ? y + 1 : m + n < 1 ? y - 1 : y, m: ((m + n + 11) % 12) + 1 }));
  const title = new Intl.DateTimeFormat(formatLocale(), { month: "long", year: "numeric", timeZone: "UTC" }).format(new Date(Date.UTC(month.y, month.m - 1, 1)));
  const holidays = new Map((cal.data?.holidays ?? []).filter((h) => !h.optional).map((h) => [h.date, h.name]));
  const people = groupByPerson(cal.data?.items ?? []);
  const canReview = session?.roles.some((r) => r === "manager" || r === "hr_admin" || r === "tenant_admin");
  return (
    <section aria-labelledby="team-title">
      <h1 id="team-title" className="page-title">
        {t("leave.title")}
      </h1>
      <LeaveTabs />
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
      {cal.isError && <Alert tone="error">{problemMessage(t, cal.error)}</Alert>}
      {cal.isSuccess && people.length === 0 && <p className="empty">{t("leave.nobodyAway")}</p>}
      {people.length > 0 && (
        <div className="leave-grid-wrap">
          <table className="leave-grid" style={{ ["--days" as string]: days }}>
            <caption className="hx-visually-hidden">{t("leave.gridCaption", { month: title })}</caption>
            <thead>
              <tr>
                <th scope="col" className="leave-grid__name">
                  {t("leave.person")}
                </th>
                {Array.from({ length: days }, (_, i) => {
                  const date = iso(month.y, month.m, i + 1);
                  const wd = new Date(Date.UTC(month.y, month.m - 1, i + 1)).getUTCDay();
                  const cls = ["leave-grid__day", holidays.has(date) && "is-holiday", (wd === 0 || wd === 6) && "is-weekend", date === now && "is-today"]
                    .filter(Boolean)
                    .join(" ");
                  return (
                    <th key={date} scope="col" className={cls} title={holidays.get(date)}>
                      {i + 1}
                    </th>
                  );
                })}
              </tr>
            </thead>
            <tbody>
              {people.map((p) => (
                <tr key={p.id}>
                  <th scope="row" className="leave-grid__name">
                    {p.name}
                  </th>
                  {Array.from({ length: days }, (_, i) => {
                    const date = iso(month.y, month.m, i + 1);
                    const e = p.entries.find((x) => x.start_date <= date && x.end_date >= date);
                    if (!e) return <td key={date} className={holidays.has(date) ? "is-holiday" : undefined} />;
                    const half = (date === e.start_date && e.start_half) || (date === e.end_date && e.end_half);
                    const label = `${p.name}: ${e.leave_type_name ?? t("leave.onLeave")}, ${formatSpan(t, e)} (${t(`leave.status.${e.status}`)})`;
                    return (
                      <td key={date} className={`is-away is-${e.status}${half ? " is-half" : ""}`} title={label}>
                        <span className="hx-visually-hidden">{label}</span>
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
          <p className="leave-grid__legend muted">
            <span className="swatch is-approved" /> {t("leave.status.approved")} <span className="swatch is-pending" /> {t("leave.status.pending")}{" "}
            <span className="swatch is-holiday" /> {t("leave.holiday")}
          </p>
        </div>
      )}
      <ul className="request-list away-list">
        {(cal.data?.items ?? []).map((e) => (
          <li key={`${e.employee_id}-${e.start_date}`} className="request">
            <div className="request__head">
              <span className="request__who">{e.employee_name}</span>
              <span className="request__type">{e.leave_type_name ?? t("leave.onLeave")}</span>
              <Tag tone={leaveTone[e.status]}>{t(`leave.status.${e.status}`)}</Tag>
            </div>
            <p className="request__what">{formatSpan(t, e)}</p>
          </li>
        ))}
      </ul>
      {canReview && <TeamRequests />}
    </section>
  );
}

function groupByPerson(items: Schemas["TeamLeaveEntry"][]) {
  const map = new Map<string, { id: string; name: string; entries: Schemas["TeamLeaveEntry"][] }>();
  for (const e of items) {
    const p = map.get(e.employee_id) ?? { id: e.employee_id, name: e.employee_name, entries: [] };
    p.entries.push(e);
    map.set(e.employee_id, p);
  }
  return [...map.values()].sort((a, b) => a.name.localeCompare(b.name));
}

/** Recent requests from the people the caller manages (or everyone, for HR). */
function TeamRequests() {
  const { t } = useTranslation();
  const list = useQuery({
    queryKey: ["leave", "team-requests"],
    queryFn: () => unwrap(api.GET("/leave-requests", { params: { query: { scope: "team", limit: 30 } } })),
  });
  if (!list.data || list.data.items.length === 0) return null;
  return (
    <section aria-labelledby="team-req-title" className="panel">
      <h2 id="team-req-title" className="section-title">
        {t("leave.teamRequests")}
      </h2>
      <div className="hx-table-wrap">
        <table className="hx-table">
          <thead>
            <tr>
              <th scope="col">{t("leave.person")}</th>
              <th scope="col">{t("leave.when")}</th>
              <th scope="col">{t("leave.type")}</th>
              <th scope="col">{t("leave.length")}</th>
              <th scope="col">{t("employee.statusLabel")}</th>
            </tr>
          </thead>
          <tbody>
            {list.data.items.map((r) => (
              <tr key={r.id}>
                <td>{r.employee_name}</td>
                <td>{formatSpan(t, r)}</td>
                <td>{r.leave_type_name}</td>
                <td className="num">{formatDays(t, r.days)}</td>
                <td>
                  <Tag tone={leaveTone[r.status]}>{t(`leave.status.${r.status}`)}</Tag>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}
