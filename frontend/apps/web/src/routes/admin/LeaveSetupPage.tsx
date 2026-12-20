import type { Schemas } from "@ringi/api-client";
import { Alert, Button, CheckboxField, SelectField, Tag, TextField } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import type { TFunction } from "i18next";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { idempotencyKey, unwrap, useOrgLists } from "../../api/query";
import { formatDate } from "../../i18n/format";
import { formatDays } from "../leave/format";

type LeaveType = Schemas["LeaveType"];
type TypeInput = Schemas["LeaveTypeInput"];
type Policy = Schemas["LeavePolicy"];
type Rule = Schemas["LeavePolicyRule"];
type Assignment = Schemas["LeavePolicyAssignment"];

export function LeaveSetupPage() {
  const { t } = useTranslation();
  return (
    <section aria-labelledby="ls-title">
      <p className="breadcrumb">
        <Link to="/admin">{t("admin.title")}</Link>
      </p>
      <h1 id="ls-title" className="page-title">
        {t("leaveSetup.title")}
      </h1>
      <p className="lede">{t("leaveSetup.lede")}</p>
      <LeaveTypes />
      <Policies />
    </section>
  );
}

function LeaveTypes() {
  const { t } = useTranslation();
  const types = useQuery({ queryKey: ["leave-types"], queryFn: () => unwrap(api.GET("/leave-types")) });
  const [editing, setEditing] = useState<LeaveType | "new" | null>(null);
  return (
    <section aria-labelledby="lt-title" className="panel">
      <div className="page-head">
        <h2 id="lt-title" className="section-title">
          {t("leaveSetup.types")}
        </h2>
        {editing === null && (
          <Button variant="secondary" onClick={() => setEditing("new")}>
            {t("leaveSetup.addType")}
          </Button>
        )}
      </div>
      {editing !== null && <TypeForm type={editing === "new" ? undefined : editing} onDone={() => setEditing(null)} />}
      {types.isError && <Alert tone="error">{problemMessage(t, types.error)}</Alert>}
      <div className="hx-table-wrap">
        <table className="hx-table">
          <thead>
            <tr>
              <th scope="col">{t("leaveSetup.code")}</th>
              <th scope="col">{t("org.name")}</th>
              <th scope="col">{t("leaveSetup.rules")}</th>
              <th scope="col">
                <span className="hx-visually-hidden">{t("common.actions")}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {types.data?.items.map((lt) => (
              <tr key={lt.id}>
                <td>{lt.code}</td>
                <td>{lt.name}</td>
                <td>
                  <div className="tag-row">
                    <Tag tone={lt.paid ? "positive" : "neutral"}>{lt.paid ? t("leaveSetup.paid") : t("leaveSetup.unpaid")}</Tag>
                    {!lt.tracks_balance && <Tag tone="neutral">{t("leaveSetup.noBalance")}</Tag>}
                    {lt.allow_half_day && <Tag tone="neutral">{t("leaveSetup.halfDays")}</Tag>}
                    {lt.attachment_after_days !== undefined && (
                      <Tag tone="neutral">
                        {lt.attachment_after_days === 0 ? t("leaveSetup.fileAlways") : t("leaveSetup.fileAfter", { count: lt.attachment_after_days })}
                      </Tag>
                    )}
                    {lt.eligible_gender && <Tag tone="neutral">{t(`leaveSetup.only.${lt.eligible_gender as "female" | "male" | "non_binary"}`)}</Tag>}
                    {lt.min_tenure_days > 0 && <Tag tone="neutral">{t("leaveSetup.tenure", { count: lt.min_tenure_days })}</Tag>}
  </div>
                </td>
                <td className="row-actions">
                  <Button variant="ghost" onClick={() => setEditing(lt)}>
                    {t("common.editNamed", { name: lt.name })}
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}

function TypeForm({ type, onDone }: { type?: LeaveType; onDone: () => void }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [v, setV] = useState({
    code: type?.code ?? "",
    name: type?.name ?? "",
    paid: type?.paid ?? true,
    allow_half_day: type?.allow_half_day ?? true,
    tracks_balance: type?.tracks_balance ?? true,
    attachment_after_days: type?.attachment_after_days?.toString() ?? "",
    eligible_gender: type?.eligible_gender ?? "",
    min_tenure_days: String(type?.min_tenure_days ?? 0),
  });
  const save = useMutation({
    mutationFn: () => {
      const body: TypeInput = {
        code: v.code.trim(),
        name: v.name.trim(),
        paid: v.paid,
        allow_half_day: v.allow_half_day,
        tracks_balance: v.tracks_balance,
        attachment_after_days: v.attachment_after_days === "" ? undefined : Number(v.attachment_after_days),
        eligible_gender: (v.eligible_gender || undefined) as TypeInput["eligible_gender"],
        min_tenure_days: Number(v.min_tenure_days) || 0,
      };
      return unwrap(
        type
          ? api.PUT("/leave-types/{id}", { params: { path: { id: type.id } }, body })
          : api.POST("/leave-types", { params: { header: { "Idempotency-Key": idempotencyKey() } }, body }),
      );
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["leave-types"] });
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
        <TextField label={t("leaveSetup.code")} value={v.code} maxLength={20} onChange={(e) => setV({ ...v, code: e.target.value })} error={errs.code} />
        <TextField label={t("org.name")} value={v.name} maxLength={100} onChange={(e) => setV({ ...v, name: e.target.value })} error={errs.name} />
        <TextField
          label={t("leaveSetup.attachmentAfter")}
          hint={t("leaveSetup.attachmentHint")}
          type="number"
          min={0}
          value={v.attachment_after_days}
          onChange={(e) => setV({ ...v, attachment_after_days: e.target.value })}
        />
        <TextField label={t("leaveSetup.minTenure")} type="number" min={0} value={v.min_tenure_days} onChange={(e) => setV({ ...v, min_tenure_days: e.target.value })} />
        <SelectField
          label={t("leaveSetup.eligibility")}
          value={v.eligible_gender}
          onChange={(e) => setV({ ...v, eligible_gender: e.target.value })}
          options={[
            { value: "", label: t("leaveSetup.everyone") },
            { value: "female", label: t("leaveSetup.only.female") },
            { value: "male", label: t("leaveSetup.only.male") },
            { value: "non_binary", label: t("leaveSetup.only.non_binary") },
          ]}
        />
      </div>
      <div className="half-days">
        <CheckboxField label={t("leaveSetup.paid")} checked={v.paid} onChange={(e) => setV({ ...v, paid: e.target.checked })} />
        <CheckboxField label={t("leaveSetup.tracksBalance")} checked={v.tracks_balance} onChange={(e) => setV({ ...v, tracks_balance: e.target.checked })} />
        <CheckboxField label={t("leaveSetup.allowHalf")} checked={v.allow_half_day} onChange={(e) => setV({ ...v, allow_half_day: e.target.checked })} />
      </div>
      {save.isError && !Object.keys(errs).length && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
      <div className="form__actions">
        <Button type="submit" busy={save.isPending}>
          {t("common.save")}
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}

function Policies() {
  const { t } = useTranslation();
  const policies = useQuery({ queryKey: ["leave-policies"], queryFn: () => unwrap(api.GET("/leave-policies")) });
  const types = useQuery({ queryKey: ["leave-types"], queryFn: () => unwrap(api.GET("/leave-types")) });
  const [editing, setEditing] = useState<Policy | "new" | null>(null);
  const typeName = (id: string) => types.data?.items.find((x) => x.id === id)?.name ?? "";
  return (
    <section aria-labelledby="lp-title" className="panel">
      <div className="page-head">
        <h2 id="lp-title" className="section-title">
          {t("leaveSetup.policies")}
        </h2>
        {editing === null && (
          <Button variant="secondary" onClick={() => setEditing("new")}>
            {t("leaveSetup.addPolicy")}
          </Button>
        )}
      </div>
      <p className="muted">{t("leaveSetup.policiesLede")}</p>
      {editing !== null && <PolicyForm policy={editing === "new" ? undefined : editing} types={types.data?.items ?? []} onDone={() => setEditing(null)} />}
      {policies.isError && <Alert tone="error">{problemMessage(t, policies.error)}</Alert>}
      {policies.data?.items.map((p) => (
        <article key={p.id} className="policy" aria-labelledby={`pol-${p.id}`}>
          <div className="workflow__head">
            <h3 id={`pol-${p.id}`}>{p.name}</h3>
            <Button variant="ghost" onClick={() => setEditing(p)}>
              {t("common.editNamed", { name: p.name })}
            </Button>
          </div>
          <ul className="policy__rules">
            {p.rules.map((r) => (
              <li key={r.id}>
                <strong>{typeName(r.leave_type_id)}</strong> {ruleSummary(t, r)}
              </li>
            ))}
          </ul>
          <p className="muted">
            {t("leaveSetup.appliesTo")}{" "}
            {p.assignments.map((a) => `${a.scope_name ?? ""} (${t(`leaveSetup.scope.${a.scope}`)}, ${t("leaveSetup.fromDate", { date: formatDate(a.effective_from) })})`).join("; ") ||
              t("leaveSetup.nobody")}
          </p>
        </article>
      ))}
    </section>
  );
}

function ruleSummary(t: TFunction, r: Rule): string {
  const days = formatDays(t, r.annual_days);
  const parts = [
    r.accrual === "none"
      ? t("leaveSetup.accrual.none")
      : r.accrual === "monthly"
        ? t("leaveSetup.accrualSummary.monthly", { days })
        : t("leaveSetup.accrualSummary.yearly", { days }),
  ];
  if (r.carry_forward_max_days === 0) parts.push(t("leaveSetup.noCarry"));
  else if (r.carry_forward_max_days !== undefined) parts.push(t("leaveSetup.carrySummary", { days: formatDays(t, r.carry_forward_max_days) }));
  if (r.carry_forward_expiry_months) parts.push(t("leaveSetup.expirySummary", { count: r.carry_forward_expiry_months }));
  if (r.allow_negative) parts.push(t("leaveSetup.negativeAllowed"));
  return parts.join(", ");
}

const newRule = (typeId: string): Rule => ({
  leave_type_id: typeId,
  effective_from: `${new Date().getFullYear()}-01-01`,
  accrual: "monthly",
  annual_days: 12,
  prorate_joiners: true,
  allow_negative: false,
});

function PolicyForm({ policy, types, onDone }: { policy?: Policy; types: LeaveType[]; onDone: () => void }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const org = useOrgLists();
  const people = useQuery({
    queryKey: ["employees", "picker"],
    queryFn: () => unwrap(api.GET("/employees", { params: { query: { limit: 200, status: "active" } } })),
  });
  const [name, setName] = useState(policy?.name ?? "");
  const [rules, setRules] = useState<Rule[]>(policy?.rules ?? []);
  const [assigns, setAssigns] = useState<Assignment[]>(
    policy?.assignments ?? (org.companies[0] ? [{ scope: "company", scope_id: org.companies[0].id, effective_from: `${new Date().getFullYear()}-01-01` }] : []),
  );
  const save = useMutation({
    mutationFn: () => {
      const body = {
        name: name.trim(),
        rules: rules.map(({ id: _id, ...r }) => r),
        assignments: assigns.map(({ id: _id, scope_name: _n, ...a }) => a),
      };
      return unwrap(
        policy
          ? api.PUT("/leave-policies/{id}", { params: { path: { id: policy.id } }, body })
          : api.POST("/leave-policies", { params: { header: { "Idempotency-Key": idempotencyKey() } }, body }),
      );
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["leave-policies"] });
      onDone();
    },
  });
  const errs = fieldErrors(t, save.error);
  const setRule = (i: number, patch: Partial<Rule>) => setRules((all) => all.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  const setAssign = (i: number, patch: Partial<Assignment>) => setAssigns((all) => all.map((a, j) => (j === i ? { ...a, ...patch } : a)));
  const scopeOptions = (scope: Assignment["scope"]) =>
    scope === "employee"
      ? (people.data?.items ?? []).map((x) => ({ value: x.id, label: x.full_name }))
      : (scope === "company" ? org.companies : scope === "department" ? org.departments : org.designations).map((x) => ({ value: x.id, label: x.name }));
  const unused = types.filter((x) => x.tracks_balance && !rules.some((r) => r.leave_type_id === x.id));
  return (
    <form
      className="org-form policy-form"
      noValidate
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        save.mutate();
      }}
    >
      <TextField label={t("org.name")} value={name} onChange={(e) => setName(e.target.value)} error={errs.name} />
      <fieldset className="form__section">
        <legend>{t("leaveSetup.entitlements")}</legend>
        {errs.rules && <p className="form-error">{errs.rules}</p>}
        {rules.map((r, i) => (
          <div key={i} className="rule-row">
            <SelectField
              label={t("leave.type")}
              value={r.leave_type_id}
              onChange={(e) => setRule(i, { leave_type_id: e.target.value })}
              options={types.map((x) => ({ value: x.id, label: x.name }))}
            />
            <SelectField
              label={t("leaveSetup.accrualLabel")}
              value={r.accrual}
              onChange={(e) => setRule(i, { accrual: e.target.value as Rule["accrual"] })}
              options={(["monthly", "yearly", "none"] as const).map((a) => ({ value: a, label: t(`leaveSetup.accrual.${a}`) }))}
            />
            <TextField
              label={t("leaveSetup.daysPerYear")}
              type="number"
              min={0}
              max={366}
              step={0.5}
              value={r.annual_days}
              onChange={(e) => setRule(i, { annual_days: Number(e.target.value) })}
            />
            <TextField
              label={t("leaveSetup.carryMax")}
              hint={t("leaveSetup.carryHint")}
              type="number"
              min={0}
              step={0.5}
              value={r.carry_forward_max_days ?? ""}
              onChange={(e) => setRule(i, { carry_forward_max_days: e.target.value === "" ? undefined : Number(e.target.value) })}
            />
            <TextField
              label={t("leaveSetup.expiryMonths")}
              type="number"
              min={1}
              max={12}
              value={r.carry_forward_expiry_months ?? ""}
              onChange={(e) => setRule(i, { carry_forward_expiry_months: e.target.value === "" ? undefined : Number(e.target.value) })}
            />
            <TextField label={t("leaveSetup.effectiveFrom")} type="date" value={r.effective_from} onChange={(e) => setRule(i, { effective_from: e.target.value })} />
            <div className="rule-row__checks">
              <CheckboxField label={t("leaveSetup.prorate")} checked={r.prorate_joiners} onChange={(e) => setRule(i, { prorate_joiners: e.target.checked })} />
              <CheckboxField label={t("leaveSetup.allowNegative")} checked={r.allow_negative} onChange={(e) => setRule(i, { allow_negative: e.target.checked })} />
              <Button type="button" variant="ghost" onClick={() => setRules((all) => all.filter((_, j) => j !== i))}>
                {t("common.remove")}
              </Button>
            </div>
          </div>
        ))}
        {unused[0] && (
          <Button type="button" variant="secondary" onClick={() => setRules((all) => [...all, newRule(unused[0]!.id)])}>
            {t("leaveSetup.addRule")}
          </Button>
        )}
      </fieldset>
      <fieldset className="form__section">
        <legend>{t("leaveSetup.appliesTo")}</legend>
        {errs.assignments && <p className="form-error">{errs.assignments}</p>}
        {assigns.map((a, i) => (
          <div key={i} className="rule-row rule-row--assign">
            <SelectField
              label={t("leaveSetup.scopeLabel")}
              value={a.scope}
              onChange={(e) => setAssign(i, { scope: e.target.value as Assignment["scope"], scope_id: "" })}
              options={(["company", "department", "designation", "employee"] as const).map((s) => ({ value: s, label: t(`leaveSetup.scope.${s}`) }))}
            />
            <SelectField
              label={t(`leaveSetup.scope.${a.scope}`)}
              value={a.scope_id}
              onChange={(e) => setAssign(i, { scope_id: e.target.value })}
              options={[{ value: "", label: t("approvals.choosePerson") }, ...scopeOptions(a.scope)]}
            />
            <TextField label={t("leaveSetup.effectiveFrom")} type="date" value={a.effective_from} onChange={(e) => setAssign(i, { effective_from: e.target.value })} />
            <Button type="button" variant="ghost" onClick={() => setAssigns((all) => all.filter((_, j) => j !== i))}>
              {t("common.remove")}
            </Button>
          </div>
        ))}
        <Button
          type="button"
          variant="secondary"
          onClick={() => setAssigns((all) => [...all, { scope: "department", scope_id: "", effective_from: `${new Date().getFullYear()}-01-01` }])}
        >
          {t("leaveSetup.addAssignment")}
        </Button>
      </fieldset>
      {save.isError && !Object.keys(errs).length && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
      <div className="form__actions">
        <Button type="submit" busy={save.isPending}>
          {t("common.save")}
        </Button>
        <Button type="button" variant="ghost" onClick={onDone}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}
