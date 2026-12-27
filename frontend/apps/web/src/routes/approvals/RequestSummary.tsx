import type { Schemas } from "@ringi/api-client";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { downloadWithAuth } from "../../api/download";
import { formatDate } from "../../i18n/format";
import { formatDays, formatSpan } from "../leave/format";
import { formatHours } from "../timesheets/format";
import { requestTypeLabel } from "./labels";

/**
 * One-line description of any approval from its masked summary. Each request
 * type defines its own summary keys; unknown types fall back to their label.
 */
export function RequestSummary({ type, summary }: { type: string; summary: Record<string, string> }) {
  const { t } = useTranslation();
  if (type === "profile_change") {
    if (summary.kind === "legal_name") return <>{t("changes.summaryLegal", { name: summary.legal_name })}</>;
    if (summary.kind === "bank_account") return <>{t("changes.summaryBank", { bank: summary.bank_name, last4: summary.account_number_last4 })}</>;
    if (summary.kind === "government_id")
      return <>{t("changes.summaryId", { type: t(`sensitive.idType.${summary.id_type as Schemas["GovernmentIdType"]}`), last4: summary.last4 })}</>;
  }
  if (type === "attendance_regularization" && summary.date) {
    const times = [
      summary.check_in && t("attendance.inAt", { time: summary.check_in }),
      summary.check_out && t("attendance.outAtShort", { time: summary.check_out }) + (summary.check_out_next_day === "true" ? ` ${t("attendance.nextDay")}` : ""),
    ]
      .filter(Boolean)
      .join(", ");
    return (
      <>
        {t("attendance.summary", { date: formatDate(summary.date), times })}
        {summary.reason && <q className="request__reason">{summary.reason}</q>}
      </>
    );
  }
  if (type === "timesheet" && summary.week_start) {
    return (
      <>
        {t("timesheets.summary", {
          start: formatDate(summary.week_start),
          logged: formatHours(Number(summary.logged_minutes ?? 0)),
          billable: formatHours(Number(summary.billable_minutes ?? 0)),
        })}
        {summary.projects && <span className="request__meta">{t("timesheets.summaryProjects", { projects: summary.projects })}</span>}
        {Number(summary.warnings) > 0 && <span className="request__meta ts-week__flag">{t("timesheets.warningCount", { count: Number(summary.warnings) })}</span>}
        {summary.timesheet_id && (
          <Link className="request__file" to={`/timesheets/${summary.timesheet_id}`}>
            {t("timesheets.open")}
          </Link>
        )}
      </>
    );
  }
  if (type === "leave" && summary.start_date && summary.end_date) {
    const span = formatSpan(t, {
      start_date: summary.start_date,
      end_date: summary.end_date,
      start_half: summary.start_half === "true",
      end_half: summary.end_half === "true",
    });
    return (
      <>
        {t("leave.summary", { type: summary.leave_type, span, days: formatDays(t, Number(summary.days)) })}
        {summary.reason && <q className="request__reason">{summary.reason}</q>}
        {summary.has_attachment === "true" && summary.leave_request_id && (
          <a className="request__file" href={`/api/v1/leave-requests/${summary.leave_request_id}/attachment`} onClick={downloadWithAuth}>
            {t("leave.viewAttachment")}
          </a>
        )}
      </>
    );
  }
  return <>{requestTypeLabel(t, type)}</>;
}
