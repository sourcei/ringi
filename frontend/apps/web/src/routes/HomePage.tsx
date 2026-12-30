import type { Schemas } from "@ringi/api-client";
import { Alert, Tag } from "@ringi/ui";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../api/client";
import { problemMessage } from "../api/errors";
import { unwrap } from "../api/query";
import { useAuth } from "../auth/AuthProvider";
import { formatLocale } from "../i18n/formatLocale";
import { DayRibbon } from "../layout/DayRibbon";
import { initials } from "../layout/initials";
import { clock, useNow } from "../layout/time";
import { RequestSummary } from "./approvals/RequestSummary";
import { MyDay } from "./todos/MyDay";
import { requestTypeLabel } from "./approvals/labels";
import { formatClock, formatMinutes } from "./attendance/format";
import { HolidayList } from "./HolidayList";
import { formatDays, formatSpan, todayISO } from "./leave/format";
import { leaveTone } from "./leave/tones";
import { useMyHolidays } from "./useMyHolidays";

export function HomePage() {
  const { session, hasRole } = useAuth();
  if (!session) return null;
  const leads = hasRole("manager", "hr_admin", "tenant_admin");
  return (
    <div className="home">
      <TodayHero />
      <div className="home__grid">
        <div className="home__col">
          <Waiting />
          <MyDay />
          {leads && <TeamToday />}
          <MyRequests />
        </div>
        <div className="home__col">
          <MyLeave />
          <UpcomingHolidays />
        </div>
      </div>
    </div>
  );
}

/**
 * The day at a glance on the dark panel: date, greeting, a live clock, the
 * ribbon with the shift and check-ins, and the one action that matters now.
 */
function TodayHero() {
  const { t } = useTranslation();
  const { session } = useAuth();
  const now = useNow();
  const today = useQuery({ queryKey: ["attendance", "today"], queryFn: () => unwrap(api.GET("/me/checkins")), retry: false });
  if (!session) return null;
  const tz = today.data?.time_zone ?? session.tenant.time_zone;
  const date = new Intl.DateTimeFormat(formatLocale(), { weekday: "long", day: "numeric", month: "long", timeZone: tz }).format(now);
  const d = today.data;
  const shift = d?.shift;
  const working = Boolean(shift && !d?.off_reason);

  let line: string | null = null;
  if (d?.off_reason) line = t(`home.off.${d.off_reason}`);
  else if (d && shift) {
    const first = d.checkins[0]?.at;
    const last = d.checkins.at(-1);
    if (d.checked_in && first) line = t("home.inSince", { time: formatClock(first, d.time_zone), worked: formatMinutes(t, d.worked_minutes ?? 0) });
    else if (last) line = t("home.outAt", { time: formatClock(last.at, d.time_zone) });
    else line = t("home.notIn", { start: shift.start_time });
  }

  return (
    <section className="hero" aria-labelledby="home-title">
      <div className="hero__head">
        <div>
          <p className="hero__date">{date}</p>
          <h1 id="home-title" className="hero__title">
            {t("home.greeting", { name: session.user.full_name })}
          </h1>
        </div>
        <p className="hero__clock" aria-hidden="true">
          {clock(now, tz)}
        </p>
      </div>
      <DayRibbon
        timeZone={tz}
        now={now}
        shiftStart={working ? d?.shift_start : undefined}
        shiftEnd={working ? d?.shift_end : undefined}
        shiftLabel={shift ? `${shift.name} ${shift.start_time}–${shift.end_time}` : undefined}
        punches={d?.checkins ?? []}
      />
      {line && (
        <div className="hero__status">
          <p className="hero__line">{line}</p>
          {working && (
            <Link className="hx-button hero__action" to="/attendance">
              {d?.checked_in ? t("attendance.checkOut") : t("attendance.checkIn")}
            </Link>
          )}
        </div>
      )}
    </section>
  );
}

