import { Alert, Tag } from "@ringi/ui";
import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { problemMessage } from "../../api/errors";
import { formatDate } from "../../i18n/format";
import { NavIcon } from "../../layout/icons";
import { leaveTone } from "../leave/tones";
import { DayLog } from "./DayLog";
import { formatClock, formatMinutes } from "./format";
import { useAttendanceDay } from "./useAttendanceDay";

/**
 * One person's day for managers and HR, as a dialog over the team grid:
 * the result, the shift, every check-in and check-out, and any corrections.
 */
export function DaySheet({ employeeId, name, date, onClose }: { employeeId: string; name: string; date: string; onClose: () => void }) {
  const { t } = useTranslation();
  const ref = useRef<HTMLDialogElement>(null);
  const q = useAttendanceDay(employeeId, date);
  useEffect(() => {
    const d = ref.current;
    if (d && !d.open) d.showModal?.();
  }, []);
  const title = t("attendance.dayTitle", { name, date: formatDate(date) });
  const d = q.data;
  const day = d?.day;
  return (
    <dialog
      ref={ref}
      className="sheet daysheet"
      aria-labelledby="daysheet-title"
      onClose={onClose}
      onClick={(e) => e.target === e.currentTarget && ref.current?.close()}
    >
      <div className="sheet__body">
        <div className="sheet__head">
          <h2 id="daysheet-title" className="daysheet__title">
            {title}
          </h2>
          <button type="button" className="sheet__close" aria-label={t("attendance.closeDay")} onClick={() => ref.current?.close()}>
            <NavIcon name="close" />
          </button>
        </div>
        {q.isPending && <p role="status">{t("app.loading")}</p>}
        {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
        {d && (
          <>
            <p className="daysheet__status">
              {day ? (
                <span className={`att-pill is-${day.status}`}>{t(`attendance.status.${day.status}`)}</span>
              ) : (
                <span className="muted">{t("attendance.notComputed")}</span>
              )}
              {day?.holiday_name && <span className="muted">{day.holiday_name}</span>}
              {day?.half_day_leave && <span className="muted">{t("attendance.withHalfLeave")}</span>}
              {day?.regularized && <span className="muted">{t("attendance.corrected")}</span>}
            </p>
            <dl className="facts">
              {d.shift && (
                <>
                  <dt>{t("attendance.shift")}</dt>
                  <dd>
                    {t("attendance.shiftLine", { name: d.shift.name, start: d.shift.start_time, end: d.shift.end_time })}
                    {d.shift.overnight && ` ${t("attendance.overnight")}`}
                  </dd>
                </>
              )}
              {day && (
                <>
                  <dt>{t("attendance.worked")}</dt>
                  <dd>
                    {formatMinutes(t, day.worked_minutes)}
                    {day.late_minutes > 0 && ` ${t("attendance.lateBy", { count: day.late_minutes })}`}
                  </dd>
                </>
              )}
            </dl>
            <h3 className="daysheet__subtitle">{t("attendance.checkinsTitle")}</h3>
            <DayLog checkins={d.checkins} timeZone={d.time_zone} date={d.date} />
            {d.corrections.length > 0 && (
              <>
                <h3 className="daysheet__subtitle">{t("attendance.dayCorrections")}</h3>
                <ul className="daysheet__corrections">
                  {d.corrections.map((c) => {
                    const times = [
                      c.check_in_at && t("attendance.inAt", { time: formatClock(c.check_in_at, d.time_zone) }),
                      c.check_out_at && t("attendance.outAtShort", { time: formatClock(c.check_out_at, d.time_zone) }),
                    ]
                      .filter(Boolean)
                      .join(", ");
                    return (
                      <li key={c.id}>
                        <Tag tone={leaveTone[c.status]}>{t(`leave.status.${c.status}`)}</Tag>{" "}
                        {c.approval_id ? <Link to={`/approvals/${c.approval_id}`}>{times}</Link> : times}
                        <q className="muted note">{c.reason}</q>
                      </li>
                    );
                  })}
                </ul>
              </>
            )}
          </>
        )}
      </div>
    </dialog>
  );
}
