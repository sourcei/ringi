import type { Schemas } from "@ringi/api-client";
import { Alert, Button, SelectField, Tag, TextField } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { idempotencyKey, unwrap } from "../../api/query";
import { formatDate, formatDateTime } from "../../i18n/format";
import { countryOptions } from "../../i18n/regions";
import { AppearanceSettings } from "../../layout/AppearanceSettings";
import { BankFields, IdFields, MaskedSensitive, type BankValue, type IdValue } from "../people/SensitiveSummary";

type Contacts = Schemas["Contacts"];
type Address = Schemas["Address"];
type Emergency = Schemas["EmergencyContact"];

export function ProfilePage() {
  const { t } = useTranslation();
  const me = useQuery({ queryKey: ["me"], queryFn: () => unwrap(api.GET("/me")), retry: false });

  if (me.isPending) return <p role="status">{t("app.loading")}</p>;
  if (me.isError) {
    return (
      <section aria-labelledby="profile-title">
        <h1 id="profile-title" className="page-title">
          {t("profile.title")}
        </h1>
        <p className="lede">{problemMessage(t, me.error)}</p>
      </section>
    );
  }
  const { employee: e, contacts, sensitive } = me.data;

  return (
    <article aria-labelledby="profile-title">
      <h1 id="profile-title" className="page-title">
        {e.full_name}
      </h1>
      <p className="lede">{[e.designation_name, e.department_name, e.branch_name].filter(Boolean).join(", ")}</p>

      <dl className="facts facts--wide">
        {(
          [
            [t("employee.code"), e.employee_code],
            [t("employee.workEmail"), e.work_email],
            [t("employee.manager"), e.manager_name],
            [t("employee.dateOfJoining"), formatDate(e.date_of_joining)],
            [t("employee.legalName"), e.legal_name],
            [t("employee.dateOfBirth"), formatDate(e.date_of_birth)],
          ] as [string, string | undefined][]
        )
          .filter(([, v]) => v)
          .map(([k, v]) => (
            <div key={k} className="facts__row">
              <dt>{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
      </dl>

      <ContactInfo phone={e.phone ?? ""} personalEmail={e.personal_email ?? ""} />
      <ContactsEditor initial={contacts} />

      <section aria-labelledby="sens-title" className="panel">
        <h2 id="sens-title" className="section-title">
          {t("sensitive.title")}
        </h2>
        <p className="muted">{t("profile.sensitiveNote")}</p>
        <MaskedSensitive info={sensitive} />
        <ChangeRequests />
      </section>

      <section aria-labelledby="appearance-title" className="panel">
        <h2 id="appearance-title" className="section-title">
          {t("theme.title")}
        </h2>
        <AppearanceSettings />
      </section>
    </article>
  );
}

function ContactInfo({ phone, personalEmail }: { phone: string; personalEmail: string }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [v, setV] = useState({ phone, personal_email: personalEmail });
  const save = useMutation({
    mutationFn: () => unwrap(api.PATCH("/me", { body: { phone: v.phone, personal_email: v.personal_email || undefined } })),
    onSuccess: (d) => qc.setQueryData(["me"], d),
  });
  const errs = fieldErrors(t, save.error);
  return (
    <section aria-labelledby="contact-title" className="panel">
      <h2 id="contact-title" className="section-title">
        {t("profile.contactTitle")}
      </h2>
      <form
        noValidate
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        <div className="form__grid">
          <TextField label={t("employee.phone")} type="tel" value={v.phone} onChange={(e) => setV({ ...v, phone: e.target.value })} error={errs.phone} />
          <TextField
            label={t("employee.personalEmail")}
            type="email"
            value={v.personal_email}
            onChange={(e) => setV({ ...v, personal_email: e.target.value })}
            error={errs.personal_email}
          />
        </div>
        {save.isError && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
        {save.isSuccess && <Alert tone="success">{t("common.saved")}</Alert>}
        <Button type="submit" variant="secondary" busy={save.isPending}>
          {t("common.save")}
        </Button>
      </form>
    </section>
  );
}

const emptyAddress = (kind: Address["kind"]): Address => ({ kind, line1: "", city: "", country_code: "" });
const emptyContact = (): Emergency => ({ name: "", relationship: "", phone: "" });

function ContactsEditor({ initial }: { initial: Contacts }) {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const [addr, setAddr] = useState<Address>(initial.addresses.find((a) => a.kind === "current_address") ?? emptyAddress("current_address"));
  const [people, setPeople] = useState<Emergency[]>(initial.emergency_contacts.length ? initial.emergency_contacts : [emptyContact()]);
  const save = useMutation({
    mutationFn: () => {
      const addresses = addr.line1.trim() ? [{ ...addr, country_code: addr.country_code.toUpperCase() }] : [];
      const emergency_contacts = people.filter((p) => p.name.trim()).map((p) => ({ ...p, email: p.email || undefined }));
      const permanent = initial.addresses.filter((a) => a.kind === "permanent_address");
      return unwrap(api.PUT("/me/contacts", { body: { addresses: [...addresses, ...permanent], emergency_contacts } }));
    },
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["me"] }),
  });
  const errs = fieldErrors(t, save.error);
  const setA = (k: keyof Address) => (e: { target: { value: string } }) => setAddr({ ...addr, [k]: e.target.value });
  const setP = (i: number, k: keyof Emergency) => (e: { target: { value: string } }) =>
    setPeople((ps) => ps.map((p, j) => (j === i ? { ...p, [k]: e.target.value } : p)));

  return (
    <section aria-labelledby="ec-title" className="panel">
      <h2 id="ec-title" className="section-title">
        {t("profile.addressTitle")}
      </h2>
      <form
        noValidate
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        <div className="form__grid">
          <TextField label={t("profile.line1")} value={addr.line1} onChange={setA("line1")} error={errs["addresses.0.line1"]} />
          <TextField label={t("profile.line2")} value={addr.line2 ?? ""} onChange={setA("line2")} />
          <TextField label={t("profile.city")} value={addr.city} onChange={setA("city")} error={errs["addresses.0.city"]} />
          <TextField label={t("profile.state")} value={addr.state ?? ""} onChange={setA("state")} />
          <TextField label={t("profile.postalCode")} value={addr.postal_code ?? ""} onChange={setA("postal_code")} />
          <SelectField
            label={t("profile.country")}
            placeholder={t("org.chooseCountry")}
            options={countryOptions(i18n.language, addr.country_code || undefined)}
            value={addr.country_code}
            onChange={setA("country_code")}
            error={errs["addresses.0.country_code"]}
          />
        </div>
        <h3 className="subsection-title">{t("profile.emergencyTitle")}</h3>
        {people.map((p, i) => (
          <fieldset key={i} className="form__section">
            <legend>{t("profile.contactN", { n: i + 1 })}</legend>
            <div className="form__grid">
              <TextField label={t("profile.contactName")} value={p.name} onChange={setP(i, "name")} />
              <TextField label={t("profile.relationship")} value={p.relationship} onChange={setP(i, "relationship")} />
              <TextField label={t("employee.phone")} type="tel" value={p.phone} onChange={setP(i, "phone")} error={errs[`emergency_contacts.${i}.phone`]} />
              <TextField label={t("profile.contactEmail")} type="email" value={p.email ?? ""} onChange={setP(i, "email")} />
            </div>
            {people.length > 1 && (
              <Button type="button" variant="ghost" onClick={() => setPeople((ps) => ps.filter((_, j) => j !== i))}>
                {t("common.remove")}
              </Button>
            )}
          </fieldset>
        ))}
        {people.length < 5 && (
          <Button type="button" variant="ghost" onClick={() => setPeople((ps) => [...ps, emptyContact()])}>
            {t("profile.addContact")}
          </Button>
        )}
        {save.isError && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
        {save.isSuccess && <Alert tone="success">{t("common.saved")}</Alert>}
        <div className="form__actions">
          <Button type="submit" variant="secondary" busy={save.isPending}>
            {t("common.save")}
          </Button>
        </div>
      </form>
    </section>
  );
}

type Kind = Schemas["ProfileChangeKind"];

const statusTone = { pending: "warning", approved: "positive", rejected: "negative", cancelled: "neutral" } as const;

function ChangeRequests() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [kind, setKind] = useState<Kind>("bank_account");
  const [legal, setLegal] = useState("");
  const [bank, setBank] = useState<BankValue>({ account_holder_name: "", bank_name: "", account_number: "", routing_type: "ifsc", routing_code: "" });
  const [gid, setGid] = useState<IdValue>({ id_type: "passport", number: "", expires_on: "" });
  const list = useQuery({ queryKey: ["me", "changes"], queryFn: () => unwrap(api.GET("/me/profile-change-requests")) });
  const submit = useMutation({
    mutationFn: () =>
      unwrap(
        api.POST("/me/profile-change-requests", {
          params: { header: { "Idempotency-Key": idempotencyKey() } },
          body:
            kind === "legal_name"
              ? { kind, legal_name: legal }
              : kind === "bank_account"
                ? { kind, bank_account: { ...bank, routing_type: bank.routing_type as Schemas["RoutingType"] } }
                : { kind, government_id: { id_type: gid.id_type as Schemas["GovernmentIdType"], number: gid.number, expires_on: gid.expires_on || undefined } },
        }),
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["me", "changes"] });
      setLegal("");
      setBank((b) => ({ ...b, account_number: "", routing_code: "" }));
      setGid((g) => ({ ...g, number: "" }));
    },
  });
  const cancel = useMutation({
    mutationFn: (id: string) => unwrap(api.POST("/me/profile-change-requests/{id}/cancel", { params: { path: { id } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["me", "changes"] }),
  });
  const errs = fieldErrors(t, submit.error);

  return (
    <>
      <h3 className="subsection-title">{t("profile.requestTitle")}</h3>
      <form
        noValidate
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          submit.mutate();
        }}
      >
        <SelectField
          label={t("profile.requestKind")}
          value={kind}
          onChange={(e) => setKind(e.target.value as Kind)}
          options={(["bank_account", "government_id", "legal_name"] as const).map((k) => ({ value: k, label: t(`changes.kind.${k}`) }))}
        />
        {kind === "legal_name" && <TextField label={t("employee.legalName")} value={legal} onChange={(e) => setLegal(e.target.value)} error={errs.legal_name} />}
        {kind === "bank_account" && <BankFields value={bank} onChange={setBank} errors={errs} />}
        {kind === "government_id" && <IdFields value={gid} onChange={setGid} errors={errs} />}
        {submit.isError && <Alert tone="error">{problemMessage(t, submit.error)}</Alert>}
        {submit.isSuccess && <Alert tone="success">{t("profile.requestSent")}</Alert>}
        <Button type="submit" busy={submit.isPending}>
          {t("profile.requestSubmit")}
        </Button>
      </form>

      {(list.data?.items.length ?? 0) > 0 && (
        <div className="hx-table-wrap">
          <table className="hx-table">
            <caption className="hx-visually-hidden">{t("profile.requestHistory")}</caption>
            <thead>
              <tr>
                <th scope="col">{t("changes.requested")}</th>
                <th scope="col">{t("changes.change")}</th>
                <th scope="col">{t("employee.statusLabel")}</th>
                <th scope="col">
                  <span className="hx-visually-hidden">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {list.data?.items.map((r) => (
                <tr key={r.id}>
                  <td>{formatDateTime(r.created_at)}</td>
                  <td>
                    <ChangeSummary request={r} />
                  </td>
                  <td>
                    <Tag tone={statusTone[r.status]}>{t(`changes.status.${r.status}`)}</Tag>
                    {r.decision_note && <p className="muted">{r.decision_note}</p>}
                  </td>
                  <td>
                    {r.status === "pending" && (
                      <Button variant="ghost" busy={cancel.isPending && cancel.variables === r.id} onClick={() => cancel.mutate(r.id)}>
                        {t("changes.withdraw")}
                      </Button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  );
}

/** One-line description of a change request from its masked summary. */
export function ChangeSummary({ request: r }: { request: Schemas["ProfileChangeRequest"] }) {
  const { t } = useTranslation();
  const s = r.summary;
  if (r.kind === "legal_name") return <>{t("changes.summaryLegal", { name: s.legal_name })}</>;
  if (r.kind === "bank_account") return <>{t("changes.summaryBank", { bank: s.bank_name, last4: s.account_number_last4 })}</>;
  return <>{t("changes.summaryId", { type: t(`sensitive.idType.${s.id_type as Schemas["GovernmentIdType"]}`), last4: s.last4 })}</>;
}
