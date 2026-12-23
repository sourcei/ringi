import type { TFunction } from "i18next";

import { formatLocale } from "../../i18n/formatLocale";

/** "7 h 05 m" style durations. */
export function formatMinutes(t: TFunction, minutes: number): string {
  const h = Math.floor(minutes / 60);
  const m = minutes % 60;
  // Non-breaking spaces keep "2 h 05 m" on one line.
  return t("attendance.duration", { h, m: String(m).padStart(2, "0") }).replace(/ /g, "\u00a0");
}

/** Time of day of an instant in a time zone, e.g. "09:05". */
export function formatClock(iso: string | undefined, timeZone: string): string {
  if (!iso) return "";
  return new Intl.DateTimeFormat(formatLocale(), { hour: "2-digit", minute: "2-digit", timeZone }).format(new Date(iso));
}

export const STATUSES = ["present", "late", "half_day", "absent", "on_leave", "holiday", "weekly_off"] as const;
export type Status = (typeof STATUSES)[number];

export const iso = (y: number, m: number, d: number) => `${y}-${String(m).padStart(2, "0")}-${String(d).padStart(2, "0")}`;

/** Calendar weeks (Monday first) covering a month, with null padding. */
export function monthWeeks(y: number, m: number): (string | null)[][] {
  const days = new Date(Date.UTC(y, m, 0)).getUTCDate();
  const lead = (new Date(Date.UTC(y, m - 1, 1)).getUTCDay() + 6) % 7;
  const cells: (string | null)[] = [...Array<null>(lead).fill(null), ...Array.from({ length: days }, (_, i) => iso(y, m, i + 1))];
  while (cells.length % 7) cells.push(null);
  const weeks: (string | null)[][] = [];
  for (let i = 0; i < cells.length; i += 7) weeks.push(cells.slice(i, i + 7));
  return weeks;
}
