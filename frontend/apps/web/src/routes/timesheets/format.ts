import { formatLocale } from "../../i18n/formatLocale";
import { todayISO } from "../leave/format";

const parse = (iso: string) => {
  const [y = 1970, m = 1, d = 1] = iso.split("-").map(Number);
  return new Date(Date.UTC(y, m - 1, d));
};
const toISO = (d: Date) => d.toISOString().slice(0, 10);

/** The ISO date n days after iso. */
export function addDays(iso: string, n: number): string {
  const d = parse(iso);
  d.setUTCDate(d.getUTCDate() + n);
  return toISO(d);
}

/** The Monday on or before iso. */
export function mondayOf(iso: string): string {
  const d = parse(iso);
  return addDays(iso, -((d.getUTCDay() + 6) % 7));
}

/** Whether iso is a valid date that falls on a Monday. */
export function isMonday(iso: string | null | undefined): iso is string {
  if (!iso || !/^\d{4}-\d{2}-\d{2}$/.test(iso)) return false;
  const d = parse(iso);
  return toISO(d) === iso && d.getUTCDay() === 1;
}

/** The Monday of the current week, in the browser's time zone. */
export function thisMonday(): string {
  return mondayOf(todayISO());
}

/** The seven dates of the week starting on monday. */
export function weekDates(monday: string): string[] {
  return Array.from({ length: 7 }, (_, i) => addDays(monday, i));
}

/** "Mon 2" style column headings. */
export function dayHeading(iso: string): { weekday: string; day: string } {
  const d = parse(iso);
  return {
    weekday: new Intl.DateTimeFormat(formatLocale(), { weekday: "short", timeZone: "UTC" }).format(d),
    day: String(d.getUTCDate()),
  };
}

/**
 * Parses hours typed into a cell: "7.5", "7,5", "7:30", "7h30", "7h" or "45m".
 * Returns minutes, 0 for an empty cell, or null when it can't be read.
 */
export function parseHours(text: string): number | null {
  const s = text.trim().toLowerCase().replace(/\s+/g, "");
  if (s === "") return 0;
  let m = /^(\d{1,2})(?::|h)(\d{1,2})m?$/.exec(s);
  if (m) {
    const mins = Number(m[2]);
    return mins < 60 ? Number(m[1]) * 60 + mins : null;
  }
  m = /^(\d{1,2})h$/.exec(s);
  if (m) return Number(m[1]) * 60;
  m = /^(\d{1,3})m$/.exec(s);
  if (m) return Number(m[1]);
  m = /^(\d{0,2})(?:[.,](\d{1,2}))?$/.exec(s);
  if (m && (m[1] || m[2])) return Math.round(Number(`${m[1] || "0"}.${m[2] ?? "0"}`) * 60);
  return null;
}

/** Minutes as "7:30" for cells and totals; empty for zero when blank is set. */
export function formatHours(minutes: number, blank = false): string {
  if (minutes === 0 && blank) return "";
  return `${Math.floor(minutes / 60)}:${String(minutes % 60).padStart(2, "0")}`;
}
