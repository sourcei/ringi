import type { Schemas } from "@ringi/api-client";
import { Alert, Button, CheckboxField, SelectField, Tag, TextAreaField, TextField } from "@ringi/ui";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { idempotencyKey, unwrap } from "../../api/query";
import { formatDayShort, formatDays, formatSpan, todayISO } from "./format";
import { LeaveTabs } from "./LeaveTabs";
import { leaveTone } from "./tones";



export function LeavePage() {
  const { t } = useTranslation();
  return (
    <section aria-labelledby="leave-title">
      <h1 id="leave-title" className="page-title">
        {t("leave.title")}
      </h1>
      <LeaveTabs />
      <Balances />
      <ApplyForm />
      <MyRequests />
    </section>
  );
}

function Balances() {
  const { t } = useTranslation();
  const q = useQuery({ queryKey: ["leave", "balances"], queryFn: () => unwrap(api.GET("/me/leave-balances")) });
  if (q.isError) return <Alert tone="error">{problemMessage(t, q.error)}</Alert>;
  const items = q.data?.items.filter((b) => b.tracks_balance) ?? [];
  return (
    <section aria-labelledby="bal-title" className="panel">
      <h2 id="bal-title" className="section-title">
        {t("leave.balancesTitle")}
      </h2>
      {q.isSuccess && items.length === 0 && <p className="empty">{t("leave.noBalances")}</p>}
      <dl className="balances">
        {items.map((b) => (
          <div key={b.leave_type_id} className="balance">
            <dt>{b.leave_type_name}</dt>
            <dd className="balance__available">{formatDays(t, b.available)}</dd>
            <dd className="muted balance__detail">
              {t("leave.balanceDetail", { accrued: formatDays(t, b.accrued_this_year), taken: formatDays(t, b.taken_this_year) })}
              {b.pending > 0 && <> {t("leave.pendingDetail", { pending: formatDays(t, b.pending) })}</>}
            </dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

type Form = { leave_type_id: string; start_date: string; end_date: string; start_half: boolean; end_half: boolean; reason: string };

function ApplyForm() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const types = useQuery({ queryKey: ["leave-types"], queryFn: () => unwrap(api.GET("/leave-types")) });
  const today = todayISO();
  const [f, setF] = useState<Form>({ leave_type_id: "", start_date: today, end_date: today, start_half: false, end_half: false, reason: "" });
  const [file, setFile] = useState<Schemas["StoredFile"] | null>(null);
  const [sent, setSent] = useState(false);
  const type = types.data?.items.find((x) => x.id === f.leave_type_id);
  const oneDay = f.start_date === f.end_date;
  const body = {
    leave_type_id: f.leave_type_id,
    start_date: f.start_date,
    end_date: f.end_date,
    start_half: f.start_half,
    end_half: oneDay ? false : f.end_half,
  };
  const ready = f.leave_type_id !== "" && f.start_date !== "" && f.end_date !== "" && f.end_date >= f.start_date;
  const quote = useQuery({
    queryKey: ["leave", "quote", body],
    queryFn: () => unwrap(api.POST("/leave-requests/quote", { body })),
    enabled: ready,
    placeholderData: keepPreviousData,
    retry: false,
  });
  const upload = useMutation({
    mutationFn: async (picked: File) => {
      const form = new FormData();
      form.append("purpose", "leave_attachment");
      form.append("file", picked);
      return unwrap(api.POST("/files", { body: form as never, bodySerializer: (b: unknown) => b as FormData }));
    },
    onSuccess: setFile,
  });
  const apply = useMutation({
    mutationFn: () =>
      unwrap(
        api.POST("/leave-requests", {
          params: { header: { "Idempotency-Key": idempotencyKey() } },
          body: { ...body, reason: f.reason.trim() || undefined, attachment_id: file?.id },
        }),
      ),
    onSuccess: () => {
      setSent(true);
      setFile(null);
      setF((v) => ({ ...v, reason: "", start_half: false, end_half: false }));
      void qc.invalidateQueries({ queryKey: ["leave"] });
    },
  });
  const set = (patch: Partial<Form>) => {
    setSent(false);
    // A previous submit's error is about the old values; clear it when they change.
    if (apply.isError) apply.reset();
    setF((v) => {
      const next = { ...v, ...patch };
      if (patch.start_date && next.end_date < patch.start_date) next.end_date = patch.start_date;
      return next;
    });
  };
  const errs = fieldErrors(t, apply.error);
  const q = quote.data;
  return (
    <section aria-labelledby="apply-title" className="panel">
      <h2 id="apply-title" className="section-title">
        {t("leave.applyTitle")}
      </h2>
      <form
        noValidate
        className="form form--narrow"
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          apply.mutate();
        }}
      >
        <SelectField
          label={t("leave.type")}
          value={f.leave_type_id}
          onChange={(e) => set({ leave_type_id: e.target.value })}
          options={[{ value: "", label: t("approvals.choosePerson") }, ...(types.data?.items ?? []).map((x) => ({ value: x.id, label: x.name }))]}
          error={errs.leave_type_id}
        />
        <div className="form__grid">
          <TextField label={t("leave.from")} type="date" value={f.start_date} onChange={(e) => set({ start_date: e.target.value })} error={errs.start_date} />
          <TextField label={t("leave.to")} type="date" min={f.start_date} value={f.end_date} onChange={(e) => set({ end_date: e.target.value })} error={errs.end_date} />
        </div>
        {type?.allow_half_day !== false && (
          <div className="half-days">
            <CheckboxField label={oneDay ? t("leave.afternoonOnly") : t("leave.startAfternoon")} checked={f.start_half} onChange={(e) => set({ start_half: e.target.checked, end_half: false })} />
            {!oneDay && <CheckboxField label={t("leave.endMorning")} checked={f.end_half} onChange={(e) => set({ end_half: e.target.checked })} />}
            {oneDay && <CheckboxField label={t("leave.morningOnly")} checked={f.end_half} onChange={(e) => set({ end_half: e.target.checked, start_half: false })} />}
          </div>
        )}
        {ready && quote.isError && <Alert tone="info">{problemMessage(t, quote.error)}</Alert>}
        {ready && q && !quote.isError && <QuoteView quote={q} />}
        <TextAreaField label={t("leave.reason")} value={f.reason} onChange={(e) => set({ reason: e.target.value })} rows={2} maxLength={2000} />
        {(q?.attachment_required || file) && (
          <div className="attachment">
            <label className="hx-field__label" htmlFor="leave-file">
              {q?.attachment_required ? t("leave.attachmentRequired") : t("leave.attachment")}
            </label>
            <input
              id="leave-file"
              type="file"
              accept="application/pdf,image/jpeg,image/png,image/webp"
              onChange={(e) => {
                const picked = e.target.files?.[0];
                if (picked) upload.mutate(picked);
              }}
            />
            {file && <p className="muted">{t("leave.attached", { name: file.file_name })}</p>}
            {upload.isError && <Alert tone="error">{problemMessage(t, upload.error)}</Alert>}
            {errs.attachment_id && <p className="form-error">{errs.attachment_id}</p>}
          </div>
        )}
        {apply.isError && !Object.keys(errs).length && <Alert tone="error">{problemMessage(t, apply.error)}</Alert>}
        {sent && <Alert tone="success">{t("leave.sent")}</Alert>}
        <Button type="submit" busy={apply.isPending} disabled={!ready || quote.isError || upload.isPending}>
          {t("leave.submit")}
        </Button>
      </form>
    </section>
  );
}

/** What the request costs: a strip of the days, then the balance after. */
function QuoteView({ quote }: { quote: Schemas["LeaveQuote"] }) {
  const { t } = useTranslation();
  return (
    <div className="quote" aria-live="polite">
      <ol className="day-strip" aria-label={t("leave.breakdown")}>
        {quote.breakdown.map((d) => (
          <li key={d.date} className={`day-strip__day day-strip__day--${d.kind}${d.days === 0.5 ? " day-strip__day--half" : ""}`}>
            <span className="day-strip__date">{formatDayShort(d.date)}</span>
            <span className="day-strip__what">
              {d.kind === "holiday" ? d.holiday_name : d.kind === "weekly_off" ? t("leave.weeklyOff") : formatDays(t, d.days)}
            </span>
          </li>
        ))}
      </ol>
      <p className="quote__total">
        {t("leave.quoteTotal", { days: formatDays(t, quote.days) })}
        {quote.available_after !== undefined && (
          <>
            {" "}
            <span className={quote.available_after < 0 ? "quote__after quote__after--short" : "quote__after"}>
              {t("leave.quoteAfter", { days: formatDays(t, quote.available_after) })}
            </span>
          </>
        )}
      </p>
    </div>
  );
}

function MyRequests() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const list = useQuery({ queryKey: ["leave", "mine"], queryFn: () => unwrap(api.GET("/leave-requests", { params: { query: { limit: 50 } } })) });
  const cancel = useMutation({
    mutationFn: (id: string) =>
      unwrap(api.POST("/leave-requests/{id}/cancel", { params: { path: { id }, header: { "Idempotency-Key": idempotencyKey() } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["leave"] }),
  });
  const today = todayISO();
  return (
    <section aria-labelledby="mine-title" className="panel">
      <h2 id="mine-title" className="section-title">
        {t("leave.myRequests")}
      </h2>
      {cancel.isError && <Alert tone="error">{problemMessage(t, cancel.error)}</Alert>}
      {list.isSuccess && list.data.items.length === 0 && <p className="empty">{t("leave.noRequests")}</p>}
      {list.isSuccess && list.data.items.length > 0 && (
        <div className="hx-table-wrap">
          <table className="hx-table">
            <thead>
              <tr>
                <th scope="col">{t("leave.when")}</th>
                <th scope="col">{t("leave.type")}</th>
                <th scope="col">{t("leave.length")}</th>
                <th scope="col">{t("employee.statusLabel")}</th>
                <th scope="col">
                  <span className="hx-visually-hidden">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {list.data.items.map((r) => (
                <tr key={r.id}>
                  <td>{formatSpan(t, r)}</td>
                  <td>{r.leave_type_name}</td>
                  <td className="num">{formatDays(t, r.days)}</td>
                  <td>
                    <Tag tone={leaveTone[r.status]}>{t(`leave.status.${r.status}`)}</Tag>
                    {r.decision_note && <q className="muted note">{r.decision_note}</q>}
                  </td>
                  <td className="row-actions">
                    {r.approval_id && <Link to={`/approvals/${r.approval_id}`}>{t("approvals.viewProgress")}</Link>}{" "}
                    {(r.status === "pending" || (r.status === "approved" && r.start_date > today)) && (
                      <Button variant="ghost" busy={cancel.isPending && cancel.variables === r.id} onClick={() => cancel.mutate(r.id)}>
                        {r.status === "pending" ? t("changes.withdraw") : t("leave.cancel")}
                      </Button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
