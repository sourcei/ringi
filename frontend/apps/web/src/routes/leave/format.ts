import type { TFunction } from "i18next";

import { formatDate } from "../../i18n/format";
import { formatLocale } from "../../i18n/formatLocale";

/** "2.5 days", "1 day" in the user's locale. */
export function formatDays(t: TFunction, days: number): string {
  const n = new Intl.NumberFormat(formatLocale(), { maximumFractionDigits: 2 }).format(days);
  return t("leave.days", { count: days, n });
}

/** "3 Mar 2026" or "3 Mar 2026 – 5 Mar 2026", with half-day notes. */
export function formatSpan(t: TFunction, r: { start_date: string; end_date: string; start_half: boolean; end_half: boolean }): string {
  if (r.start_date === r.end_date) {
    const d = formatDate(r.start_date);
    if (r.start_half) return t("leave.afternoonOf", { date: d });
    if (r.end_half) return t("leave.morningOf", { date: d });
    return d;
  }
  const start = r.start_half ? t("leave.afternoonOf", { date: formatDate(r.start_date) }) : formatDate(r.start_date);
  const end = r.end_half ? t("leave.morningOf", { date: formatDate(r.end_date) }) : formatDate(r.end_date);
  return t("leave.range", { start, end });
}

/** Today as YYYY-MM-DD in the browser's time zone. */
export function todayISO(): string {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

/** "Thu 24 Dec" for day tiles. */
export function formatDayShort(iso: string): string {
  const [y = 1970, m = 1, d = 1] = iso.split("-").map(Number);
  return new Intl.DateTimeFormat(formatLocale(), { weekday: "short", day: "numeric", month: "short", timeZone: "UTC" }).format(new Date(Date.UTC(y, m - 1, d)));
}
