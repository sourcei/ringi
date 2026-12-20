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
        <Tag tone={approvalTone[a.status]}>{t(`approvals.status.${a.status}`)}</Tag>{" "}
        <span className="muted">{t("changes.submittedAt", { when: formatDateTime(a.created_at) })}</span>
      </p>
      <ol className="timeline">
        {a.steps.map((step, i) => {
          const n = i + 1;
          const tasks = a.tasks.filter((task) => task.step === n);
          const state = a.status !== "pending" ? "done" : n < a.current_step ? "done" : n === a.current_step ? "current" : "later";
          return (
            <li key={n} className={`timeline__step timeline__step--${state}`}>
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
