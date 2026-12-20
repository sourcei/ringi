import type { Schemas } from "@ringi/api-client";
import { Alert, Button, SelectField, TextField } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { formatDate } from "../../i18n/format";

const ID_TYPES = ["pan", "aadhaar", "passport", "emirates_id", "uae_visa", "other"] as const;
const ROUTING = ["ifsc", "iban", "swift", "other"] as const;

export function MaskedSensitive({ info }: { info: Schemas["SensitiveInfo"] }) {
  const { t } = useTranslation();
  const b = info.bank_account;
  return (
    <dl className="facts">
      <dt>{t("sensitive.bankAccount")}</dt>
      <dd>{b ? t("sensitive.bankMasked", { bank: b.bank_name, last4: b.account_number_last4 }) : t("sensitive.notSet")}</dd>
      {info.government_ids.map((g) => (
        <div key={g.id_type} className="facts__row">
          <dt>{t(`sensitive.idType.${g.id_type}`)}</dt>
          <dd>
            {g.expires_on
              ? t("sensitive.endingInExpires", { last4: g.last4, date: formatDate(g.expires_on) })
              : t("sensitive.endingIn", { last4: g.last4 })}
          </dd>
        </div>
      ))}
    </dl>
  );
}

/** Masked bank and id details, with HR tools to reveal or set them. */
export function SensitiveSummary({ employeeId, canEdit }: { employeeId: string; canEdit: boolean }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const key = ["employee", employeeId, "sensitive"];
  const info = useQuery({
    queryKey: key,
    queryFn: () => unwrap(api.GET("/employees/{id}/sensitive", { params: { path: { id: employeeId } } })),
    retry: false,
  });
  const reveal = useMutation({
    mutationFn: () => unwrap(api.POST("/employees/{id}/sensitive/reveal", { params: { path: { id: employeeId } } })),
  });
  const [bank, setBank] = useState({ account_holder_name: "", bank_name: "", account_number: "", routing_type: "ifsc", routing_code: "" });
  const [gid, setGid] = useState({ id_type: "passport", number: "", expires_on: "" });
  const saveBank = useMutation({
    mutationFn: () =>
      unwrap(
        api.PUT("/employees/{id}/bank-account", {
          params: { path: { id: employeeId } },
          body: { ...bank, routing_type: bank.routing_type as Schemas["RoutingType"] },
        }),
      ),
    onSuccess: (d) => {
      qc.setQueryData(key, d);
      setBank((b) => ({ ...b, account_number: "", routing_code: "" }));
      reveal.reset();
    },
  });
  const saveId = useMutation({
    mutationFn: () =>
      unwrap(
        api.PUT("/employees/{id}/government-ids", {
          params: { path: { id: employeeId } },
          body: { id_type: gid.id_type as Schemas["GovernmentIdType"], number: gid.number, expires_on: gid.expires_on || undefined },
        }),
      ),
    onSuccess: (d) => {
      qc.setQueryData(key, d);
      setGid((g) => ({ ...g, number: "", expires_on: "" }));
      reveal.reset();
    },
  });

  if (info.isError) return null; // not permitted for this viewer
  if (!info.data) return null;

  return (
    <section aria-labelledby="sensitive-title" className="panel">
      <h2 id="sensitive-title" className="section-title">
        {t("sensitive.title")}
      </h2>
      <MaskedSensitive info={info.data} />
      {canEdit && (
        <>
          {reveal.data ? (
            <div className="revealed" aria-live="polite">
              <dl className="facts">
                {reveal.data.bank_account && (
                  <>
                    <dt>{t("sensitive.accountNumber")}</dt>
                    <dd className="mono-num">{reveal.data.bank_account.account_number}</dd>
                    <dt>{t(`sensitive.routing.${reveal.data.bank_account.routing_type}`)}</dt>
                    <dd className="mono-num">{reveal.data.bank_account.routing_code}</dd>
                  </>
                )}
                {reveal.data.government_ids.map((g) => (
                  <div key={g.id_type} className="facts__row">
                    <dt>{t(`sensitive.idType.${g.id_type}`)}</dt>
                    <dd className="mono-num">{g.number}</dd>
                  </div>
                ))}
              </dl>
              <Button variant="secondary" onClick={() => reveal.reset()}>
                {t("sensitive.hide")}
              </Button>
            </div>
          ) : (
            <>
              <p className="muted">{t("sensitive.revealNote")}</p>
              <Button variant="secondary" busy={reveal.isPending} onClick={() => reveal.mutate()}>
                {t("sensitive.reveal")}
              </Button>
            </>
          )}
          {reveal.isError && <Alert tone="error">{problemMessage(t, reveal.error)}</Alert>}

          <details className="disclosure">
            <summary>{t("sensitive.setBank")}</summary>
            <form
              noValidate
              onSubmit={(e: FormEvent) => {
                e.preventDefault();
                saveBank.mutate();
              }}
            >
              <BankFields value={bank} onChange={setBank} errors={fieldErrors(t, saveBank.error)} />
              {saveBank.isError && <Alert tone="error">{problemMessage(t, saveBank.error)}</Alert>}
              <Button type="submit" busy={saveBank.isPending}>
                {t("common.save")}
              </Button>
            </form>
          </details>
          <details className="disclosure">
            <summary>{t("sensitive.setId")}</summary>
            <form
              noValidate
              onSubmit={(e: FormEvent) => {
                e.preventDefault();
                saveId.mutate();
              }}
            >
              <IdFields value={gid} onChange={setGid} errors={fieldErrors(t, saveId.error)} />
              {saveId.isError && <Alert tone="error">{problemMessage(t, saveId.error)}</Alert>}
              <Button type="submit" busy={saveId.isPending}>
                {t("common.save")}
              </Button>
            </form>
          </details>
        </>
      )}
    </section>
  );
}

