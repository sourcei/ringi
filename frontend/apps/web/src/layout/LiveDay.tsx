import { useTranslation } from "react-i18next";

import { formatLocale } from "../i18n/formatLocale";
import { DayRibbon } from "./DayRibbon";
import { clock, useNow } from "./time";

/** The sign-in stage: today's date, a large live clock and the day ribbon. */
export function LiveDay({ timeZone }: { timeZone?: string }) {
  useTranslation(); // re-render on language change
  const now = useNow();
  const tz = timeZone ?? Intl.DateTimeFormat().resolvedOptions().timeZone ?? "UTC";
  const date = new Intl.DateTimeFormat(formatLocale(), { weekday: "long", day: "numeric", month: "long", timeZone: tz }).format(now);
  return (
    <div className="liveday">
      <p className="liveday__date">{date}</p>
      <p className="liveday__clock" aria-hidden="true">
        {clock(now, tz)}
      </p>
      <DayRibbon timeZone={tz} now={now} />
    </div>
  );
}
