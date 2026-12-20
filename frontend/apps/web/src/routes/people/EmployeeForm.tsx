import type { Schemas } from "@ringi/api-client";
import { Alert, Button, SelectField, TextField } from "@ringi/ui";
import { useQuery } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { blankToUndefined, unwrap, useOrgLists, type Employee } from "../../api/query";

type Input = Schemas["EmployeeInput"];

interface FormState {
  employee_code: string;
  first_name: string;
  last_name: string;
  legal_name: string;
  work_email: string;
  personal_email: string;
  phone: string;
  date_of_birth: string;
  gender: string;
  date_of_joining: string;
  date_of_leaving: string;
  employment_type: string;
  status: string;
  company_id: string;
  branch_id: string;
  department_id: string;
  designation_id: string;
  manager_id: string;
}

function initial(e?: Employee): FormState {
  return {
    employee_code: e?.employee_code ?? "",
    first_name: e?.first_name ?? "",
    last_name: e?.last_name ?? "",
    legal_name: e?.legal_name ?? "",
    work_email: e?.work_email ?? "",
    personal_email: e?.personal_email ?? "",
    phone: e?.phone ?? "",
    date_of_birth: e?.date_of_birth ?? "",
    gender: e?.gender ?? "",
    date_of_joining: e?.date_of_joining ?? "",
    date_of_leaving: e?.date_of_leaving ?? "",
    employment_type: e?.employment_type ?? "full_time",
    status: e?.status ?? "active",
    company_id: e?.company_id ?? "",
    branch_id: e?.branch_id ?? "",
    department_id: e?.department_id ?? "",
    designation_id: e?.designation_id ?? "",
    manager_id: e?.manager_id ?? "",
  };
}

export interface EmployeeFormProps {
  employee?: Employee;
  submitLabel: string;
  onSubmit: (input: Input) => Promise<unknown>;
  onCancel: () => void;
}

/** Create and edit form for HR. */
export function EmployeeForm({ employee, submitLabel, onSubmit, onCancel }: EmployeeFormProps) {
  const { t } = useTranslation();
  const org = useOrgLists();
  const [f, setF] = useState<FormState>(() => initial(employee));
  const [error, setError] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const managers = useQuery({
    queryKey: ["employees", "picker"],
    queryFn: () => unwrap(api.GET("/employees", { params: { query: { status: "active", limit: 200 } } })),
  });
  const company = f.company_id || org.companies[0]?.id || "";
  const errs = fieldErrors(t, error);

  const set = (k: keyof FormState) => (e: { target: { value: string } }) => setF((s) => ({ ...s, [k]: e.target.value }));

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const body = blankToUndefined({ ...f, company_id: company }) as unknown as Input;
      await onSubmit(body);
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  }

  const opts = <T extends { id: string; name: string }>(items: T[]) => items.map((i) => ({ value: i.id, label: i.name }));
  const none = t("common.none");

  return (
    <form onSubmit={(e) => void submit(e)} noValidate className="form">
      {error !== null && <Alert tone="error">{problemMessage(t, error)}</Alert>}
      <fieldset className="form__section">
        <legend>{t("employee.sectionIdentity")}</legend>
        <div className="form__grid">
          <TextField label={t("employee.code")} required value={f.employee_code} onChange={set("employee_code")} error={errs.employee_code} />
          <TextField label={t("employee.firstName")} required value={f.first_name} onChange={set("first_name")} error={errs.first_name} />
          <TextField label={t("employee.lastName")} value={f.last_name} onChange={set("last_name")} error={errs.last_name} />
          <TextField label={t("employee.legalName")} value={f.legal_name} onChange={set("legal_name")} error={errs.legal_name} />
          <TextField label={t("employee.dateOfBirth")} type="date" value={f.date_of_birth} onChange={set("date_of_birth")} error={errs.date_of_birth} />
          <SelectField
            label={t("employee.genderLabel")}
            value={f.gender}
            onChange={set("gender")}
            placeholder={none}
            options={(["female", "male", "non_binary", "undisclosed"] as const).map((g) => ({ value: g, label: t(`employee.gender.${g}`) }))}
          />
        </div>
      </fieldset>
      <fieldset className="form__section">
        <legend>{t("employee.sectionContact")}</legend>
        <div className="form__grid">
          <TextField label={t("employee.workEmail")} type="email" value={f.work_email} onChange={set("work_email")} error={errs.work_email} />
          <TextField label={t("employee.personalEmail")} type="email" value={f.personal_email} onChange={set("personal_email")} error={errs.personal_email} />
          <TextField label={t("employee.phone")} type="tel" value={f.phone} onChange={set("phone")} error={errs.phone} />
        </div>
      </fieldset>
      <fieldset className="form__section">
        <legend>{t("employee.sectionWork")}</legend>
        <div className="form__grid">
          <SelectField label={t("employee.company")} value={company} onChange={set("company_id")} options={opts(org.companies)} error={errs.company_id} />
          <SelectField
            label={t("employee.branch")}
            value={f.branch_id}
            onChange={set("branch_id")}
            placeholder={none}
            options={opts(org.branches.filter((b) => b.company_id === company))}
            error={errs.branch_id}
          />
          <SelectField
            label={t("employee.department")}
            value={f.department_id}
            onChange={set("department_id")}
            placeholder={none}
            options={opts(org.departments.filter((d) => d.company_id === company))}
            error={errs.department_id}
          />
          <SelectField label={t("employee.designation")} value={f.designation_id} onChange={set("designation_id")} placeholder={none} options={opts(org.designations)} />
          <SelectField
            label={t("employee.manager")}
            value={f.manager_id}
            onChange={set("manager_id")}
            placeholder={none}
            options={(managers.data?.items ?? []).filter((m) => m.id !== employee?.id).map((m) => ({ value: m.id, label: m.full_name }))}
            error={errs.manager_id}
          />
          <SelectField
            label={t("employee.employmentTypeLabel")}
            value={f.employment_type}
            onChange={set("employment_type")}
            options={(["full_time", "part_time", "contract", "intern"] as const).map((v) => ({ value: v, label: t(`employee.employmentType.${v}`) }))}
          />
          <TextField label={t("employee.dateOfJoining")} type="date" required value={f.date_of_joining} onChange={set("date_of_joining")} error={errs.date_of_joining} />
          <SelectField
            label={t("employee.statusLabel")}
            value={f.status}
            onChange={set("status")}
            options={(["active", "exited"] as const).map((v) => ({ value: v, label: t(`employee.status.${v}`) }))}
          />
          {f.status === "exited" && (
            <TextField label={t("employee.dateOfLeaving")} type="date" value={f.date_of_leaving} onChange={set("date_of_leaving")} error={errs.date_of_leaving} />
          )}
        </div>
      </fieldset>
      <div className="form__actions">
        <Button type="submit" busy={busy}>
          {submitLabel}
        </Button>
        <Button type="button" variant="secondary" onClick={onCancel}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}
