import type { Schemas } from "@ringi/api-client";
import { Alert, Button, Tag, TextAreaField, TextField } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { idempotencyKey, unwrap } from "../../api/query";
import { formatDate } from "../../i18n/format";
import { formatLocale } from "../../i18n/formatLocale";
import { HolidayList } from "../HolidayList";
import { useMyHolidays } from "../useMyHolidays";
import { leaveTone } from "../leave/tones";
import { todayISO } from "../leave/format";
import { AttendanceTabs } from "./AttendanceTabs";
import { DayLog } from "./DayLog";
import { useAttendanceDay } from "./useAttendanceDay";
import { STATUSES, formatClock, formatMinutes, iso, monthWeeks } from "./format";
import { locate } from "./geo";

type Day = Schemas["AttendanceDay"];

export function AttendancePage() {
  const { t } = useTranslation();
  const [picked, setPicked] = useState<string | null>(null);
  return (
    <section aria-labelledby="att-title">
      <h1 id="att-title" className="page-title">
        {t("attendance.title")}
      </h1>
      <AttendanceTabs />
      <TodayPanel />
      <MonthPanel picked={picked} onPick={setPicked} />
      <MyCorrections />
    </section>
  );
}

function TodayPanel() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const today = useQuery({ queryKey: ["attendance", "today"], queryFn: () => unwrap(api.GET("/me/checkins")), refetchInterval: 60000 });
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = window.setInterval(() => setNow(new Date()), 15000);
    return () => window.clearInterval(id);
  }, []);
  const [locating, setLocating] = useState(false);
  const punch = useMutation({
    mutationFn: async (kind: "in" | "out") => {
      const required = today.data?.geofence === "required";
      setLocating(true);
      // Ask for a location when the branch needs one; otherwise try briefly
      // and carry on without it.
      const fix = await locate(required ? 15000 : 4000);
      setLocating(false);
      if (required && !fix) throw new Error("location");
      return unwrap(
        api.POST("/me/checkins", {
          params: { header: { "Idempotency-Key": idempotencyKey() } },
          body: { kind, ...(fix ?? {}) },
        }),
      );
    },
    onSuccess: (d) => {
      qc.setQueryData(["attendance", "today"], d);
    },
    onSettled: () => setLocating(false),
  });
  if (today.isPending) return <p role="status">{t("app.loading")}</p>;
  if (today.isError) return <Alert tone="error">{problemMessage(t, today.error)}</Alert>;
  const d = today.data;
  const tz = d.time_zone;
  const clock = new Intl.DateTimeFormat(formatLocale(), { hour: "2-digit", minute: "2-digit", timeZone: tz }).format(now);
  const last = d.checkins.at(-1);
  const error =
    punch.error instanceof Error && punch.error.message === "location" ? t("attendance.needLocation") : punch.isError ? problemMessage(t, punch.error) : null;
  return (
    <section aria-labelledby="today-title" className="panel clockin">
      <h2 id="today-title" className="hx-visually-hidden">
        {t("attendance.todayTitle")}
      </h2>
      <div className="clockin__clock">
        <p className="clockin__time" aria-hidden="true">
          {clock}
        </p>
        <p className="clockin__date">
          {formatDate(d.work_date)}
          {d.shift && (
            <>
              {" "}
              <span className="muted">
                {t("attendance.shiftLine", { name: d.shift.name, start: d.shift.start_time, end: d.shift.end_time })}
                {d.shift.overnight && ` ${t("attendance.overnight")}`}
              </span>
            </>
          )}
        </p>
        {d.off_reason && (
          <p className="clockin__off">
            {d.off_reason === "holiday" ? t("attendance.offHoliday", { name: d.holiday_name ?? "" }) : t(`attendance.off.${d.off_reason}`)}
          </p>
        )}
      </div>
      <div className="clockin__action">
        {!d.shift ? (
          <Alert tone="info">{t("attendance.noShift")}</Alert>
        ) : (
          <>
            <p className="clockin__state" aria-live="polite">
              {d.checked_in && last
                ? t("attendance.inSince", { time: formatClock(last.at, tz) })
                : d.checkins.length
                  ? t("attendance.outAt", { time: formatClock(last?.at, tz) })
                  : t("attendance.notYet")}
            </p>
            <Button
              className={d.checked_in ? "punch punch--out" : "punch"}
              variant={d.checked_in ? "secondary" : "primary"}
              busy={punch.isPending}
              onClick={() => punch.mutate(d.checked_in ? "out" : "in")}
            >
              {locating ? t("attendance.locating") : d.checked_in ? t("attendance.checkOut") : t("attendance.checkIn")}
            </Button>
            {d.geofence === "required" && <p className="muted clockin__hint">{t("attendance.geofenceHint")}</p>}
            {error && <Alert tone="error">{error}</Alert>}
            {(d.worked_minutes ?? 0) > 0 && <p className="clockin__worked">{t("attendance.workedToday", { time: formatMinutes(t, d.worked_minutes ?? 0) })}</p>}
          </>
        )}
      </div>
      {d.checkins.length > 0 && (
        <ol className="punches" aria-label={t("attendance.punches")}>
          {d.checkins.map((c) => (
            <li key={c.id} className={`punches__item punches__item--${c.kind}`}>
              <span>{c.kind === "in" ? t("attendance.in") : t("attendance.out")}</span> <time dateTime={c.at}>{formatClock(c.at, tz)}</time>
              {c.source === "regularization" && <span className="muted"> {t("attendance.corrected")}</span>}
            </li>
          ))}
        </ol>
      )}
    </section>
  );
}

