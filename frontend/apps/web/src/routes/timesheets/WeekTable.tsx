import type { Schemas } from "@ringi/api-client";
import { Tag } from "@ringi/ui";
import { Fragment, useState } from "react";
import { useTranslation } from "react-i18next";

import { formatDate } from "../../i18n/format";
import { dayHeading, formatHours, parseHours } from "./format";
import type { Row } from "./rows";

type Day = Schemas["TimesheetDay"];


export interface WeekTableProps {
  dates: string[];
  rows: Row[];
  days: Day[];
  /** Editable grids pass these; read-only grids leave them out. */
  onCell?: (taskId: string, i: number, text: string) => void;
  onNote?: (taskId: string, i: number, text: string) => void;
  onRemove?: (taskId: string) => void;
  /** Dates after this can't be logged yet. */
  lastLoggable?: string;
  /** Field errors from the server, keyed by row and date. */
  cellErrors?: Record<string, string>;
}

const minutesOf = (text: string) => parseHours(text) ?? 0;

/** The week as a grid: tasks down the side, days across, totals at the edges. */
export function WeekTable({ dates, rows, days, onCell, onNote, onRemove, lastLoggable, cellErrors = {} }: WeekTableProps) {
  const { t } = useTranslation();
  const editable = onCell !== undefined;
  const [openNotes, setOpenNotes] = useState<Set<string>>(new Set());
  const dayTotals = dates.map((_, i) => rows.reduce((sum, r) => sum + minutesOf(r.cells[i] ?? ""), 0));
  const total = dayTotals.reduce((a, b) => a + b, 0);
  const byDate = new Map(days.map((d) => [d.date, d]));
  const toggleNotes = (id: string) =>
    setOpenNotes((cur) => {
      const next = new Set(cur);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  return (
    <div className="ts-grid-wrap">
      <table className="ts-grid">
        <thead>
          <tr>
            <th scope="col" className="ts-grid__task">
              {t("timesheets.task")}
            </th>
            {dates.map((d) => {
              const h = dayHeading(d);
              const day = byDate.get(d);
              const off = day?.attendance_status === "holiday" || day?.attendance_status === "weekly_off" || day?.attendance_status === "on_leave";
              return (
                <th key={d} scope="col" className={`ts-grid__day${off ? " is-off" : ""}`} title={day?.holiday_name ?? undefined}>
                  <span className="ts-grid__weekday">{h.weekday}</span> <span className="ts-grid__date">{h.day}</span>
                </th>
              );
            })}
            <th scope="col" className="ts-grid__total">
              {t("timesheets.total")}
            </th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => {
            const rowTotal = r.cells.reduce((s, c) => s + minutesOf(c), 0);
            const notesOpen = openNotes.has(r.taskId) || (!editable && r.notes.some(Boolean));
            const hasNotes = r.notes.some(Boolean);
            return (
              <Fragment key={r.taskId}>
                <tr className="ts-grid__row">
                  <th scope="row" className="ts-grid__task">
                    <span className="ts-grid__task-name">{r.taskName}</span>
                    <span className="ts-grid__project">
                      {r.projectName}
                      {r.clientName && <>, {r.clientName}</>}
                    </span>
                    <span className="ts-grid__row-tools">
                      <Tag tone={r.billable ? "positive" : "neutral"}>{r.billable ? t("timesheets.billable") : t("timesheets.nonBillable")}</Tag>
                      {editable && (
                        <button
                          type="button"
                          className={`ts-link${hasNotes ? " has-notes" : ""}`}
                          aria-expanded={notesOpen}
                          aria-label={notesOpen ? t("timesheets.hideNotes", { task: r.taskName }) : t("timesheets.showNotes", { task: r.taskName })}
                          onClick={() => toggleNotes(r.taskId)}
                        >
                          {t("timesheets.notes")}
                        </button>
                      )}
                      {onRemove && rowTotal === 0 && !hasNotes && (
                        <button type="button" className="ts-link" onClick={() => onRemove(r.taskId)}>
                          {t("timesheets.removeRow", { task: r.taskName })}
                        </button>
                      )}
                    </span>
                  </th>
                  {dates.map((d, i) => {
                    const text = r.cells[i] ?? "";
                    const bad = parseHours(text) === null;
                    const err = cellErrors[`${r.taskId}|${d}`];
                    const label = t("timesheets.hoursFor", { task: r.taskName, date: formatDate(d) });
                    if (!editable) {
                      return (
                        <td key={d} className="ts-grid__cell num">
                          <span className="hx-visually-hidden">{label}: </span>
                          {formatHours(minutesOf(text), true)}
                        </td>
                      );
                    }
                    const locked = lastLoggable !== undefined && d > lastLoggable;
                    return (
                      <td key={d} className={`ts-grid__cell${bad || err ? " is-invalid" : ""}`}>
                        <input
                          className="ts-grid__input"
                          inputMode="decimal"
                          autoComplete="off"
                          aria-label={label}
                          aria-invalid={bad || !!err || undefined}
                          title={bad ? t("timesheets.badHours") : err}
                          disabled={locked}
                          value={text}
                          placeholder={locked ? "" : "0:00"}
                          onChange={(e) => onCell(r.taskId, i, e.target.value)}
                          onBlur={(e) => {
                            const m = parseHours(e.target.value);
                            if (m !== null) onCell(r.taskId, i, formatHours(m, true));
                          }}
                        />
                      </td>
                    );
                  })}
                  <td className="ts-grid__total num">{formatHours(rowTotal)}</td>
                </tr>
                {notesOpen && (
                  <tr className="ts-grid__notes">
                    <th scope="row" className="ts-grid__task ts-grid__notes-label">
                      {t("timesheets.notes")}
                    </th>
                    {dates.map((d, i) => (
                      <td key={d}>
                        {editable ? (
                          <input
                            className="ts-grid__note"
                            maxLength={500}
                            aria-label={t("timesheets.noteFor", { task: r.taskName, date: formatDate(d) })}
                            value={r.notes[i] ?? ""}
                            disabled={minutesOf(r.cells[i] ?? "") === 0 && !(r.notes[i] ?? "")}
                            onChange={(e) => onNote?.(r.taskId, i, e.target.value)}
                          />
                        ) : (
                          <span className="ts-grid__note-text">{r.notes[i]}</span>
                        )}
                      </td>
                    ))}
                    <td />
                  </tr>
                )}
              </Fragment>
            );
          })}
        </tbody>
        <tfoot>
          <tr className="ts-grid__sum">
            <th scope="row" className="ts-grid__task">
              {t("timesheets.dayTotal")}
            </th>
            {dayTotals.map((m, i) => (
              <td key={dates[i]} className="num">
                {formatHours(m, true)}
              </td>
            ))}
            <td className="num ts-grid__grand">{formatHours(total)}</td>
          </tr>
          <tr className="ts-grid__attended">
            <th scope="row" className="ts-grid__task">
              {t("timesheets.attended")}
            </th>
            {dates.map((d) => {
              const day = byDate.get(d);
              return (
                <td key={d} className={`num${day?.warning ? " has-warning" : ""}`}>
                  {day?.attendance_status && ["present", "late", "half_day"].includes(day.attendance_status)
                    ? formatHours(day.attended_minutes ?? 0)
                    : day?.attendance_status
                      ? <abbr title={day.holiday_name ?? t(`attendance.status.${day.attendance_status}`)}>{t(`attendance.short.${day.attendance_status}`)}</abbr>
                      : ""}
                  {day?.warning && <span className="hx-visually-hidden">, {t(`timesheets.warning.${day.warning}`)}</span>}
                </td>
              );
            })}
            <td />
          </tr>
        </tfoot>
      </table>
    </div>
  );
}

/** Days where logged time and attendance disagree, in words. */
export function WarningList({ days }: { days: Day[] }) {
  const { t } = useTranslation();
  const flagged = days.filter((d) => d.warning);
  if (flagged.length === 0) return null;
  return (
    <div className="ts-warnings" role="note">
      <h2 className="ts-warnings__title">{t("timesheets.warningsTitle")}</h2>
      <p className="muted">{t("timesheets.warningsHint")}</p>
      <ul>
        {flagged.map((d) => (
          <li key={d.date}>
            <strong>{formatDate(d.date)}</strong> {t(`timesheets.warning.${d.warning!}`)}
            {d.warning === "more_than_attended" && (
              <span className="muted">
                {" "}
                ({formatHours(d.logged_minutes)} / {formatHours(d.attended_minutes ?? 0)})
              </span>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}


/** The status as a coloured tag. */
export function StatusTag({ status }: { status: Schemas["TimesheetStatus"] }) {
  const { t } = useTranslation();
  const tone = status === "approved" ? "positive" : status === "submitted" ? "warning" : status === "rejected" ? "negative" : "neutral";
  return <Tag tone={tone}>{t(`timesheets.status.${status}`)}</Tag>;
}
