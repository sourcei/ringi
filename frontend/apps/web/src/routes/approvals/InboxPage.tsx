import type { Schemas } from "@ringi/api-client";
import { Alert, Button, SelectField, Tag, TextAreaField, TextField } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../../api/client";
import { problemMessage } from "../../api/errors";
import { idempotencyKey, unwrap } from "../../api/query";
import { formatDateTime } from "../../i18n/format";
import { useAuth } from "../../auth/AuthProvider";
import { Hanko } from "../../layout/Hanko";
import { requestTypeInline, requestTypeLabel } from "./labels";
import { RequestSummary } from "./RequestSummary";

export function InboxPage() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const inbox = useQuery({ queryKey: ["inbox"], queryFn: () => unwrap(api.GET("/inbox")) });
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [outcome, setOutcome] = useState<Schemas["BulkApproveResult"] | null>(null);
  const items = inbox.data?.items ?? [];
  // Forget selections for tasks that are gone (decided elsewhere).
  const live = new Set(items.map((i) => i.id));
  const chosen = [...selected].filter((id) => live.has(id));
  const bulk = useMutation({
    mutationFn: (ids: string[]) =>
      unwrap(api.POST("/approval-tasks/bulk-approve", { params: { header: { "Idempotency-Key": idempotencyKey() } }, body: { task_ids: ids } })),
    onSuccess: (data) => {
      setOutcome(data);
      setSelected(new Set());
      void qc.invalidateQueries({ queryKey: ["inbox"] });
      void qc.invalidateQueries({ queryKey: ["notifications"] });
    },
  });
  const toggle = (id: string, on: boolean) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  const allOn = items.length > 0 && chosen.length === items.length;
  const approved = outcome?.results.filter((r) => r.ok).length ?? 0;
  const failed = outcome?.results.filter((r) => !r.ok).length ?? 0;
  return (
    <section aria-labelledby="inbox-title">
      <h1 id="inbox-title" className="page-title">
        {t("approvals.inboxTitle")}
      </h1>
      <p className="lede">{t("approvals.inboxLede")}</p>
      {inbox.isPending && <p role="status">{t("app.loading")}</p>}
      {inbox.isError && <Alert tone="error">{problemMessage(t, inbox.error)}</Alert>}
      {outcome && (
        <Alert tone={failed > 0 ? "error" : "success"}>
          {approved > 0 && t("approvals.bulkApproved", { count: approved })} {failed > 0 && t("approvals.bulkFailed", { count: failed })}
        </Alert>
      )}
      {items.length === 0 && inbox.isSuccess && <p className="empty">{t("approvals.inboxEmpty")}</p>}
      {items.length > 1 && (
        <div className="bulk-bar" role="group" aria-label={t("approvals.bulkLabel")}>
          <label className="bulk-bar__all">
            <input
              type="checkbox"
              className="hx-check__box"
              checked={allOn}
              onChange={(e) => setSelected(e.target.checked ? new Set(items.map((i) => i.id)) : new Set())}
            />
            {t("approvals.selectAll")}
          </label>
          <Button busy={bulk.isPending} disabled={chosen.length === 0} onClick={() => bulk.mutate(chosen)}>
            {chosen.length > 0 ? t("approvals.approveSelected", { count: chosen.length }) : t("approvals.approveSelectedNone")}
          </Button>
        </div>
      )}
      {bulk.isError && <Alert tone="error">{problemMessage(t, bulk.error)}</Alert>}
      <ul className="request-list">
        {items.map((task) => (
          <InboxItem
            key={task.id}
            task={task}
            selectable={items.length > 1}
            selected={selected.has(task.id)}
            onSelect={(on) => toggle(task.id, on)}
          />
        ))}
      </ul>
    </section>
  );
}

type Mode = "idle" | "reject" | "delegate";

interface ItemProps {
  task: Schemas["InboxTask"];
  selectable: boolean;
  selected: boolean;
  onSelect: (on: boolean) => void;
}