export interface BankValue {
  account_holder_name: string;
  bank_name: string;
  account_number: string;
  routing_type: string;
  routing_code: string;
}

export function BankFields({ value, onChange, errors }: { value: BankValue; onChange: (v: BankValue) => void; errors: Record<string, string> }) {
  const { t } = useTranslation();
  const set = (k: keyof BankValue) => (e: { target: { value: string } }) => onChange({ ...value, [k]: e.target.value });
  return (
    <div className="form__grid">
      <TextField label={t("sensitive.holder")} value={value.account_holder_name} onChange={set("account_holder_name")} error={errors.account_holder_name} />
      <TextField label={t("sensitive.bankName")} value={value.bank_name} onChange={set("bank_name")} error={errors.bank_name} />
      <TextField label={t("sensitive.accountNumber")} autoComplete="off" inputMode="numeric" value={value.account_number} onChange={set("account_number")} error={errors.account_number} />
      <SelectField
        label={t("sensitive.routingType")}
        value={value.routing_type}
        onChange={set("routing_type")}
        options={ROUTING.map((r) => ({ value: r, label: t(`sensitive.routing.${r}`) }))}
      />
      <TextField label={t("sensitive.routingCode")} autoComplete="off" value={value.routing_code} onChange={set("routing_code")} error={errors.routing_code} />
    </div>
  );
}

export interface IdValue {
  id_type: string;
  number: string;
  expires_on: string;
}

export function IdFields({ value, onChange, errors }: { value: IdValue; onChange: (v: IdValue) => void; errors: Record<string, string> }) {
  const { t } = useTranslation();
  const set = (k: keyof IdValue) => (e: { target: { value: string } }) => onChange({ ...value, [k]: e.target.value });
  return (
    <div className="form__grid">
      <SelectField label={t("sensitive.idTypeLabel")} value={value.id_type} onChange={set("id_type")} options={ID_TYPES.map((r) => ({ value: r, label: t(`sensitive.idType.${r}`) }))} />
      <TextField label={t("sensitive.idNumber")} autoComplete="off" value={value.number} onChange={set("number")} error={errors.number} />
      <TextField label={t("sensitive.expiresOn")} type="date" value={value.expires_on} onChange={set("expires_on")} error={errors.expires_on} />
    </div>
  );
}