/** Approval tasks waiting for the user, the first few shown in full. */
function Waiting() {
  const { t } = useTranslation();
  const inbox = useQuery({ queryKey: ["inbox"], queryFn: () => unwrap(api.GET("/inbox")) });
  const items = inbox.data?.items ?? [];
  const n = items.length;
  if (n === 0) return null;
  return (
    <section className="tile tile--waiting" aria-labelledby="home-waiting">
      <header className="tile__head">
        <h2 id="home-waiting" className="tile__title">
          {t("home.waitingTitle")}
        </h2>
        <span className="tile__count" aria-hidden="true">
          {n}
        </span>
      </header>
      <ul className="waiting">
        {items.slice(0, 3).map((task) => (
          <li key={task.id} className="waiting__item">
            <span className="avatar avatar--sm" aria-hidden="true">
              {initials(task.employee_name)}
            </span>
            <span className="waiting__text">
              <Link to={`/approvals/${task.approval_id}`} className="waiting__who">
                {task.employee_name}
              </Link>
              <span className="waiting__what">
                <span className="waiting__type">{requestTypeLabel(t, task.request_type)}</span>{" "}
                <RequestSummary type={task.request_type} summary={task.summary} />
              </span>
            </span>
          </li>
        ))}
      </ul>
      <Link className="hx-button hx-button--primary tile__action" to="/inbox">
        {t("home.openInbox", { count: n })}
      </Link>
    </section>
  );
}

const ORDER: Schemas["TeamTodayState"][] = ["not_in", "in", "out", "on_leave", "off"];

/** Who is in, not in yet, on leave or off, for managers and HR. */
function TeamToday() {
  const { t } = useTranslation();
  const { session } = useAuth();
  const team = useQuery({
    queryKey: ["team-today"],
    queryFn: () => unwrap(api.GET("/team/today", { params: { query: { limit: 100 } } })),
    refetchInterval: 60_000,
  });
  const tz = session?.tenant.time_zone ?? "UTC";
  if (team.data && team.data.items.length === 0) return null;
  const counts = team.data?.counts;
  const total = counts ? ORDER.reduce((s, k) => s + counts[k], 0) : 0;
  return (
    <section aria-labelledby="home-team" className="tile tile--team">
      <header className="tile__head">
        <h2 id="home-team" className="tile__title">
          {t("home.teamTitle")}
        </h2>
      </header>
      {team.isError && <Alert tone="error">{problemMessage(t, team.error)}</Alert>}
      {team.data && counts && (
        <>
          <div className="teambar" aria-hidden="true">
            {ORDER.filter((s) => counts[s] > 0).map((s) => (
              <span key={s} className={`teambar__seg is-${s}`} style={{ flexGrow: counts[s] / Math.max(total, 1) }} />
            ))}
          </div>
          <dl className="team-today__counts">
            {ORDER.map((s) => (
              <div key={s} className={`team-today__count is-${s}`}>
                <dt>{t(`home.state.${s}`)}</dt>
                <dd>{counts[s]}</dd>
              </div>
            ))}
          </dl>
          <ul className="team-today__list">
            {[...team.data.items]
              .sort((a, b) => ORDER.indexOf(a.state) - ORDER.indexOf(b.state))
              .map((p) => (
                <li key={p.employee_id} className={`team-today__person is-${p.state}`}>
                  <span className="avatar avatar--sm" aria-hidden="true">
                    {initials(p.employee_name)}
                  </span>
                  <span className="team-today__text">
                    <span className="team-today__name">{p.employee_name}</span>
                    <span className="team-today__state">
                      {t(`home.state.${p.state}`)}
                      {p.since && (p.state === "in" || p.state === "out") && <>, {t("home.since", { time: formatClock(p.since, tz) })}</>}
                      {p.holiday_name && <>, {p.holiday_name}</>}
                      {p.half_day_leave && <>, {t("home.halfDayLeave")}</>}
                    </span>
                  </span>
                </li>
              ))}
          </ul>
          {team.data.next_cursor && (
            <p className="tile__foot">
              <Link to="/attendance/team">{t("home.teamAll")}</Link>
            </p>
          )}
        </>
      )}
    </section>
  );
}

