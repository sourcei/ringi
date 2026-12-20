import type { Schemas } from "@ringi/api-client";
import { Alert, SelectField, Tag } from "@ringi/ui";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../../api/client";
import { problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { formatDateTime } from "../../i18n/format";
import { ChangeSummary } from "../me/ProfilePage";

type Status = Schemas["ProfileChangeRequest"]["status"];
const tone = { pending: "warning", approved: "positive", rejected: "negative", cancelled: "neutral" } as const;

/** Every profile change request, for HR's oversight. Decisions happen in the inbox. */
export function ChangeRequestsPage() {
  const { t } = useTranslation();
  const [status, setStatus] = useState<Status>("pending");
  const list = useQuery({
    queryKey: ["profile-changes", status],
    queryFn: () => unwrap(api.GET("/profile-change-requests", { params: { query: { status } } })),
  });
  return (
    <section aria-labelledby="req-title">
      <p className="breadcrumb">
        <Link to="/admin">{t("admin.title")}</Link>
      </p>
      <h1 id="req-title" className="page-title">
        {t("nav.requests")}
      </h1>
      <p className="lede">
        {t("changes.lede")} <Link to="/inbox">{t("changes.decideInInbox")}</Link>
      </p>
      <SelectField
        label={t("employee.statusLabel")}
        value={status}
        onChange={(e) => setStatus(e.target.value as Status)}
        options={(["pending", "approved", "rejected", "cancelled"] as const).map((s) => ({ value: s, label: t(`changes.status.${s}`) }))}
        className="filter-narrow"
      />
      {list.isError && <Alert tone="error">{problemMessage(t, list.error)}</Alert>}
      {list.data?.items.length === 0 && <p className="empty">{t("changes.empty")}</p>}
      <ul className="request-list">
        {list.data?.items.map((r) => (
          <li key={r.id} className="request">
            <div className="request__head">
              <Link to={`/people/${r.employee_id}`} className="request__who">
                {r.employee_name}
              </Link>
              <Tag tone={tone[r.status]}>{t(`changes.status.${r.status}`)}</Tag>
            </div>
            <p className="request__what">
              <ChangeSummary request={r} />
            </p>
            <p className="muted">
              {t("changes.submittedAt", { when: formatDateTime(r.created_at) })}{" "}
              {r.approval_id && <Link to={`/approvals/${r.approval_id}`}>{t("approvals.viewProgress")}</Link>}
            </p>
            {r.decision_note && <q>{r.decision_note}</q>}
          </li>
        ))}
      </ul>
    </section>
  );
}
