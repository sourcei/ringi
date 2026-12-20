import { formatLocale } from "./formatLocale";

/** Formats a YYYY-MM-DD calendar date without shifting it through a time zone. */
export function formatDate(iso: string | undefined | null): string {
  if (!iso) return "";
  const [y = 1970, m = 1, d = 1] = iso.split("-").map(Number);
  return new Intl.DateTimeFormat(formatLocale(), { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" }).format(
    new Date(Date.UTC(y, m - 1, d)),
  );
}

/** Formats an instant in a time zone. */
export function formatDateTime(iso: string | undefined | null, timeZone?: string): string {
  if (!iso) return "";
  return new Intl.DateTimeFormat(formatLocale(), { dateStyle: "medium", timeStyle: "short", timeZone }).format(new Date(iso));
}
