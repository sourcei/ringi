import type { Schemas } from "@ringi/api-client";
import { Alert, Button, SelectField } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { formatDate } from "../../i18n/format";
import { todayISO } from "../leave/format";
import { addDays, formatHours, parseHours, thisMonday, weekDates } from "./format";
import { rowsFromEntries, useWeekParam, type Row } from "./rows";
import { TimesheetTabs } from "./TimesheetTabs";
import { StatusTag, WarningList, WeekTable } from "./WeekTable";

type Sheet = Schemas["Timesheet"];


/** Previous / next week arrows around the week's dates. */
export function WeekNav({ week, onChange }: { week: string; onChange: (week: string) => void }) {
  const { t } = useTranslation();
  const current = thisMonday();
  return (
    <div className="month-nav ts-week-nav">
      <Button variant="ghost" onClick={() => onChange(addDays(week, -7))} aria-label={t("timesheets.prevWeek")}>
        ←
      </Button>
      <h2 className="month-nav__title ts-week-nav__title" aria-live="polite">
        {t("timesheets.weekOf", { start: formatDate(week), end: formatDate(addDays(week, 6)) })}
      </h2>
      <Button variant="ghost" onClick={() => onChange(addDays(week, 7))} aria-label={t("timesheets.nextWeek")}>
        →
      </Button>
      {week !== current && (
        <Button variant="secondary" onClick={() => onChange(current)}>
          {t("timesheets.thisWeek")}
        </Button>
      )}
    </div>
  );
}

