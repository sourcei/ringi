import { useTranslation } from "react-i18next";

import { HOUR, MIN, clock, hourOf, minutesInZone } from "./time";

export interface RibbonPunch {
  kind: "in" | "out";
  at: string;
}

export interface DayRibbonProps {
  timeZone: string;
  now: Date;
  /** The shift as instants; without one the ribbon shows 06:00 to 22:00. */
  shiftStart?: string;
  shiftEnd?: string;
  punches?: RibbonPunch[];
  /** Optional heading for the shift band, e.g. "General 09:30–18:30". */
  shiftLabel?: string;
}

/**
 * Today as a timeline: hour ticks, the shift as a band, time worked as solid
 * spans, check-ins as marks and "now" as a vermilion line. It is the one
 * bold element of the home and sign-in screens.
 */
export function DayRibbon({ timeZone, now, shiftStart, shiftEnd, punches = [], shiftLabel }: DayRibbonProps) {
  const { t } = useTranslation();
  let from: number;
  let to: number;
  if (shiftStart && shiftEnd) {
    const s = Date.parse(shiftStart);
    const e = Date.parse(shiftEnd);
    from = s - 3 * HOUR;
    to = e + 3 * HOUR;
  } else {
    const todayStart = now.getTime() - minutesInZone(now, timeZone) * MIN;
    from = todayStart;
    to = todayStart + 24 * HOUR;
  }
  // Snap the window to whole hours so the ticks land on round times.
  from -= (minutesInZone(new Date(from), timeZone) % 60) * MIN;
  to += ((60 - (minutesInZone(new Date(to), timeZone) % 60)) % 60) * MIN;
  const span = to - from;
  const pct = (ms: number) => `${Math.min(100, Math.max(0, ((ms - from) / span) * 100)).toFixed(3)}%`;

  const ticks: number[] = [];
  for (let x = from; x <= to; x += HOUR) ticks.push(x);
  // Label every second hour on a working-day window, every third on a full day.
  const every = ticks.length > 18 ? 3 : 2;
  const nowMs = now.getTime();

  // Pair check-ins into worked spans; an open check-in runs until now.
  const spans: [number, number][] = [];
  let open: number | null = null;
  for (const p of [...punches].sort((a, b) => a.at.localeCompare(b.at))) {
    const at = Date.parse(p.at);
    if (p.kind === "in" && open === null) open = at;
    if (p.kind === "out" && open !== null) {
      spans.push([open, at]);
      open = null;
    }
  }
  if (open !== null) spans.push([open, Math.max(open, nowMs)]);

  const summary = [
    shiftStart && shiftEnd ? t("ribbon.shift", { from: clock(new Date(shiftStart), timeZone), to: clock(new Date(shiftEnd), timeZone) }) : null,
    ...punches.map((p) => t(p.kind === "in" ? "ribbon.in" : "ribbon.out", { time: clock(new Date(p.at), timeZone) })),
    t("ribbon.now", { time: clock(now, timeZone) }),
  ].filter(Boolean);

  return (
    <figure className="ribbon">
      <figcaption className="hx-visually-hidden">{summary.join(". ")}</figcaption>
      <div className="ribbon__track" aria-hidden="true">
        {ticks.map((x, i) => (
          <span key={x} className={["ribbon__tick", i % every ? "ribbon__tick--minor" : "", i === ticks.length - 1 ? "ribbon__tick--last" : ""].join(" ").trim()} style={{ left: pct(x) }}>
            <span className="ribbon__hour">{hourOf(new Date(x), timeZone)}</span>
          </span>
        ))}
        {nowMs > from && <span className="ribbon__past" style={{ width: pct(nowMs) }} />}
        {shiftStart && shiftEnd && (
          <span className="ribbon__shift" style={{ left: pct(Date.parse(shiftStart)), right: `calc(100% - ${pct(Date.parse(shiftEnd))})` }}>
            {shiftLabel && <span className="ribbon__shift-label">{shiftLabel}</span>}
          </span>
        )}
        {spans.map(([a, b]) => (
          <span key={a} className="ribbon__worked" style={{ left: pct(a), width: `calc(${pct(b)} - ${pct(a)})` }} />
        ))}
        {punches.map((p) => (
          <span key={p.at + p.kind} className={`ribbon__punch ribbon__punch--${p.kind}`} style={{ left: pct(Date.parse(p.at)) }}>
            <span className="ribbon__punch-time">{clock(new Date(p.at), timeZone)}</span>
          </span>
        ))}
        {nowMs >= from && nowMs <= to && (
          <span className="ribbon__now" style={{ left: pct(nowMs) }}>
            <span className="ribbon__now-time">{clock(now, timeZone)}</span>
          </span>
        )}
      </div>
    </figure>
  );
}