function InboxItem({ task, selectable, selected, onSelect }: ItemProps) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [mode, setMode] = useState<Mode>("idle");
  const [comment, setComment] = useState("");
  const [delegate, setDelegate] = useState("");
  const done = () => {
    void qc.invalidateQueries({ queryKey: ["inbox"] });
    void qc.invalidateQueries({ queryKey: ["notifications"] });
  };
  const headers = () => ({ "Idempotency-Key": idempotencyKey() });
  const path = { params: { path: { id: task.id } } };
  const { session } = useAuth();
  // After approving, the card shows the approver's seal for a moment before
  // it leaves the inbox, so the decision is visibly recorded.
  const [stamped, setStamped] = useState(false);
  useEffect(() => {
    if (!stamped) return;
    const reduced = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    const id = window.setTimeout(done, reduced ? 600 : 1100);
    return () => window.clearTimeout(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [stamped]);
  const approve = useMutation({
    mutationFn: () => unwrap(api.POST("/approval-tasks/{id}/approve", { ...path, params: { ...path.params, header: headers() }, body: {} })),
    onSuccess: () => setStamped(true),
  });
  const reject = useMutation({
    mutationFn: () => unwrap(api.POST("/approval-tasks/{id}/reject", { ...path, params: { ...path.params, header: headers() }, body: { comment } })),
    onSuccess: done,
  });
  const hand = useMutation({
    mutationFn: () =>
      unwrap(api.POST("/approval-tasks/{id}/delegate", { ...path, params: { ...path.params, header: headers() }, body: { employee_id: delegate } })),
    onSuccess: done,
  });
  const error = approve.error ?? reject.error ?? hand.error;
  return (
    <li className={["request", selected ? "is-selected" : "", stamped ? "is-stamped" : ""].filter(Boolean).join(" ")}>
      {stamped && (
        <div className="request__stamp" role="status">
          <Hanko name={session?.user.full_name ?? ""} size="lg" stamp />
          <span className="request__stamp-label">{t("approvals.approvedStamp")}</span>
        </div>
      )}
      <div className="request__head">
        {selectable && (
          <input
            type="checkbox"
            className="hx-check__box request__pick"
            aria-label={t("approvals.selectTask", { name: task.employee_name, type: requestTypeInline(t, task.request_type) })}
            checked={selected}
            onChange={(e) => onSelect(e.target.checked)}
          />
        )}
        <Link to={`/approvals/${task.approval_id}`} className="request__who">
          {task.employee_name}
        </Link>
        <span className="request__type">{requestTypeLabel(t, task.request_type)}</span>
        {task.origin !== "assigned" && <Tag tone="neutral">{t(`approvals.origin.${task.origin}`)}</Tag>}
      </div>
      <p className="request__what">
        <RequestSummary type={task.request_type} summary={task.summary} />
      </p>
      <p className="muted">
        {task.total_steps > 1 && <>{t("approvals.stepOf", { step: task.step, total: task.total_steps })} </>}
        {t("changes.submittedAt", { when: formatDateTime(task.created_at) })}
        {task.due_at && <> {t("approvals.dueBy", { when: formatDateTime(task.due_at) })}</>}
      </p>
      {error && <Alert tone="error">{problemMessage(t, error)}</Alert>}
      {mode === "reject" && (
        <form
          className="request__decide"
          onSubmit={(e) => {
            e.preventDefault();
            reject.mutate();
          }}
        >
          <TextAreaField label={t("approvals.reason")} value={comment} onChange={(e) => setComment(e.target.value)} required rows={2} />
          <div className="form__actions">
            <Button type="submit" variant="danger" busy={reject.isPending} disabled={comment.trim() === ""}>
              {t("approvals.confirmReject")}
            </Button>
            <Button variant="ghost" type="button" onClick={() => setMode("idle")}>
              {t("common.cancel")}
            </Button>
          </div>
        </form>
      )}
      {mode === "delegate" && (
        <form
          className="request__decide"
          onSubmit={(e) => {
            e.preventDefault();
            hand.mutate();
          }}
        >
          <DelegatePicker value={delegate} onChange={setDelegate} exclude={task.employee_id} />
          <div className="form__actions">
            <Button type="submit" busy={hand.isPending} disabled={delegate === ""}>
              {t("approvals.confirmDelegate")}
            </Button>
            <Button variant="ghost" type="button" onClick={() => setMode("idle")}>
              {t("common.cancel")}
            </Button>
          </div>
        </form>
      )}
      {mode === "idle" && !stamped && (
        <div className="form__actions">
          <Button busy={approve.isPending} onClick={() => approve.mutate()}>
            {t("approvals.approve")}
          </Button>
          <Button variant="danger" onClick={() => setMode("reject")}>
            {t("approvals.reject")}
          </Button>
          <Button variant="ghost" onClick={() => setMode("delegate")}>
            {t("approvals.delegate")}
          </Button>
        </div>
      )}
    </li>
  );
}

/** Search for a colleague to hand a task to. */
function DelegatePicker({ value, onChange, exclude }: { value: string; onChange: (id: string) => void; exclude: string }) {
  const { t } = useTranslation();
  const [q, setQ] = useState("");
  const found = useQuery({
    queryKey: ["employees", "delegate", q],
    queryFn: () => unwrap(api.GET("/employees", { params: { query: { q: q || undefined, status: "active", limit: 20 } } })),
  });
  const options = (found.data?.items ?? []).filter((e) => e.id !== exclude && e.account !== undefined);
  return (
    <div className="delegate">
      <TextField label={t("approvals.findPerson")} value={q} onChange={(e) => setQ(e.target.value)} />
      <SelectField
        label={t("approvals.delegateTo")}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        options={[{ value: "", label: t("approvals.choosePerson") }, ...options.map((e) => ({ value: e.id, label: e.full_name }))]}
      />
    </div>
  );
}