/** The caller's week: log hours per task and day, save, send for approval. */
export function TimesheetPage() {
  const { t } = useTranslation();
  const [week, setWeek] = useWeekParam();
  const sheet = useQuery({
    queryKey: ["timesheets", "me", week],
    queryFn: () => unwrap(api.GET("/me/timesheets/{week_start}", { params: { path: { week_start: week } } })),
    // The editor resets whenever this data changes, so never refetch while someone types.
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  const projects = useQuery({ queryKey: ["me", "projects"], queryFn: () => unwrap(api.GET("/me/projects")) });
  const [notice, setNotice] = useState<Notice>(null);
  const changeWeek = (w: string) => {
    setNotice(null);
    setWeek(w);
  };
  return (
    <section aria-labelledby="ts-title">
      <h1 id="ts-title" className="page-title">
        {t("timesheets.title")}
      </h1>
      <TimesheetTabs />
      <p className="lede">{t("timesheets.lede")}</p>
      <WeekNav week={week} onChange={changeWeek} />
      {sheet.isError && <Alert tone="error">{problemMessage(t, sheet.error)}</Alert>}
      {projects.isError && <Alert tone="error">{problemMessage(t, projects.error)}</Alert>}
      {(sheet.isPending || projects.isPending) && <p role="status">{t("app.loading")}</p>}
      {sheet.data && projects.data && (
        <WeekEditor
          key={`${week}-${sheet.dataUpdatedAt}`}
          week={week}
          sheet={sheet.data}
          projects={projects.data.items}
          notice={notice}
          setNotice={setNotice}
        />
      )}
      <History />
    </section>
  );
}

type Notice = "saved" | "submitted" | "withdrawn" | null;

interface EditorProps {
  week: string;
  sheet: Sheet;
  projects: Schemas["MyProject"][];
  notice: Notice;
  setNotice: (n: Notice) => void;
}

function WeekEditor({ week, sheet, projects, notice, setNotice }: EditorProps) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const dates = useMemo(() => weekDates(week), [week]);
  const initial = useMemo(() => rowsFromEntries(dates, sheet.entries), [dates, sheet.entries]);
  const [rows, setRows] = useState<Row[]>(initial);
  const [pick, setPick] = useState("");
  const locked = sheet.status === "submitted" || sheet.status === "approved";
  const dirty = JSON.stringify(rows) !== JSON.stringify(initial);
  const today = todayISO();

  useEffect(() => {
    if (!dirty) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);

  const update = (taskId: string, fn: (r: Row) => Row) => {
    setNotice(null);
    setRows((cur) => cur.map((r) => (r.taskId === taskId ? fn(r) : r)));
  };
  const entries = () =>
    rows.flatMap((r) =>
      dates.flatMap((date, i) => {
        const minutes = parseHours(r.cells[i] ?? "") ?? 0;
        const note = (r.notes[i] ?? "").trim();
        return minutes > 0 ? [{ task_id: r.taskId, date, minutes, note: note || undefined }] : [];
      }),
    );
  const refresh = (data: Sheet) => {
    qc.setQueryData(["timesheets", "me", week], data);
    void qc.invalidateQueries({ queryKey: ["timesheets", "me", "history"] });
  };
  const save = useMutation({
    mutationFn: () => unwrap(api.PUT("/me/timesheets/{week_start}", { params: { path: { week_start: week } }, body: { entries: entries() } })),
    onSuccess: (data) => {
      refresh(data);
      setNotice("saved");
    },
  });
  const submit = useMutation({
    mutationFn: async () => {
      if (dirty || sheet.status === "not_started") await save.mutateAsync();
      return unwrap(api.POST("/me/timesheets/{week_start}/submit", { params: { path: { week_start: week } } }));
    },
    onSuccess: (data) => {
      refresh(data);
      void qc.invalidateQueries({ queryKey: ["inbox"] });
      setNotice("submitted");
    },
  });
  const withdraw = useMutation({
    mutationFn: () => unwrap(api.POST("/me/timesheets/{week_start}/withdraw", { params: { path: { week_start: week } } })),
    onSuccess: (data) => {
      refresh(data);
      setNotice("withdrawn");
    },
  });

  // Server errors name entries by their position in the request; map them back to cells.
  const sent = save.isError ? entries() : [];
  const errs = fieldErrors(t, save.error);
  const cellErrors: Record<string, string> = {};
  for (const [field, msg] of Object.entries(errs)) {
    const m = /^entries\.(\d+)\./.exec(field);
    const e = m ? sent[Number(m[1])] : undefined;
    if (e) cellErrors[`${e.task_id}|${e.date}`] = msg;
  }

  const inGrid = new Set(rows.map((r) => r.taskId));
  const options = projects.flatMap((p) =>
    p.tasks.filter((task) => !inGrid.has(task.id)).map((task) => ({ value: task.id, label: `${p.name}: ${task.name}`, project: p, task })),
  );
  const addRow = () => {
    const o = options.find((x) => x.value === pick);
    if (!o) return;
    setRows((cur) => [
      ...cur,
      { taskId: o.task.id, taskName: o.task.name, projectName: o.project.name, clientName: o.project.client_name, billable: o.task.billable,
        cells: dates.map(() => ""), notes: dates.map(() => "") },
    ]);
    setPick("");
  };
  const anyBad = rows.some((r) => r.cells.some((c) => parseHours(c) === null));
  const logged = rows.reduce((s, r) => s + r.cells.reduce((a, c) => a + (parseHours(c) ?? 0), 0), 0);
  const busy = save.isPending || submit.isPending || withdraw.isPending;
  const error = save.error ?? submit.error ?? withdraw.error;

  if (projects.length === 0 && rows.length === 0) {
    return <p className="empty">{t("timesheets.noProjects")}</p>;
  }
  return (
    <div className="ts-week">
      <div className="ts-week__status">
        <StatusTag status={sheet.status} />
        {sheet.warnings > 0 && <span className="ts-week__flag">{t("timesheets.warningCount", { count: sheet.warnings })}</span>}
      </div>
      {sheet.status === "rejected" && (
        <Alert tone="error">{sheet.decision_note ? t("timesheets.sentBack", { note: sheet.decision_note }) : t("timesheets.sentBackNoNote")}</Alert>
      )}
      {sheet.status === "submitted" && <Alert tone="info">{t("timesheets.lockedSubmitted")}</Alert>}
      {sheet.status === "approved" && <Alert tone="success">{t("timesheets.lockedApproved")}</Alert>}
      <WeekTable
        dates={dates}
        rows={rows}
        days={sheet.days}
        cellErrors={cellErrors}
        lastLoggable={today}
        {...(locked
          ? {}
          : {
              onCell: (id: string, i: number, text: string) => update(id, (r) => ({ ...r, cells: r.cells.map((c, j) => (j === i ? text : c)) })),
              onNote: (id: string, i: number, text: string) => update(id, (r) => ({ ...r, notes: r.notes.map((n, j) => (j === i ? text : n)) })),
              onRemove: (id: string) => setRows((cur) => cur.filter((r) => r.taskId !== id)),
            })}
      />
      {!locked && options.length > 0 && (
        <div className="ts-add">
          <SelectField
            label={t("timesheets.addTask")}
            value={pick}
            onChange={(e) => setPick(e.target.value)}
            options={[{ value: "", label: t("timesheets.chooseTask") }, ...options.map((o) => ({ value: o.value, label: o.label }))]}
          />
          <Button variant="secondary" onClick={addRow} disabled={!pick}>
            {t("timesheets.add")}
          </Button>
        </div>
      )}
      {!locked && <p className="muted ts-hint">{t("timesheets.hoursHint")}</p>}
      <WarningList days={sheet.days} />
      {anyBad && <Alert tone="error">{t("timesheets.badHours")}</Alert>}
      {error && <Alert tone="error">{problemMessage(t, error)}</Alert>}
      {notice && !dirty && <Alert tone="success">{t(`timesheets.${notice}`)}</Alert>}
      {dirty && !locked && <p className="ts-unsaved" role="status">{t("timesheets.unsaved")}</p>}
      <div className="form__actions">
        {!locked && (
          <>
            <Button busy={submit.isPending} disabled={busy || anyBad || logged === 0 || week > today} onClick={() => submit.mutate()}>
              {t("timesheets.submit")}
            </Button>
            <Button variant="secondary" busy={save.isPending} disabled={busy || anyBad || !dirty} onClick={() => save.mutate()}>
              {t("timesheets.save")}
            </Button>
          </>
        )}
        {sheet.status === "submitted" && (
          <Button variant="secondary" busy={withdraw.isPending} disabled={busy} onClick={() => withdraw.mutate()}>
            {t("timesheets.withdraw")}
          </Button>
        )}
        <span className="ts-week__logged num">
          {t("timesheets.logged")} <strong>{formatHours(logged)}</strong>
        </span>
      </div>
    </div>
  );
}

/** The caller's saved weeks, newest first. */
function History() {
  const { t } = useTranslation();
  const q = useQuery({
    queryKey: ["timesheets", "me", "history"],
    queryFn: () => unwrap(api.GET("/me/timesheets", { params: { query: { limit: 12 } } })),
  });
  if (!q.data || q.data.items.length === 0) return null;
  return (
    <section aria-labelledby="ts-history" className="panel ts-history">
      <h2 id="ts-history" className="section-title">
        {t("timesheets.history")}
      </h2>
      <ul className="ts-history__list">
        {q.data.items.map((s) => (
          <li key={s.week_start}>
            <Link to={`/timesheets?week=${s.week_start}`}>{t("timesheets.weekOf", { start: formatDate(s.week_start), end: formatDate(addDays(s.week_start, 6)) })}</Link>
            <span className="num">{formatHours(s.logged_minutes)}</span>
            <StatusTag status={s.status} />
          </li>
        ))}
      </ul>
    </section>
  );
}
