import type { Schemas } from "@ringi/api-client";
import { Alert, Button, SelectField, Tag, TextAreaField, TextField } from "@ringi/ui";
import { useId, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { fieldErrors, problemMessage } from "../../api/errors";
import { formatDate } from "../../i18n/format";
import { formatHours, mondayOf, parseHours } from "../timesheets/format";
import { fieldsOf, useMyProjects, useTodoActions, type Todo, type TodoFields } from "./useTodos";

function taskOptions(projects: Schemas["MyProject"][], projectId: string) {
  return (projects.find((p) => p.id === projectId)?.tasks ?? []).map((t) => ({ value: t.id, label: t.name }));
}

interface FormProps {
  initial: TodoFields;
  submitLabel: string;
  busy: boolean;
  error: unknown;
  /** Start with the details (dates, estimate, project, note) open. */
  detailed?: boolean;
  onSubmit: (f: TodoFields) => void;
  onCancel?: () => void;
}

/** Add or edit a to-do: a title, with dates, estimate, project and note behind "More details". */
export function TodoForm({ initial, submitLabel, busy, error, detailed = false, onSubmit, onCancel }: FormProps) {
  const { t } = useTranslation();
  const projects = useMyProjects();
  const [f, setF] = useState<TodoFields>(initial);
  const [estimate, setEstimate] = useState(initial.estimate_minutes ? formatHours(initial.estimate_minutes) : "");
  const [open, setOpen] = useState(detailed);
  const detailsId = useId();
  const errs = fieldErrors(t, error);
  const minutes = parseHours(estimate);
  const badEstimate = minutes === null || (minutes ?? 0) > 1440;
  const set = (patch: Partial<TodoFields>) => setF((cur) => ({ ...cur, ...patch }));
  const list = projects.data?.items ?? [];

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!f.title.trim() || badEstimate) return;
    onSubmit({
      ...f,
      title: f.title.trim(),
      note: f.note?.trim() || undefined,
      due_date: f.due_date || undefined,
      estimate_minutes: minutes || undefined,
      project_id: f.project_id || undefined,
      task_id: f.project_id ? f.task_id || undefined : undefined,
    });
  };

  return (
    <form className="todo-form" onSubmit={submit} noValidate>
      {Boolean(error) && Object.keys(errs).length === 0 && <Alert tone="error">{problemMessage(t, error)}</Alert>}
      <div className="todo-form__main">
        <TextField
          label={t("todos.titleLabel")}
          value={f.title}
          maxLength={300}
          required
          onChange={(e) => set({ title: e.target.value })}
          error={errs.title}
        />
        <Button type="button" variant="ghost" aria-expanded={open} aria-controls={detailsId} onClick={() => setOpen(!open)}>
          {open ? t("todos.fewerDetails") : t("todos.moreDetails")}
        </Button>
      </div>
      <div id={detailsId} className="todo-form__details" hidden={!open}>
        <TextField label={t("todos.day")} type="date" value={f.day} required onChange={(e) => set({ day: e.target.value })} error={errs.day} />
        <TextField label={t("todos.dueDate")} type="date" value={f.due_date ?? ""} onChange={(e) => set({ due_date: e.target.value })} error={errs.due_date} />
        <TextField
          label={t("todos.estimate")}
          hint={t("todos.estimateHint")}
          value={estimate}
          inputMode="decimal"
          onChange={(e) => setEstimate(e.target.value)}
          error={badEstimate ? t("timesheets.badHours") : errs.estimate_minutes}
        />
        <SelectField
          label={t("todos.project")}
          placeholder={t("todos.noProject")}
          value={f.project_id ?? ""}
          options={list.map((p) => ({ value: p.id, label: p.name }))}
          onChange={(e) => set({ project_id: e.target.value, task_id: undefined })}
          error={errs.project_id}
        />
        {f.project_id && (
          <SelectField
            label={t("todos.task")}
            placeholder={t("todos.noTask")}
            value={f.task_id ?? ""}
            options={taskOptions(list, f.project_id)}
            onChange={(e) => set({ task_id: e.target.value })}
            error={errs.task_id}
          />
        )}
        <TextAreaField label={t("todos.note")} value={f.note ?? ""} maxLength={2000} rows={2} onChange={(e) => set({ note: e.target.value })} />
      </div>
      <div className="todo-form__actions">
        <Button type="submit" disabled={busy || !f.title.trim() || badEstimate}>
          {submitLabel}
        </Button>
        {onCancel && (
          <Button type="button" variant="secondary" onClick={onCancel}>
            {t("common.cancel")}
          </Button>
        )}
      </div>
    </form>
  );
}

