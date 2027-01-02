import { Alert, Button, SelectField, TextAreaField, TextField } from "@ringi/ui";
import { useQuery } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate, useParams } from "react-router";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { formatDateTime } from "../../i18n/format";
import { formatHours, parseHours } from "../timesheets/format";
import { PRIORITIES, TYPES, useBoard, useIssueActions, useMoveIssue, type Board, type Issue, type IssueUpdate } from "./usePlanner";

/** One issue, or a new one at /issues/new. */
export function IssuePage() {
  const { t } = useTranslation();
  const { id = "", issueId } = useParams();
  const board = useBoard(id);
  const issue = useQuery({
    queryKey: ["issue", issueId],
    queryFn: () => unwrap(api.GET("/issues/{id}", { params: { path: { id: issueId ?? "" } } })),
    enabled: !!issueId,
  });
  const error = board.error ?? issue.error;
  const ready = board.data && (!issueId || issue.data);
  return (
    <section aria-labelledby="issue-title">
      <p className="breadcrumb">
        <Link to={`/projects/${id}`}>{board.data?.project.name ?? t("planner.board")}</Link>
      </p>
      {error && <Alert tone="error">{problemMessage(t, error)}</Alert>}
      {!error && !ready && <p role="status">{t("app.loading")}</p>}
      {board.data && ready && <IssueForm key={issue.data?.id ?? "new"} board={board.data} issue={issue.data} />}
    </section>
  );
}

function IssueForm({ board, issue }: { board: Board; issue?: Issue }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const projectId = board.project.id;
  const { create, update, remove } = useIssueActions(projectId);
  const move = useMoveIssue(projectId);
  const [confirming, setConfirming] = useState(false);
  const [badEstimate, setBadEstimate] = useState(false);
  const [v, setV] = useState({
    title: issue?.title ?? "",
    description: issue?.description ?? "",
    type: issue?.type ?? "task",
    priority: issue?.priority ?? "medium",
    column: issue?.column_id ?? board.columns[0]?.id ?? "",
    assignee: issue?.assignee_id ?? "",
    due: issue?.due_date ?? "",
    estimate: issue?.estimate_minutes ? formatHours(issue.estimate_minutes) : "",
    labels: issue?.labels.join(", ") ?? "",
  });
  const readOnly = board.project.archived;
  const set = (patch: Partial<typeof v>) => {
    update.reset();
    setV({ ...v, ...patch });
  };

  const save = async (e: FormEvent) => {
    e.preventDefault();
    const minutes = parseHours(v.estimate);
    setBadEstimate(minutes === null);
    if (minutes === null) return;
    const body: IssueUpdate = {
      title: v.title.trim(),
      description: v.description.trim() ? v.description : undefined,
      type: v.type,
      priority: v.priority,
      assignee_id: v.assignee || undefined,
      due_date: v.due || undefined,
      estimate_minutes: minutes || undefined,
      labels: v.labels.split(",").map((l) => l.trim()).filter(Boolean),
    };
    // Failures show through the mutations' own error state.
    try {
      if (!issue) {
        await create.mutateAsync({ ...body, column_id: v.column || undefined });
        navigate(`/projects/${projectId}`);
        return;
      }
      await update.mutateAsync({ id: issue.id, body });
      if (v.column !== issue.column_id) await move.mutateAsync({ id: issue.id, columnId: v.column });
    } catch {
      /* shown below */
    }
  };

  const failed = create.error ?? update.error ?? move.error ?? remove.error;
  const errs = fieldErrors(t, failed);
  // Whoever has the issue stays listed after leaving the project.
  const people = board.members.map((m) => ({ value: m.employee_id, label: m.employee_name }));
  if (issue?.assignee_id && !people.some((p) => p.value === issue.assignee_id)) people.push({ value: issue.assignee_id, label: issue.assignee_name ?? issue.assignee_id });

  return (
    <form className="issue" noValidate onSubmit={(e) => void save(e)}>
      <h1 id="issue-title" className="issue__heading">
        {issue ? (
          <>
            <span className="issue-key">{issue.key}</span> {issue.title}
          </>
        ) : (
          t("planner.newIssue")
        )}
      </h1>
      <fieldset className="issue__grid" disabled={readOnly}>
        <legend className="hx-visually-hidden">{t("projects.details")}</legend>
        <div className="issue__main">
          <TextField label={t("planner.issueTitle")} value={v.title} maxLength={300} onChange={(e) => set({ title: e.target.value })} error={errs.title} />
          <TextAreaField label={t("projects.description")} rows={10} value={v.description} maxLength={20000} onChange={(e) => set({ description: e.target.value })} error={errs.description} />
        </div>
        <div className="issue__side panel">
          <SelectField label={t("planner.column")} value={v.column} onChange={(e) => set({ column: e.target.value })} options={board.columns.map((c) => ({ value: c.id, label: c.name }))} error={errs.column_id} />
          <SelectField label={t("planner.assignee")} value={v.assignee} onChange={(e) => set({ assignee: e.target.value })} options={[{ value: "", label: t("planner.unassigned") }, ...people]} error={errs.assignee_id} />
          <SelectField label={t("planner.typeLabel")} value={v.type} onChange={(e) => set({ type: e.target.value as Issue["type"] })} options={TYPES.map((x) => ({ value: x, label: t(`planner.type.${x}`) }))} />
          <SelectField label={t("planner.priorityLabel")} value={v.priority} onChange={(e) => set({ priority: e.target.value as Issue["priority"] })} options={PRIORITIES.map((x) => ({ value: x, label: t(`planner.priority.${x}`) }))} />
          <TextField label={t("planner.dueDate")} type="date" value={v.due} onChange={(e) => set({ due: e.target.value })} error={errs.due_date} />
          <TextField label={t("planner.estimate")} hint={t("planner.estimateHint")} value={v.estimate} onChange={(e) => set({ estimate: e.target.value })} error={badEstimate ? t("planner.badEstimate") : errs.estimate_minutes} />
          <TextField label={t("planner.labels")} hint={t("planner.labelsHint")} value={v.labels} onChange={(e) => set({ labels: e.target.value })} error={errs.labels} />
          {issue && (
            <p className="muted issue__facts">
              {issue.reporter_name ? t("planner.reportedBy", { name: issue.reporter_name, date: formatDateTime(issue.created_at) }) : t("planner.reportedOn", { date: formatDateTime(issue.created_at) })}
            </p>
          )}
        </div>
        <div className="issue__actions">
          {failed && !Object.keys(errs).length && <Alert tone="error">{problemMessage(t, failed)}</Alert>}
          {update.isSuccess && !move.isPending && !move.isError && <Alert tone="success">{t("common.saved")}</Alert>}
          {!readOnly && (
            <div className="form__actions">
              <Button type="submit" busy={create.isPending || update.isPending || move.isPending} disabled={!v.title.trim()}>
                {issue ? t("common.save") : t("planner.createIssue")}
              </Button>
              {issue?.can_delete &&
                (confirming ? (
                  <>
                    <Button type="button" variant="danger" busy={remove.isPending} onClick={() => remove.mutate(issue.id, { onSuccess: () => navigate(`/projects/${projectId}`) })}>
                      {t("planner.confirmDelete", { key: issue.key })}
                    </Button>
                    <Button type="button" variant="ghost" onClick={() => setConfirming(false)}>
                      {t("common.cancel")}
                    </Button>
                  </>
                ) : (
                  <Button type="button" variant="danger" onClick={() => setConfirming(true)}>
                    {t("planner.delete")}
                  </Button>
                ))}
            </div>
          )}
        </div>
      </fieldset>
    </form>
  );
}
