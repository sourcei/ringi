import { Alert, Button, SelectField, TextField } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { idempotencyKey, unwrap } from "../../api/query";
import { formatDays } from "../leave/format";

/** An employee's leave balances, for their manager and HR; HR can adjust. */
export function EmployeeLeave({ employeeId, canAdjust }: { employeeId: string; canAdjust: boolean }) {
  const { t } = useTranslation();
  const bal = useQuery({
    queryKey: ["leave", "employee-balances", employeeId],
    queryFn: () => unwrap(api.GET("/employees/{id}/leave-balances", { params: { path: { id: employeeId } } })),
  });
  const [adjusting, setAdjusting] = useState(false);
  if (bal.isError) return null;
  const items = bal.data?.items.filter((b) => b.tracks_balance) ?? [];
  return (
    <section aria-labelledby="emp-leave-title" className="panel">
      <div className="page-head">
        <h2 id="emp-leave-title" className="section-title">
          {t("leave.balancesTitle")}
        </h2>
        {canAdjust && !adjusting && (
          <Button variant="secondary" onClick={() => setAdjusting(true)}>
            {t("leave.adjust")}
          </Button>
        )}
      </div>
      {bal.isSuccess && items.length === 0 && <p className="empty">{t("leave.noBalances")}</p>}
      <dl className="balances">
        {items.map((b) => (
          <div key={b.leave_type_id} className="balance">
            <dt>{b.leave_type_name}</dt>
            <dd className="balance__available">{formatDays(t, b.available)}</dd>
            <dd className="muted balance__detail">
              {t("leave.balanceDetail", { accrued: formatDays(t, b.accrued_this_year), taken: formatDays(t, b.taken_this_year) })}
            </dd>
          </div>
        ))}
      </dl>
      {adjusting && <AdjustForm employeeId={employeeId} onDone={() => setAdjusting(false)} />}
    </section>
  );
}

function AdjustForm({ employeeId, onDone }: { employeeId: string; onDone: () => void }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const types = useQuery({ queryKey: ["leave-types"], queryFn: () => unwrap(api.GET("/leave-types")) });
  const [v, setV] = useState({ leave_type_id: "", days: "", note: "" });
  const save = useMutation({
    mutationFn: () =>
      unwrap(
        api.POST("/employees/{id}/leave-adjustments", {
          params: { path: { id: employeeId }, header: { "Idempotency-Key": idempotencyKey() } },
          body: { leave_type_id: v.leave_type_id, days: Number(v.days), note: v.note.trim() },
        }),
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["leave", "employee-balances", employeeId] });
      onDone();
    },
  });
  const errs = fieldErrors(t, save.error);
  return (
    <form
      className="org-form"
      noValidate
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        save.mutate();
      }}
    >
      <div className="form__grid">
        <SelectField
          label={t("leave.type")}
          value={v.leave_type_id}
          onChange={(e) => setV({ ...v, leave_type_id: e.target.value })}
          options={[{ value: "", label: t("approvals.choosePerson") }, ...(types.data?.items ?? []).filter((x) => x.tracks_balance).map((x) => ({ value: x.id, label: x.name }))]}
          error={errs.leave_type_id}
        />
        <TextField label={t("leave.adjustDays")} hint={t("leave.adjustHint")} type="number" step={0.5} value={v.days} onChange={(e) => setV({ ...v, days: e.target.value })} error={errs.days} />
      </div>
      <TextField label={t("leave.adjustNote")} value={v.note} maxLength={500} onChange={(e) => setV({ ...v, note: e.target.value })} error={errs.note} />
      {save.isError && !Object.keys(errs).length && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
      <div className="form__actions">
        <Button type="submit" busy={save.isPending} disabled={!v.leave_type_id || !v.days || !v.note.trim()}>
          {t("leave.adjustSave")}
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}
