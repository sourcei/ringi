import { useEffect, useState } from "react";

import { formatLocale } from "../i18n/formatLocale";

export const MIN = 60_000;
export const HOUR = 60 * MIN;

/** The current time, updated every interval (default 30 s). */
export function useNow(interval = 30_000): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = window.setInterval(() => setNow(new Date()), interval);
    return () => window.clearInterval(id);
  }, [interval]);
  return now;
}

/** HH:MM on a 24-hour clock in a time zone. */
export function clock(d: Date, timeZone: string) {
  return new Intl.DateTimeFormat(formatLocale(), { hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone }).format(d);
}

export function hourOf(d: Date, timeZone: string) {
  return new Intl.DateTimeFormat("en-GB", { hour: "2-digit", hourCycle: "h23", timeZone }).format(d);
}

/** Midnight-relative minutes of an instant in a time zone. */
export function minutesInZone(d: Date, timeZone: string) {
  const parts = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone }).formatToParts(d);
  const h = Number(parts.find((p) => p.type === "hour")?.value ?? 0);
  const m = Number(parts.find((p) => p.type === "minute")?.value ?? 0);
  return h * 60 + m;
}

