import { Alert, Button, SelectField, TextField } from "@ringi/ui";
import { useEffect, useRef, useState, type DragEvent, type FormEvent, type KeyboardEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link, useParams } from "react-router";

import { problemMessage } from "../../api/errors";
import { initials } from "../../layout/initials";
import { DueDate, Labels, PriorityTag } from "./IssueBits";
import { ProjectHead } from "./ProjectHead";
import { useBoard, useIssueActions, useMoveIssue, type Board, type Column, type Issue } from "./usePlanner";

const UNASSIGNED = "none";

/** A project's issues in columns, moved by dragging or with the keyboard. */
export function BoardPage() {
  const { t } = useTranslation();
  const { id = "" } = useParams();
  const q = useBoard(id);
  return (
    <section aria-labelledby="project-title">
      {q.isPending && <p role="status">{t("app.loading")}</p>}
      {q.isError && <Alert tone="error">{problemMessage(t, q.error)}</Alert>}
      {q.data && (
        <>
          <ProjectHead board={q.data} />
          <BoardView board={q.data} />
        </>
      )}
    </section>
  );
}

interface Drop {
  columnId: string;
  beforeId?: string;
}

function BoardView({ board }: { board: Board }) {
  const { t } = useTranslation();
  const [assignee, setAssignee] = useState("");
  const [dragging, setDragging] = useState<string | null>(null);
  const [drop, setDrop] = useState<Drop | null>(null);
  const [said, setSaid] = useState("");
  const refocus = useRef<string | null>(null);
  const move = useMoveIssue(board.project.id);
  const readOnly = board.project.archived;

  // A card that changes column is drawn anew, so give it the focus back.
  useEffect(() => {
    if (!refocus.current) return;
    document.getElementById(`issue-${refocus.current}`)?.focus();
    refocus.current = null;
  }, [board]);

  const shown = board.issues.filter((i) => !assignee || (assignee === UNASSIGNED ? !i.assignee_id : i.assignee_id === assignee));
  const inColumn = (c: Column) => shown.filter((i) => i.column_id === c.id);

  const place = (issue: Issue, to: Drop) => {
    const column = board.columns.find((c) => c.id === to.columnId);
    if (!column || to.beforeId === issue.id) return;
    move.mutate({ id: issue.id, ...to });
    const list = inColumn(column).filter((i) => i.id !== issue.id);
    const at = to.beforeId ? list.findIndex((i) => i.id === to.beforeId) : list.length;
    setSaid(t("planner.moved", { key: issue.key, column: column.name, position: at + 1, total: list.length + 1 }));
  };

  const onKey = (e: KeyboardEvent, issue: Issue) => {
    if (!e.shiftKey || readOnly || !e.key.startsWith("Arrow")) return;
    const c = board.columns.findIndex((x) => x.id === issue.column_id);
    const column = board.columns[c];
    if (!column) return;
    e.preventDefault();
    const list = inColumn(column);
    const i = list.findIndex((x) => x.id === issue.id);
    let to: Drop | undefined;
    if (e.key === "ArrowUp" && i > 0) to = { columnId: column.id, beforeId: list[i - 1]?.id };
    if (e.key === "ArrowDown" && i < list.length - 1) to = { columnId: column.id, beforeId: list[i + 2]?.id };
    const next = board.columns[e.key === "ArrowLeft" ? c - 1 : c + 1];
    if ((e.key === "ArrowLeft" || e.key === "ArrowRight") && next) to = { columnId: next.id };
    if (!to) return;
    refocus.current = issue.id;
    place(issue, to);
  };

  const onDrop = (e: DragEvent) => {
    e.preventDefault();
    const issue = board.issues.find((i) => i.id === dragging);
    if (issue && drop) place(issue, drop);
    setDragging(null);
    setDrop(null);
  };

  return (
    <>
      <div className="board-bar">
        <SelectField
          label={t("planner.assignee")}
          value={assignee}
          onChange={(e) => setAssignee(e.target.value)}
          options={[
            { value: "", label: t("planner.everyone") },
            { value: UNASSIGNED, label: t("planner.unassigned") },
            ...board.members.map((m) => ({ value: m.employee_id, label: m.employee_name })),
          ]}
        />
        {!readOnly && <p className="muted board-bar__hint">{t("planner.moveHint")}</p>}
      </div>
      {move.isError && <Alert tone="error">{problemMessage(t, move.error)}</Alert>}
      <p className="hx-visually-hidden" aria-live="polite">
        {said}
      </p>
      <div className="board" role="group" aria-label={t("planner.board")}>
        {board.columns.map((c) => {
          const list = inColumn(c);
          const over = drop?.columnId === c.id;
          return (
            <section
              key={c.id}
              className={over ? "board-col is-over" : "board-col"}
              aria-labelledby={`col-${c.id}`}
              onDragOver={(e) => {
                if (!dragging) return;
                e.preventDefault();
                // Cards set their own place; the space below them means the end.
                if (!(e.target as Element).closest(".issue-card") && (!over || drop.beforeId)) setDrop({ columnId: c.id });
              }}
              onDrop={onDrop}
            >
              <h2 id={`col-${c.id}`} className="board-col__head">
                {c.name} <span className="board-col__count">{list.length}</span>
              </h2>
              <ul className="board-col__list">
                {list.map((issue, i) => (
                  <li
                    key={issue.id}
                    className={["issue-card", dragging === issue.id && "is-dragging", over && drop.beforeId === issue.id && "is-before"].filter(Boolean).join(" ")}
                    draggable={!readOnly}
                    onDragStart={(e) => {
                      e.dataTransfer.effectAllowed = "move";
                      e.dataTransfer.setData("text/plain", issue.key);
                      setDragging(issue.id);
                    }}
                    onDragEnd={() => {
                      setDragging(null);
                      setDrop(null);
                    }}
                    onDragOver={(e) => {
                      if (!dragging) return;
                      const box = e.currentTarget.getBoundingClientRect();
                      const beforeId = e.clientY < box.top + box.height / 2 ? issue.id : list[i + 1]?.id;
                      if (!over || drop.beforeId !== beforeId) setDrop({ columnId: c.id, beforeId });
                    }}
                  >
                    <Card issue={issue} onKey={onKey} />
                  </li>
                ))}
              </ul>
              {c.category === "done" && <p className="board-col__note">{t("planner.doneNote")}</p>}
              {!readOnly && c.category !== "done" && <QuickAdd projectId={board.project.id} column={c} />}
            </section>
          );
        })}
      </div>
    </>
  );
}

