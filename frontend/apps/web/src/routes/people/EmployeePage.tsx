import type { Role, Schemas } from "@ringi/api-client";
import { Alert, Button, CheckboxField, Tag, TextField } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate, useParams } from "react-router";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { idempotencyKey, unwrap, type Employee } from "../../api/query";
import { useAuth } from "../../auth/AuthProvider";
import { formatDate } from "../../i18n/format";
import { EmployeeLeave } from "./EmployeeLeave";
import { EmployeeForm } from "./EmployeeForm";
import { SensitiveSummary } from "./SensitiveSummary";

export function EmployeePage() {
  const { t } = useTranslation();
  const { id = "" } = useParams();
  const { hasRole } = useAuth();
  const qc = useQueryClient();
  const [editing, setEditing] = useState(false);
  const isHR = hasRole("hr_admin", "tenant_admin");

  const emp = useQuery({
    queryKey: ["employee", id],
    queryFn: () => unwrap(api.GET("/employees/{id}", { params: { path: { id } } })),
  });

  if (emp.isPending) return <p role="status">{t("app.loading")}</p>;
  if (emp.isError) return <Alert tone="error">{problemMessage(t, emp.error)}</Alert>;
  const e = emp.data;

  async function save(body: Schemas["EmployeeInput"]) {
    const updated = await unwrap(api.PUT("/employees/{id}", { params: { path: { id } }, body }));
    qc.setQueryData(["employee", id], updated);
    void qc.invalidateQueries({ queryKey: ["employees"] });
    setEditing(false);
  }

  return (
    <article aria-labelledby="emp-title">
      <p className="breadcrumb">
        <Link to="/people">{t("people.title")}</Link>
      </p>
      <header className="page-head">
        <div>
          <h1 id="emp-title" className="page-title">
            {e.full_name}
          </h1>
          <p className="lede">{[e.designation_name, e.department_name].filter(Boolean).join(", ")}</p>
        </div>
        {isHR && !editing && (
          <div className="page-head__actions">
            <Button variant="secondary" onClick={() => setEditing(true)}>
              {t("common.edit")}
            </Button>
          </div>
        )}
      </header>

      {editing ? (
        <EmployeeForm employee={e} submitLabel={t("common.save")} onSubmit={save} onCancel={() => setEditing(false)} />
      ) : (
        <EmployeeFacts employee={e} />
      )}

      {isHR && !editing && <AccountPanel employee={e} />}
      {!editing && <EmployeeLeave employeeId={e.id} canAdjust={isHR} />}
      {!editing && <SensitiveSummary employeeId={e.id} canEdit={hasRole("hr_admin")} />}
    </article>
  );
}

