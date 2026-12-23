import type { Schemas } from "@ringi/api-client";
import { Alert, Tag } from "@ringi/ui";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { useParams } from "react-router";

import { api } from "../../api/client";
import { problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { formatDateTime } from "../../i18n/format";
import { requestTypeLabel } from "./labels";
import { RequestSummary } from "./RequestSummary";
import { StepLabel } from "./StepLabel";
import { Hanko } from "../../layout/Hanko";

const approvalTone = { pending: "warning", approved: "positive", rejected: "negative", cancelled: "neutral" } as const;
const taskTone = { pending: "warning", approved: "positive", rejected: "negative", delegated: "neutral", escalated: "neutral", closed: "neutral" } as const;

/** One approval: what was asked, its steps, and every decision so far. */
export function ApprovalPage() {
  const { t } = useTranslation();
  const { id = "" } = useParams();
  const q = useQuery({ queryKey: ["approval", id], queryFn: () => unwrap(api.GET("/approvals/{id}", { params: { path: { id } } })) });
  if (q.isPending) return <p role="status">{t("app.loading")}</p>;
  if (q.isError) return <Alert tone="error">{problemMessage(t, q.error)}</Alert>;
  const a = q.data;
  return (
    <section aria-labelledby="approval-title">
      <h1 id="approval-title" className="page-title">
        {t("approvals.detailTitle", { type: requestTypeLabel(t, a.request_type), name: a.employee_name })}
      </h1>
      <p className="lede">
        <RequestSummary type={a.request_type} summary={a.summary} />
      </p>
      <p>
        <Tag tone={approvalTone[a.status]}>{t(`approvals.status.${a.status}`)}</Tag>
      </p>
      <ol className="timeline">
        <li className="timeline__step timeline__step--approved">
          <span className="timeline__marker">
            <Hanko name={a.employee_name} />
          </span>
          <p className="timeline__label">{t("approvals.requestedBy", { name: a.employee_name })}</p>
          <p className="muted timeline__when">{formatDateTime(a.created_at)}</p>
        </li>
        {a.steps.map((step, i) => {
          const n = i + 1;
          const tasks = a.tasks.filter((task) => task.step === n);
          const approvedBy = tasks.find((task) => task.status === "approved");
          const rejected = tasks.some((task) => task.status === "rejected");
          const state = approvedBy
            ? "approved"
            : rejected
              ? "rejected"
              : a.status === "pending" && n === a.current_step
                ? "current"
                : a.status === "pending"
                  ? "later"
                  : "skipped";
          return (
            <li key={n} className={`timeline__step timeline__step--${state}`}>
              <span className="timeline__marker">
                {approvedBy ? <Hanko name={approvedBy.assignee_name} /> : state === "rejected" ? <RejectedMark /> : null}
              </span>
              <p className="timeline__label">
                <StepLabel step={step} />
              </p>
              {tasks.length > 0 && (
                <ul className="timeline__tasks">
                  {tasks.map((task) => (
                    <TaskLine key={task.id} task={task} />
                  ))}
                </ul>
              )}
            </li>
          );
        })}
      </ol>
    </section>
  );
}

function TaskLine({ task }: { task: Schemas["ApprovalTask"] }) {
  const { t } = useTranslation();
  return (
    <li>
      <span className="timeline__who">{task.assignee_name}</span> <Tag tone={taskTone[task.status]}>{t(`approvals.taskStatus.${task.status}`)}</Tag>
      {task.decided_at && <span className="muted"> {formatDateTime(task.decided_at)}</span>}
      {task.comment && <q className="timeline__comment">{task.comment}</q>}
    </li>
  );
}

function RejectedMark() {
  return (
    <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" aria-hidden="true">
      <path d="M6 6l12 12M18 6L6 18" />
    </svg>
  );
}