function Card({ issue, onKey }: { issue: Issue; onKey: (e: KeyboardEvent, i: Issue) => void }) {
  const { t } = useTranslation();
  return (
    <>
      <div className="issue-card__top">
        <span className="issue-key">{issue.key}</span>
        {issue.type !== "task" && <span className="issue-type">{t(`planner.type.${issue.type}`)}</span>}
        <PriorityTag priority={issue.priority} />
      </div>
      <Link
        id={`issue-${issue.id}`}
        to={`/projects/${issue.project_id}/issues/${issue.id}`}
        className="issue-card__title"
        draggable={false}
        aria-keyshortcuts="Shift+ArrowUp Shift+ArrowDown Shift+ArrowLeft Shift+ArrowRight"
        onKeyDown={(e) => onKey(e, issue)}
      >
        {issue.title}
      </Link>
      {(issue.labels.length > 0 || issue.due_date || issue.assignee_name) && (
        <div className="issue-card__foot">
          <Labels labels={issue.labels} />
          <DueDate issue={issue} />
          {issue.assignee_name && (
            <span className="avatar issue-avatar" title={issue.assignee_name}>
              <span aria-hidden="true">{initials(issue.assignee_name)}</span>
              <span className="hx-visually-hidden">{t("planner.assignedTo", { name: issue.assignee_name })}</span>
            </span>
          )}
        </div>
      )}
    </>
  );
}

function QuickAdd({ projectId, column }: { projectId: string; column: Column }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [title, setTitle] = useState("");
  const { create } = useIssueActions(projectId);
  if (!open)
    return (
      <Button variant="ghost" className="board-col__add" onClick={() => setOpen(true)} aria-label={t("planner.addTo", { column: column.name })}>
        {t("planner.add")}
      </Button>
    );
  return (
    <form
      className="quick-add"
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        if (title.trim()) create.mutate({ title: title.trim(), type: "task", priority: "medium", column_id: column.id }, { onSuccess: () => setTitle("") });
      }}
      onKeyDown={(e) => e.key === "Escape" && setOpen(false)}
    >
      <TextField label={t("planner.issueTitle")} value={title} maxLength={300} autoFocus onChange={(e) => setTitle(e.target.value)} />
      {create.isError && <Alert tone="error">{problemMessage(t, create.error)}</Alert>}
      <div className="quick-add__actions">
        <Button type="submit" busy={create.isPending} disabled={!title.trim()}>
          {t("common.add")}
        </Button>
        <Button type="button" variant="ghost" onClick={() => setOpen(false)}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}
