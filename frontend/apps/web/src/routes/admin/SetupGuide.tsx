import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../../api/client";
import { unwrap, useOrgLists } from "../../api/query";

type StepKey = "company" | "branch" | "calendar" | "structure" | "people" | "leaveTypes" | "policy" | "shifts" | "workflows";

interface Step {
  key: StepKey;
  done: boolean;
  to: string;
}

/**
 * A guided order for setting up a new organisation. Each step is checked
 * against what exists, so the guide is always current and can be left at any
 * time. It folds away once everything is done.
 */
export function SetupGuide() {
  const { t } = useTranslation();
  const org = useOrgLists();
  const people = useQuery({ queryKey: ["employees", "setup"], queryFn: () => unwrap(api.GET("/employees", { params: { query: { limit: 2 } } })) });
  const types = useQuery({ queryKey: ["leave-types"], queryFn: () => unwrap(api.GET("/leave-types")) });
  const policies = useQuery({ queryKey: ["leave-policies"], queryFn: () => unwrap(api.GET("/leave-policies")) });
  const shifts = useQuery({ queryKey: ["shift-types"], queryFn: () => unwrap(api.GET("/shift-types")) });
  const loading = people.isPending || types.isPending || policies.isPending || shifts.isPending;
  if (loading) return null;

  const steps: Step[] = [
    { key: "company", done: org.companies.length > 0, to: "/admin#companies" },
    { key: "branch", done: org.branches.length > 0, to: "/admin#branches" },
    { key: "calendar", done: org.branches.some((b) => b.holiday_calendar_id), to: "/admin#calendars" },
    { key: "structure", done: org.departments.length > 0 && org.designations.length > 0, to: "/admin#departments" },
    { key: "people", done: (people.data?.items.length ?? 0) > 1, to: "/people" },
    { key: "leaveTypes", done: (types.data?.items.length ?? 0) > 0, to: "/admin/leave" },
    { key: "policy", done: (policies.data?.items ?? []).some((p) => !p.archived && p.assignments.length > 0), to: "/admin/leave" },
    { key: "shifts", done: (shifts.data?.items ?? []).some((s) => s.is_default), to: "/admin/shifts" },
    // Workflows work out of the box; reviewing them is optional.
    { key: "workflows", done: true, to: "/admin/workflows" },
  ];
  const remaining = steps.filter((s) => !s.done).length;
  const next = steps.find((s) => !s.done);

  return (
    <details className="setup" open={remaining > 0}>
      <summary className="setup__summary">
        <span className="setup__title">{t("setup.title")}</span>
        <span className="setup__progress">
          {remaining === 0 ? t("setup.complete") : t("setup.remaining", { count: remaining, total: steps.length })}
        </span>
      </summary>
      <p className="muted setup__lede">{t("setup.lede")}</p>
      <ol className="setup__steps">
        {steps.map((s) => (
          <li key={s.key} className={s.done ? "setup__step is-done" : s === next ? "setup__step is-next" : "setup__step"}>
            <div>
              <Link to={s.to} className="setup__name">
                {t(`setup.${s.key}Name`)}
              </Link>
              <p className="setup__why">{t(`setup.${s.key}Why`)}</p>
            </div>
            <span className="setup__state">{s.done ? t("setup.done") : s === next ? t("setup.next") : t("setup.todo")}</span>
          </li>
        ))}
      </ol>
    </details>
  );
}
