import type { Schemas } from "@ringi/api-client";
import { useSearchParams } from "react-router";

import { formatHours, isMonday, thisMonday } from "./format";

/** One task's week: cell text as typed, and a note per day. */
export interface Row {
  taskId: string;
  taskName: string;
  projectName: string;
  clientName?: string;
  billable: boolean;
  cells: string[];
  notes: string[];
}

/** Builds grid rows from saved entries, in the order tasks first appear. */
export function rowsFromEntries(dates: string[], entries: Schemas["TimesheetEntry"][]): Row[] {
  const rows = new Map<string, Row>();
  for (const e of entries) {
    let r = rows.get(e.task_id);
    if (!r) {
      r = { taskId: e.task_id, taskName: e.task_name, projectName: e.project_name, clientName: e.client_name, billable: e.billable,
        cells: dates.map(() => ""), notes: dates.map(() => "") };
      rows.set(e.task_id, r);
    }
    const i = dates.indexOf(e.date);
    if (i >= 0) {
      r.cells[i] = formatHours(e.minutes, true);
      r.notes[i] = e.note ?? "";
    }
  }
  return [...rows.values()];
}

/** The week from ?week=, or the current week. */
export function useWeekParam(): [string, (week: string) => void] {
  const [params, setParams] = useSearchParams();
  const raw = params.get("week");
  const week = isMonday(raw) ? raw : thisMonday();
  return [week, (w) => setParams(w === thisMonday() ? {} : { week: w })];
}
