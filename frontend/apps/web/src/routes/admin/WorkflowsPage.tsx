import type { Schemas } from "@ringi/api-client";
import { Alert, Button, SelectField, Tag, TextField } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../../api/client";
import { problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { requestTypeInline, requestTypeLabel } from "../approvals/labels";
import { StepLabel } from "../approvals/StepLabel";

type Step = Schemas["WorkflowStep"];
type Definition = Schemas["WorkflowDefinition"];

export function WorkflowsPage() {
  const { t } = useTranslation();
  const defs = useQuery({ queryKey: ["workflow-definitions"], queryFn: () => unwrap(api.GET("/workflow-definitions")) });
  return (
    <section aria-labelledby="wf-title">
      <p className="breadcrumb">
        <Link to="/admin">{t("admin.title")}</Link>
      </p>
      <h1 id="wf-title" className="page-title">
        {t("workflows.title")}
      </h1>
      <p className="lede">{t("workflows.lede")}</p>
      {defs.isError && <Alert tone="error">{problemMessage(t, defs.error)}</Alert>}
      <div className="workflow-list">
        {defs.data?.items.map((d) => (
          <WorkflowCard key={d.request_type} def={d} />
        ))}
      </div>
    </section>
  );
}

function WorkflowCard({ def }: { def: Definition }) {
  const { t } = useTranslation();
  const [editing, setEditing] = useState(false);
  return (
    <article className="workflow" aria-labelledby={`wf-${def.request_type}`}>
      <div className="workflow__head">
        <h2 id={`wf-${def.request_type}`}>{requestTypeLabel(t, def.request_type)}</h2>
        {!def.customised && <Tag tone="neutral">{t("workflows.default")}</Tag>}
      </div>
      {editing ? (
        <WorkflowEditor def={def} onDone={() => setEditing(false)} />
      ) : (
        <>
          <ol className="workflow__steps">
            {def.steps.map((s, i) => (
              <li key={i}>
                <StepLabel step={s} />
              </li>
            ))}
          </ol>
          <p className="muted">
            {def.escalate_after_hours ? t("workflows.escalatesAfter", { count: def.escalate_after_hours }) : t("workflows.noEscalation")}
          </p>
          <Button variant="secondary" onClick={() => setEditing(true)}>
            {t("common.editNamed", { name: requestTypeInline(t, def.request_type) })}
          </Button>
        </>
      )}
    </article>
  );
}

const RESOLVERS = ["direct_manager", "nth_manager", "role", "user"] as const;
const ROLES = ["manager", "hr_admin", "tenant_admin"] as const;

function WorkflowEditor({ def, onDone }: { def: Definition; onDone: () => void }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [steps, setSteps] = useState<Step[]>(def.steps);
  const [hours, setHours] = useState(def.escalate_after_hours ? String(def.escalate_after_hours) : "");
  const save = useMutation({
    mutationFn: () =>
      unwrap(
        api.PUT("/workflow-definitions/{requestType}", {
          params: { path: { requestType: def.request_type } },
          body: {
            name: def.name,
            escalate_after_hours: hours ? Number(hours) : undefined,
            steps: steps.map(({ employee_name: _ignored, ...s }) => s),
          },
        }),
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["workflow-definitions"] });
      onDone();
    },
  });
  const update = (i: number, patch: Partial<Step>) => setSteps((all) => all.map((s, j) => (j === i ? { ...s, ...patch } : s)));
  return (
    <form
      className="form"
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate();
      }}
    >
      <ol className="workflow__edit">
        {steps.map((s, i) => (
          <li key={i} className="workflow__edit-step">
            <SelectField
              label={t("workflows.whoApproves", { step: i + 1 })}
              value={s.resolver}
              onChange={(e) => update(i, { resolver: e.target.value as Step["resolver"], manager_level: undefined, role: undefined, employee_id: undefined })}
              options={RESOLVERS.map((r) => ({ value: r, label: t(`workflows.resolver.${r}`) }))}
            />
            {s.resolver === "nth_manager" && (
              <TextField
                label={t("workflows.managerLevel")}
                type="number"
                min={1}
                max={10}
                value={s.manager_level ?? 2}
                onChange={(e) => update(i, { manager_level: Number(e.target.value) })}
              />
            )}
            {s.resolver === "role" && (
              <SelectField
                label={t("workflows.role")}
                value={s.role ?? ""}
                onChange={(e) => update(i, { role: e.target.value as Step["role"] })}
                options={[{ value: "", label: t("approvals.choosePerson") }, ...ROLES.map((r) => ({ value: r, label: t(`roles.${r}`) }))]}
              />
            )}
            {s.resolver === "user" && <PersonPicker value={s.employee_id ?? ""} onChange={(id) => update(i, { employee_id: id || undefined })} />}
            {steps.length > 1 && (
              <Button variant="ghost" type="button" onClick={() => setSteps((all) => all.filter((_, j) => j !== i))}>
                {t("workflows.removeStep", { step: i + 1 })}
              </Button>
            )}
          </li>
        ))}
      </ol>
      {steps.length < 10 && (
        <Button variant="secondary" type="button" onClick={() => setSteps((all) => [...all, { resolver: "role", role: "hr_admin" }])}>
          {t("workflows.addStep")}
        </Button>
      )}
      <TextField
        label={t("workflows.escalateLabel")}
        hint={t("workflows.escalateHint")}
        type="number"
        min={1}
        value={hours}
        onChange={(e) => setHours(e.target.value)}
      />
      {save.isError && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
      <div className="form__actions">
        <Button type="submit" busy={save.isPending}>
          {t("common.save")}
        </Button>
        <Button variant="ghost" type="button" onClick={onDone}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}

function PersonPicker({ value, onChange }: { value: string; onChange: (id: string) => void }) {
  const { t } = useTranslation();
  const people = useQuery({
    queryKey: ["employees", "with-account"],
    queryFn: () => unwrap(api.GET("/employees", { params: { query: { status: "active", limit: 200 } } })),
  });
  const options = (people.data?.items ?? []).filter((e) => e.account !== undefined);
  return (
    <SelectField
      label={t("workflows.person")}
      value={value}
      onChange={(e) => onChange(e.target.value)}
      options={[{ value: "", label: t("approvals.choosePerson") }, ...options.map((e) => ({ value: e.id, label: e.full_name }))]}
    />
  );
}