/** Leave balances as figures, so the number is the first thing read. */
function MyLeave() {
  const { t } = useTranslation();
  const bal = useQuery({ queryKey: ["leave", "balances"], queryFn: () => unwrap(api.GET("/me/leave-balances")), retry: false });
  const tracked = bal.data?.items.filter((b) => b.tracks_balance) ?? [];
  if (bal.isPending) return null;
  if (tracked.length === 0) {
    return (
      <section aria-labelledby="home-leave" className="tile tile--leave">
        <header className="tile__head">
          <h2 id="home-leave" className="tile__title">
            {t("home.leaveTitle")}
          </h2>
        </header>
        <p className="tile__empty">{t("home.leaveEmpty")}</p>
        <p className="tile__foot">
          <Link to="/leave">{t("home.leaveOpen")}</Link>
        </p>
      </section>
    );
  }
  const num = (n: number) => new Intl.NumberFormat(formatLocale(), { maximumFractionDigits: 2 }).format(n);
  return (
    <section aria-labelledby="home-leave" className="tile tile--leave">
      <header className="tile__head">
        <h2 id="home-leave" className="tile__title">
          {t("home.leaveTitle")}
        </h2>
      </header>
      <ul className="figures">
        {tracked.map((b) => (
          <li key={b.leave_type_id} className="figure">
            <span className="figure__figure" aria-hidden="true">
              {num(b.available)}
            </span>
            <span className="figure__text">
              <span className="figure__name">{b.leave_type_name}</span>
              <span className="hx-visually-hidden">{t("home.available", { days: formatDays(t, b.available) })}</span>
              <span className="figure__meta" aria-hidden="true">
                {b.pending > 0 ? t("home.pendingDays", { days: formatDays(t, b.pending) }) : t("home.leaveOf", { taken: formatDays(t, b.taken_this_year) })}
              </span>
            </span>
          </li>
        ))}
      </ul>
      <Link className="hx-button hx-button--secondary tile__action" to="/leave">
        {t("home.applyLeave")}
      </Link>
    </section>
  );
}

/**
 * The employee's own latest requests and where each one stands, so nobody has
 * to ask whether their leave was approved.
 */
function MyRequests() {
  const { t } = useTranslation();
  const list = useQuery({
    queryKey: ["leave", "mine", "recent"],
    queryFn: () => unwrap(api.GET("/leave-requests", { params: { query: { limit: 4 } } })),
  });
  if (!list.isSuccess) return null;
  const items = list.data.items;
  return (
    <section aria-labelledby="home-requests" className="tile tile--requests">
      <header className="tile__head">
        <h2 id="home-requests" className="tile__title">
          {t("home.requestsTitle")}
        </h2>
      </header>
      {items.length === 0 ? (
        <p className="muted tile__empty">{t("home.requestsEmpty")}</p>
      ) : (
        <ul className="myreq">
          {items.map((r) => (
            <li key={r.id} className="myreq__item">
              <span className="myreq__text">
                {r.approval_id ? (
                  <Link to={`/approvals/${r.approval_id}`} className="myreq__what">
                    {r.leave_type_name}
                  </Link>
                ) : (
                  <span className="myreq__what">{r.leave_type_name}</span>
                )}
                <span className="myreq__when">
                  {formatSpan(t, r)}, {formatDays(t, r.days)}
                </span>
              </span>
              <Tag tone={leaveTone[r.status]}>{t(`leave.status.${r.status}`)}</Tag>
            </li>
          ))}
        </ul>
      )}
      <p className="tile__foot">
        <Link to="/leave">{t("home.requestsAll")}</Link>
      </p>
    </section>
  );
}

/** The next few holidays that apply to the employee. */
function UpcomingHolidays() {
  const { t } = useTranslation();
  const from = todayISO();
  const end = new Date(`${from}T00:00:00Z`);
  end.setUTCDate(end.getUTCDate() + 90);
  const q = useMyHolidays(from, end.toISOString().slice(0, 10));
  const next = [...(q.data?.items ?? [])].sort((a, b) => a.date.localeCompare(b.date)).slice(0, 4);
  if (q.isPending) return null;
  if (!next.length) {
    return (
      <section aria-labelledby="home-holidays" className="tile tile--holidays">
        <header className="tile__head">
          <h2 id="home-holidays" className="tile__title">
            {t("holidays.upcoming")}
          </h2>
        </header>
        <p className="tile__empty">{t("holidays.noneSoon")}</p>
        <p className="tile__foot">
          <Link to="/attendance">{t("holidays.seeCalendar")}</Link>
        </p>
      </section>
    );
  }
  return (
    <section aria-labelledby="home-holidays" className="tile tile--holidays">
      <header className="tile__head">
        <h2 id="home-holidays" className="tile__title">
          {t("holidays.upcoming")}
        </h2>
      </header>
      <HolidayList items={next} label={t("holidays.upcoming")} />
      <p className="tile__foot">
        <Link to="/attendance">{t("holidays.seeCalendar")}</Link>
      </p>
    </section>
  );
}