/** Log a to-do's time to the timesheet: hours, a task when it has none, and the day. */
function LogForm({ todo, today, onDone }: { todo: Todo; today: string; onDone: () => void }) {
  const { t } = useTranslation();
  const projects = useMyProjects();
  const { log } = useTodoActions();
  const [hours, setHours] = useState(todo.estimate_minutes ? formatHours(todo.estimate_minutes) : "");
  const [projectId, setProjectId] = useState(todo.project_id ?? "");
  const [taskId, setTaskId] = useState(todo.task_id ?? "");
  const [date, setDate] = useState(todo.day > today ? today : todo.day);
  const minutes = parseHours(hours);
  const valid = minutes !== null && minutes > 0 && minutes <= 1440 && Boolean(taskId) && date <= today;
  const errs = fieldErrors(t, log.error);
  const list = projects.data?.items ?? [];

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!valid || minutes === null) return;
    log.mutate({ id: todo.id, body: { minutes, task_id: taskId, date } }, { onSuccess: onDone });
  };

  return (
    <form className="todo-log" onSubmit={submit} noValidate aria-label={t("todos.logTitle", { title: todo.title })}>
      {log.isError && Object.keys(errs).length === 0 && <Alert tone="error">{problemMessage(t, log.error)}</Alert>}
      {list.length === 0 && projects.isSuccess && <p className="muted">{t("todos.logNoProjects")}</p>}
      <div className="todo-log__fields">
        <TextField
          label={t("todos.hours")}
          hint={t("todos.estimateHint")}
          value={hours}
          inputMode="decimal"
          autoFocus
          onChange={(e) => setHours(e.target.value)}
          error={hours && (minutes === null || minutes > 1440) ? t("timesheets.badHours") : errs.minutes}
        />
        {!todo.task_id && (
          <>
            <SelectField
              label={t("todos.project")}
              placeholder={t("todos.pickProject")}
              value={projectId}
              options={list.map((p) => ({ value: p.id, label: p.name }))}
              onChange={(e) => {
                setProjectId(e.target.value);
                setTaskId("");
              }}
            />
            <SelectField
              label={t("todos.task")}
              placeholder={t("todos.pickTask")}
              value={taskId}
              options={taskOptions(list, projectId)}
              onChange={(e) => setTaskId(e.target.value)}
              error={errs.task_id}
              disabled={!projectId}
            />
          </>
        )}
        <TextField label={t("todos.logDate")} type="date" value={date} max={today} onChange={(e) => setDate(e.target.value)} error={errs.date} />
      </div>
      <p className="muted">{t("todos.logHint")}</p>
      <div className="todo-form__actions">
        <Button type="submit" disabled={!valid || log.isPending}>
          {t("todos.logAction")}
        </Button>
        <Button type="button" variant="secondary" onClick={onDone}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}

interface ItemProps {
  todo: Todo;
  today: string;
  /** Compact rows for the Home card: no editing, logging or reordering. */
  compact?: boolean;
  onMoveUp?: () => void;
  onMoveDown?: () => void;
  /** Shown for carried-over to-dos. */
  onMoveToToday?: () => void;
}

