import { Tag } from "@ringi/ui";
import { useTranslation } from "react-i18next";

import { formatDate } from "../../i18n/format";
import { todayISO } from "../leave/format";
import type { Issue } from "./usePlanner";

/** High and urgent stand out; the rest would only add noise. */
export function PriorityTag({ priority }: { priority: Issue["priority"] }) {
  const { t } = useTranslation();
  if (priority !== "high" && priority !== "urgent") return null;
  return <Tag tone={priority === "urgent" ? "negative" : "warning"}>{t(`planner.priority.${priority}`)}</Tag>;
}

export function DueDate({ issue }: { issue: Issue }) {
  const { t } = useTranslation();
  if (!issue.due_date) return null;
  const late = !issue.closed_at && issue.due_date < todayISO();
  return (
    <span className={late ? "issue-due is-late" : "issue-due"}>{t(late ? "planner.overdue" : "planner.due", { date: formatDate(issue.due_date) })}</span>
  );
}

export function Labels({ labels }: { labels: string[] }) {
  return (
    <>
      {labels.map((l) => (
        <span key={l} className="issue-label">
          {l}
        </span>
      ))}
    </>
  );
}
