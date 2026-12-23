import type { Schemas } from "@ringi/api-client";
import { Fragment } from "react";
import { useTranslation } from "react-i18next";

import { formatClock, formatMinutes } from "./format";

/**
 * Every check-in and check-out of a day, oldest first, with the breaks
 * between them. Used by the employee's own day and by managers and HR.
 */
export function DayLog({ checkins, timeZone, date }: { checkins: Schemas["Checkin"][]; timeZone: string; date: string }) {
  const { t } = useTranslation();
  // A check-in counts towards the shift whose window holds it, which can be
  // the calendar day before or after (night shifts, late finishes). Say so.
  const localDate = (at: string) => new Intl.DateTimeFormat("en-CA", { timeZone }).format(new Date(at));
  if (checkins.length === 0) return <p className="muted">{t("attendance.noCheckins")}</p>;
  return (
    <ol className="daylog" aria-label={t("attendance.checkinsTitle")}>
      {checkins.map((c, i) => {
        const prev = checkins[i - 1];
        const gap = prev && prev.kind === "out" && c.kind === "in" ? Math.round((Date.parse(c.at) - Date.parse(prev.at)) / 60000) : null;
        return (
          <Fragment key={c.id}>
            {gap !== null && gap > 0 && <li className="daylog__gap">{t("attendance.breakFor", { time: formatMinutes(t, gap) })}</li>}
            <li className={`daylog__item daylog__item--${c.kind}`}>
              <time className="daylog__time" dateTime={c.at}>
                {formatClock(c.at, timeZone)}
                {localDate(c.at) > date && <span className="daylog__day"> {t("attendance.nextDay")}</span>}
                {localDate(c.at) < date && <span className="daylog__day"> {t("attendance.prevDay")}</span>}
              </time>
              <span className="daylog__kind">{c.kind === "in" ? t("attendance.in") : t("attendance.out")}</span>
              <span className="daylog__where">
                {c.source === "regularization"
                  ? t("attendance.byCorrection")
                  : c.within_geofence === true
                    ? t("attendance.atBranch")
                    : c.within_geofence === false && c.distance_m !== undefined
                      ? t("attendance.fromBranch", { distance: c.distance_m })
                      : null}
              </span>
            </li>
          </Fragment>
        );
      })}
    </ol>
  );
}