function MonthPanel({ picked, onPick }: { picked: string | null; onPick: (d: string | null) => void }) {
  const { t } = useTranslation();
  const now = todayISO();
  const [month, setMonth] = useState({ y: Number(now.slice(0, 4)), m: Number(now.slice(5, 7)) });
  const days = new Date(Date.UTC(month.y, month.m, 0)).getUTCDate();
  const from = iso(month.y, month.m, 1);
  const to = iso(month.y, month.m, days);
  const q = useQuery({ queryKey: ["attendance", "mine", from], queryFn: () => unwrap(api.GET("/me/attendance", { params: { query: { from, to } } })) });
  const byDate = new Map((q.data?.items ?? []).map((d) => [d.date, d]));
  const hols = useMyHolidays(from, to);
  const monthHolidays = hols.data?.items ?? [];
  const shift = (n: number) => {
    onPick(null);
    setMonth(({ y, m }) => ({ y: m + n > 12 ? y + 1 : m + n < 1 ? y - 1 : y, m: ((m + n + 11) % 12) + 1 }));
  };
  const title = new Intl.DateTimeFormat(formatLocale(), { month: "long", year: "numeric", timeZone: "UTC" }).format(new Date(Date.UTC(month.y, month.m - 1, 1)));
  const weekdays = Array.from({ length: 7 }, (_, i) =>
    new Intl.DateTimeFormat(formatLocale(), { weekday: "short", timeZone: "UTC" }).format(new Date(Date.UTC(2024, 0, 1 + i))),
  );
  const sel = picked ? byDate.get(picked) : undefined;
  return (
    <section aria-labelledby="month-title" className="panel">
      <div className="month-nav">
        <Button variant="ghost" onClick={() => shift(-1)} aria-label={t("leave.prevMonth")}>
          ←
        </Button>
        <h2 id="month-title" className="month-nav__title" aria-live="polite">
          {title}
        </h2>
        <Button variant="ghost" onClick={() => shift(1)} aria-label={t("leave.nextMonth")}>
          →
        </Button>
      </div>
      {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
      {q.data && <SummaryLine summary={q.data.summary} />}
      <table className="att-cal">
        <caption className="hx-visually-hidden">{t("attendance.calendarCaption", { month: title })}</caption>
        <thead>
          <tr>
            {weekdays.map((w) => (
              <th key={w} scope="col">
                {w}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {monthWeeks(month.y, month.m).map((week, i) => (
            <tr key={i}>
              {week.map((date, j) => {
                if (!date) return <td key={j} />;
                const d = byDate.get(date);
                const hol = hols.byDate.get(date);
                const parts = [formatDate(date)];
                if (d) parts.push(t(`attendance.status.${d.status}`));
                if (hol) parts.push(hol.optional ? t("holidays.optionalNamed", { name: hol.name }) : hol.name);
                const label = parts.join(": ");
                // Holidays are highlighted on every day, past or upcoming.
                const holClass = hol ? (hol.optional ? " is-optional-holiday" : d && d.status !== "holiday" ? "" : " is-holiday") : "";
                return (
                  <td key={date}>
                    <button
                      type="button"
                      title={hol?.name}
                      className={`att-cal__day${d ? ` is-${d.status}` : ""}${holClass}${date === now ? " is-today" : ""}${date === picked ? " is-picked" : ""}`}
                      aria-label={label}
                      aria-pressed={date === picked}
                      disabled={date > now}
                      onClick={() => onPick(date === picked ? null : date)}
                    >
                      <span className="att-cal__num">{Number(date.slice(8))}</span>
                      {d ? (
                        <span className="att-cal__mark">{t(`attendance.short.${d.status}`)}</span>
                      ) : (
                        hol && <span className="att-cal__mark" aria-hidden="true">{t("attendance.short.holiday")}</span>
                      )}
                    </button>
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
      <ul className="att-legend">
        <li>
          <span className="att-legend__swatch" aria-hidden="true" /> {t("holidays.legend")}
        </li>
        <li>
          <span className="att-legend__swatch is-optional" aria-hidden="true" /> {t("holidays.legendOptional")}
        </li>
      </ul>
      <p className="muted att-cal__note">{t("attendance.calendarNote")}</p>
      {monthHolidays.length > 0 && (
        <>
          <h3 className="section-title">{t("holidays.inMonth", { month: title })}</h3>
          <HolidayList items={monthHolidays} label={t("holidays.inMonth", { month: title })} />
        </>
      )}
      {picked && <DayDetail date={picked} day={sel} tz={q.data?.time_zone ?? "UTC"} />}
    </section>
  );
}

export function SummaryLine({ summary }: { summary: Schemas["AttendanceSummary"] }) {
  const { t } = useTranslation();
  const shown = STATUSES.filter((s) => s !== "weekly_off" && summary[s] > 0);
  if (!shown.length) return null;
  return (
    <ul className="att-summary">
      {shown.map((s) => (
        <li key={s} className={`att-summary__item is-${s}`}>
          <strong>{summary[s]}</strong> {t(`attendance.status.${s}`)}
        </li>
      ))}
    </ul>
  );
}

function DayDetail({ date, day, tz }: { date: string; day?: Day; tz: string }) {
  const { t } = useTranslation();
  return (
    <div className="day-detail" aria-live="polite">
      <h3 className="day-detail__title">{formatDate(date)}</h3>
      {day ? (
        <dl className="facts">
          <dt>{t("employee.statusLabel")}</dt>
          <dd>
            {t(`attendance.status.${day.status}`)}
            {day.holiday_name && ` (${day.holiday_name})`}
            {day.half_day_leave && ` ${t("attendance.withHalfLeave")}`}
            {day.regularized && ` ${t("attendance.corrected")}`}
          </dd>
          {day.shift_name && (
            <>
              <dt>{t("attendance.shift")}</dt>
              <dd>{day.shift_name}</dd>
            </>
          )}
          {day.first_in && (
            <>
              <dt>{t("attendance.firstIn")}</dt>
              <dd>
                {formatClock(day.first_in, tz)}
                {day.late_minutes > 0 && ` ${t("attendance.lateBy", { count: day.late_minutes })}`}
              </dd>
            </>
          )}
          {day.last_out && (
            <>
              <dt>{t("attendance.lastOut")}</dt>
              <dd>{formatClock(day.last_out, tz)}</dd>
            </>
          )}
          <dt>{t("attendance.worked")}</dt>
          <dd>{formatMinutes(t, day.worked_minutes)}</dd>
        </dl>
      ) : (
        <p className="muted">{t("attendance.notComputed")}</p>
      )}
      <MyDayLog date={date} />
      {(!day || ["absent", "half_day", "late", "present"].includes(day.status)) && <CorrectionForm date={date} />}
    </div>
  );
}

/** Every check-in and check-out of one of the employee's own days. */
function MyDayLog({ date }: { date: string }) {
  const { t } = useTranslation();
  const me = useQuery({ queryKey: ["me"], queryFn: () => unwrap(api.GET("/me")), retry: false });
  const q = useAttendanceDay(me.data?.employee.id, date);
  if (!q.data) return null;
  return (
    <>
      <h4 className="correction__title">{t("attendance.checkinsTitle")}</h4>
      <DayLog checkins={q.data.checkins} timeZone={q.data.time_zone} date={q.data.date} />
    </>
  );
}

function CorrectionForm({ date }: { date: string }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [v, setV] = useState({ check_in_time: "", check_out_time: "", reason: "" });
  const send = useMutation({
    mutationFn: () =>
      unwrap(
        api.POST("/regularization-requests", {
          params: { header: { "Idempotency-Key": idempotencyKey() } },
          body: { date, check_in_time: v.check_in_time || undefined, check_out_time: v.check_out_time || undefined, reason: v.reason.trim() },
        }),
      ),
    onSuccess: () => {
      setV({ check_in_time: "", check_out_time: "", reason: "" });
      void qc.invalidateQueries({ queryKey: ["attendance", "corrections"] });
    },
  });
  const errs = fieldErrors(t, send.error);
  return (
    <form
      className="correction"
      noValidate
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        send.mutate();
      }}
    >
      <h4 className="correction__title">{t("attendance.correctTitle")}</h4>
      <p className="muted">{t("attendance.correctHint")}</p>
      <div className="form__grid">
        <TextField label={t("attendance.checkInTime")} type="time" value={v.check_in_time} onChange={(e) => setV({ ...v, check_in_time: e.target.value })} error={errs.check_in_time} />
        <TextField label={t("attendance.checkOutTime")} type="time" value={v.check_out_time} onChange={(e) => setV({ ...v, check_out_time: e.target.value })} error={errs.check_out_time} />
      </div>
      <TextAreaField label={t("attendance.correctReason")} rows={2} maxLength={1000} value={v.reason} onChange={(e) => setV({ ...v, reason: e.target.value })} error={errs.reason} />
      {send.isError && !Object.keys(errs).length && <Alert tone="error">{problemMessage(t, send.error)}</Alert>}
      {send.isSuccess && <Alert tone="success">{t("attendance.correctSent")}</Alert>}
      <Button type="submit" variant="secondary" busy={send.isPending} disabled={(!v.check_in_time && !v.check_out_time) || v.reason.trim().length < 3}>
        {t("leave.submit")}
      </Button>
    </form>
  );
}

function MyCorrections() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const list = useQuery({ queryKey: ["attendance", "corrections"], queryFn: () => unwrap(api.GET("/regularization-requests", { params: { query: { limit: 20 } } })) });
  const cancel = useMutation({
    mutationFn: (id: string) =>
      unwrap(api.POST("/regularization-requests/{id}/cancel", { params: { path: { id }, header: { "Idempotency-Key": idempotencyKey() } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["attendance", "corrections"] }),
  });
  const tz = (qc.getQueryData(["attendance", "today"]) as Schemas["TodayAttendance"] | undefined)?.time_zone ?? "UTC";
  if (!list.data || list.data.items.length === 0) return null;
  return (
    <section aria-labelledby="corr-title" className="panel">
      <h2 id="corr-title" className="section-title">
        {t("attendance.corrections")}
      </h2>
      {cancel.isError && <Alert tone="error">{problemMessage(t, cancel.error)}</Alert>}
      <ul className="request-list">
        {list.data.items.map((r) => (
          <li key={r.id} className="request">
            <div className="request__head">
              <span className="request__who">{formatDate(r.date)}</span>
              <span className="request__type">
                {[
                  r.check_in_at && t("attendance.inAt", { time: formatClock(r.check_in_at, tz) }),
                  r.check_out_at && t("attendance.outAtShort", { time: formatClock(r.check_out_at, tz) }),
                ]
                  .filter(Boolean)
                  .join(", ")}
              </span>
              <Tag tone={leaveTone[r.status]}>{t(`leave.status.${r.status}`)}</Tag>
            </div>
            <p className="request__what">{r.reason}</p>
            {r.decision_note && <q className="request__reason">{r.decision_note}</q>}
            <div className="row-actions">
              {r.approval_id && <Link to={`/approvals/${r.approval_id}`}>{t("approvals.viewProgress")}</Link>}{" "}
              {r.status === "pending" && (
                <Button variant="ghost" busy={cancel.isPending && cancel.variables === r.id} onClick={() => cancel.mutate(r.id)}>
                  {t("changes.withdraw")}
                </Button>
              )}
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
}
