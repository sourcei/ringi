import { Tag } from "@ringi/ui";
import { useTranslation } from "react-i18next";

import { formatLocale } from "../i18n/formatLocale";
import type { HolidayDay } from "./useMyHolidays";

function dayLabel(date: string) {
  const [y = 1970, m = 1, d = 1] = date.split("-").map(Number);
  return new Intl.DateTimeFormat(formatLocale(), {
    weekday: "short",
    day: "numeric",
    month: "short",
    timeZone: "UTC",
  }).format(new Date(Date.UTC(y, m - 1, d)));
}

/** A list of holidays with their dates; optional ones are marked. */
export function HolidayList({
  items,
  label,
}: {
  items: HolidayDay[];
  label: string;
}) {
  const { t } = useTranslation();
  return (
    <ul className="holiday-list" aria-label={label}>
      {[...items]
        .sort((a, b) => a.date.localeCompare(b.date))
        .map((h) => (
          <li
            key={h.date}
            className={`holiday-list__item${h.optional ? " is-optional" : ""}`}
          >
            <time className="holiday-list__date" dateTime={h.date}>
              {dayLabel(h.date)}
            </time>
            <span>
              {h.name} {h.optional && <Tag>{t("holidays.optional")}</Tag>}
            </span>
          </li>
        ))}
    </ul>
  );
}
