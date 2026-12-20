export interface WeekStripProps {
  /** The day to mark as today. */
  date: Date;
  /** BCP 47 locale for day names. */
  locale: string;
  /** IANA time zone the organisation works in. */
  timeZone?: string;
  /** ISO weekday numbers (1 = Monday … 7 = Sunday) that are rest days. */
  restDays?: number[];
  /** Accessible name for the list, already translated. */
  label: string;
}

const DAY_MS = 86_400_000;

/** Calendar parts of `date` as seen in `timeZone`. */
function zonedParts(date: Date, timeZone?: string) {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone,
    year: "numeric",
    month: "numeric",
    day: "numeric",
    weekday: "short",
  }).formatToParts(date);
  const get = (t: string) => parts.find((p) => p.type === t)?.value ?? "";
  const weekday = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].indexOf(get("weekday")) + 1;
  return { y: Number(get("year")), m: Number(get("month")), d: Number(get("day")), weekday };
}

/** The current week, Monday first, with today marked. Text comes from Intl. */
export function WeekStrip({ date, locale, timeZone, restDays = [6, 7], label }: WeekStripProps) {
  const today = zonedParts(date, timeZone);
  // Work in UTC noon so day arithmetic never crosses a DST boundary.
  const todayUTC = Date.UTC(today.y, today.m - 1, today.d, 12);
  const monday = todayUTC - (today.weekday - 1) * DAY_MS;
  const nameFmt = new Intl.DateTimeFormat(locale, { weekday: "short", timeZone: "UTC" });
  const numFmt = new Intl.DateTimeFormat(locale, { day: "numeric", timeZone: "UTC" });
  const fullFmt = new Intl.DateTimeFormat(locale, { dateStyle: "full", timeZone: "UTC" });

  return (
    <ol className="hx-week" aria-label={label}>
      {Array.from({ length: 7 }, (_, i) => {
        const day = new Date(monday + i * DAY_MS);
        const isToday = i + 1 === today.weekday;
        const classes = ["hx-week__day", restDays.includes(i + 1) && "hx-week__day--rest", isToday && "hx-week__day--today"];
        return (
          <li key={i} className={classes.filter(Boolean).join(" ")} aria-current={isToday ? "date" : undefined}>
            <span className="hx-week__name" aria-hidden="true">
              {nameFmt.format(day)}
            </span>
            <span className="hx-week__num" aria-hidden="true">
              {numFmt.format(day)}
            </span>
            <span className="hx-visually-hidden">{fullFmt.format(day)}</span>
          </li>
        );
      })}
    </ol>
  );
}