function EmployeeFacts({ employee: e }: { employee: Employee }) {
  const { t } = useTranslation();
  const rows: [string, string | undefined][] = [
    [t("employee.code"), e.employee_code],
    [t("employee.statusLabel"), t(`employee.status.${e.status}`)],
    [t("employee.workEmail"), e.work_email],
    [t("employee.phone"), e.phone],
    [t("employee.company"), e.company_name],
    [t("employee.branch"), e.branch_name],
    [t("employee.manager"), e.manager_name],
    [t("employee.employmentTypeLabel"), t(`employee.employmentType.${e.employment_type}`)],
    [t("employee.dateOfJoining"), formatDate(e.date_of_joining)],
    [t("employee.dateOfLeaving"), formatDate(e.date_of_leaving)],
    [t("employee.legalName"), e.legal_name],
    [t("employee.personalEmail"), e.personal_email],
    [t("employee.dateOfBirth"), formatDate(e.date_of_birth)],
    [t("employee.genderLabel"), e.gender ? t(`employee.gender.${e.gender}`) : undefined],
  ];
  return (
    <dl className="facts facts--wide">
      {rows
        .filter(([, v]) => v)
        .map(([k, v]) => (
          <div key={k} className="facts__row">
            <dt>{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
    </dl>
  );
}

const GRANTABLE: Role[] = ["employee", "manager", "hr_admin", "tenant_admin"];

function AccountPanel({ employee: e }: { employee: Employee }) {
  const { t } = useTranslation();
  const { hasRole } = useAuth();
  const qc = useQueryClient();
  const [roles, setRoles] = useState<Role[]>(e.account?.roles ?? ["employee"]);
  const canSetRoles = hasRole("tenant_admin");

  // People join by invitation: they get an email and choose their own password.
  const invite = useMutation({
    mutationFn: () =>
      unwrap(
        api.POST("/employees/{id}/invite", {
          params: { path: { id: e.id }, header: { "Idempotency-Key": idempotencyKey() } },
          body: { roles: canSetRoles && !e.account ? roles : undefined },
        }),
      ),
    onSuccess: (updated) => qc.setQueryData(["employee", e.id], updated),
  });
  // For people without email: HR picks the password and tells them privately.
  const [password, setPassword] = useState("");
  const withPassword = useMutation({
    mutationFn: () =>
      unwrap(
        api.POST("/employees/{id}/account", {
          params: { path: { id: e.id }, header: { "Idempotency-Key": idempotencyKey() } },
          body: { password, roles: canSetRoles ? roles : undefined },
        }),
      ),
    onSuccess: (updated) => {
      qc.setQueryData(["employee", e.id], updated);
      setPassword("");
    },
  });
  const inviteFeedback = (
    <>
      {invite.isError && <Alert tone="error">{problemMessage(t, invite.error)}</Alert>}
      {invite.isSuccess && <Alert tone="success">{t("account.inviteSent", { email: e.work_email ?? "" })}</Alert>}
    </>
  );
  const saveRoles = useMutation({
    mutationFn: () => unwrap(api.PUT("/employees/{id}/account/roles", { params: { path: { id: e.id } }, body: { roles } })),
    onSuccess: (updated) => qc.setQueryData(["employee", e.id], updated),
  });

  const toggle = (r: Role) => setRoles((cur) => (cur.includes(r) ? cur.filter((x) => x !== r) : [...cur, r]));
  const roleBoxes = canSetRoles && (
    <fieldset className="form__section">
      <legend>{t("account.roles")}</legend>
      {GRANTABLE.map((r) => (
        <CheckboxField key={r} label={t(`roles.${r}`)} checked={roles.includes(r)} onChange={() => toggle(r)} />
      ))}
    </fieldset>
  );

  return (
    <section aria-labelledby="account-title" className="panel">
      <h2 id="account-title" className="section-title">
        {t("account.title")}
      </h2>
      {e.account?.status === "invited" ? (
        <>
          <p>{t("account.invited", { email: e.account.email })}</p>
          {inviteFeedback}
          <Button variant="secondary" busy={invite.isPending} onClick={() => invite.mutate()}>
            {t("account.resend")}
          </Button>
        </>
      ) : e.account ? (
        <>
          <p>
            {t("account.signsInAs", { email: e.account.email })}{" "}
            {e.account.roles.map((r) => (
              <Tag key={r}>{t(`roles.${r}`)}</Tag>
            ))}
          </p>
          {canSetRoles && (
            <form
              onSubmit={(ev) => {
                ev.preventDefault();
                saveRoles.mutate();
              }}
            >
              {roleBoxes}
              {saveRoles.isError && <Alert tone="error">{problemMessage(t, saveRoles.error)}</Alert>}
              {saveRoles.isSuccess && <Alert tone="success">{t("common.saved")}</Alert>}
              <Button type="submit" variant="secondary" busy={saveRoles.isPending}>
                {t("account.saveRoles")}
              </Button>
            </form>
          )}
        </>
      ) : (
        <form
          onSubmit={(ev: FormEvent) => {
            ev.preventDefault();
            invite.mutate();
          }}
          noValidate
        >
          <p className="muted">{e.work_email ? t("account.none", { email: e.work_email }) : t("account.needsEmail")}</p>
          {e.work_email && (
            <>
              {roleBoxes}
              {inviteFeedback}
              <Button type="submit" busy={invite.isPending}>
                {t("account.invite")}
              </Button>
            </>
          )}
        </form>
      )}
      {!e.account && (
        <form
          className="account-alt"
          onSubmit={(ev: FormEvent) => {
            ev.preventDefault();
            withPassword.mutate();
          }}
          noValidate
        >
          <details>
            <summary>{t("account.orPassword")}</summary>
            <p className="muted">{t("account.passwordHelp")}</p>
            {e.work_email ? null : <p className="muted">{t("account.needsEmail")}</p>}
            <TextField
              label={t("account.password")}
              hint={t("register.passwordHint")}
              type="password"
              autoComplete="new-password"
              value={password}
              onChange={(ev) => setPassword(ev.target.value)}
              error={fieldErrors(t, withPassword.error).password}
            />
            {withPassword.isError && !fieldErrors(t, withPassword.error).password && (
              <Alert tone="error">{problemMessage(t, withPassword.error)}</Alert>
            )}
            <Button type="submit" variant="secondary" busy={withPassword.isPending} disabled={!e.work_email}>
              {t("account.createWithPassword")}
            </Button>
          </details>
        </form>
      )}
    </section>
  );
}

export function NewEmployeePage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const [key] = useState(idempotencyKey);
  return (
    <section aria-labelledby="new-emp-title">
      <p className="breadcrumb">
        <Link to="/people">{t("people.title")}</Link>
      </p>
      <h1 id="new-emp-title" className="page-title">
        {t("people.add")}
      </h1>
      <EmployeeForm
        submitLabel={t("people.create")}
        onCancel={() => void navigate("/people")}
        onSubmit={async (body) => {
          const created = await unwrap(api.POST("/employees", { params: { header: { "Idempotency-Key": key } }, body }));
          void qc.invalidateQueries({ queryKey: ["employees"] });
          void navigate(`/people/${created.id}`);
        }}
      />
    </section>
  );
}