/** One to-do: a checkbox, its title and details, and its actions. */
export function TodoItem({ todo, today, compact = false, onMoveUp, onMoveDown, onMoveToToday }: ItemProps) {
  const { t } = useTranslation();
  const { update, remove } = useTodoActions();
  const [mode, setMode] = useState<"view" | "edit" | "log">("view");
  const boxId = useId();
  const done = todo.status === "done";
  const toggle = () => update.mutate({ id: todo.id, body: { ...fieldsOf(todo), done: !done } });

  if (mode === "edit") {
    return (
      <li className="todo is-editing">
        <TodoForm
          initial={fieldsOf(todo)}
          detailed
          submitLabel={t("todos.save")}
          busy={update.isPending}
          error={update.error}
          onSubmit={(f) => update.mutate({ id: todo.id, body: { ...f, done } }, { onSuccess: () => setMode("view") })}
          onCancel={() => {
            update.reset();
            setMode("view");
          }}
        />
      </li>
    );
  }

  const link = [todo.project_name, todo.task_name].filter(Boolean).join(" / ");
  return (
    <li className={`todo is-${todo.status}`}>
      <div className="todo__row">
        <input id={boxId} type="checkbox" className="todo__check" checked={done} onChange={toggle} disabled={update.isPending} />
        <div className="todo__body">
          <label htmlFor={boxId} className="todo__title">
            {todo.title}
          </label>
          <p className="todo__meta">
            {todo.status === "overdue" && <Tag tone="negative">{t("todos.status.overdue")}</Tag>}
            {link && <span>{link}</span>}
            {todo.due_date && <span>{t("todos.dueOn", { date: formatDate(todo.due_date) })}</span>}
            {onMoveToToday && <span>{t("todos.plannedFor", { date: formatDate(todo.day) })}</span>}
            {todo.estimate_minutes && <span>{t("todos.estimateShort", { hours: formatHours(todo.estimate_minutes) })}</span>}
            {todo.logged_minutes > 0 && (
              <Link to={`/timesheets?week=${mondayOf(todo.logs.at(-1)?.date ?? todo.day)}`}>
                {t("todos.loggedShort", { hours: formatHours(todo.logged_minutes) })}
              </Link>
            )}
          </p>
          {!compact && todo.note && <p className="todo__note">{todo.note}</p>}
        </div>
        {!compact && (
          <div className="todo__actions">
            {onMoveToToday && (
              <Button variant="secondary" onClick={onMoveToToday}>
                {t("todos.moveToToday")}
              </Button>
            )}
            {onMoveUp && (
              <Button variant="ghost" onClick={onMoveUp} aria-label={t("todos.moveUp", { title: todo.title })}>
                ↑
              </Button>
            )}
            {onMoveDown && (
              <Button variant="ghost" onClick={onMoveDown} aria-label={t("todos.moveDown", { title: todo.title })}>
                ↓
              </Button>
            )}
            <Button variant="ghost" onClick={() => setMode(mode === "log" ? "view" : "log")} aria-expanded={mode === "log"}>
              {t("todos.log")}
            </Button>
            <Button variant="ghost" onClick={() => setMode("edit")} aria-label={t("todos.editLabel", { title: todo.title })}>
              {t("todos.edit")}
            </Button>
            <Button
              variant="ghost"
              onClick={() => {
                if (window.confirm(todo.logged_minutes > 0 ? t("todos.confirmDeleteLogged") : t("todos.confirmDelete"))) remove.mutate(todo.id);
              }}
              aria-label={t("todos.deleteLabel", { title: todo.title })}
            >
              {t("todos.delete")}
            </Button>
          </div>
        )}
      </div>
      {(update.isError || remove.isError) && <Alert tone="error">{problemMessage(t, update.error ?? remove.error)}</Alert>}
      {mode === "log" && <LogForm todo={todo} today={today} onDone={() => setMode("view")} />}
    </li>
  );
}
