import type { Schemas } from "@ringi/api-client";
import { useTranslation } from "react-i18next";

/** Describes who approves a workflow step, in words. */
export function StepLabel({ step }: { step: Schemas["WorkflowStep"] }) {
  const { t } = useTranslation();
  switch (step.resolver) {
    case "direct_manager":
      return <>{t("workflows.resolver.direct_manager")}</>;
    case "nth_manager":
      return <>{t("workflows.nthManager", { count: step.manager_level ?? 1 })}</>;
    case "role":
      return <>{t("workflows.anyoneWithRole", { role: t(`roles.${step.role ?? "hr_admin"}`) })}</>;
    case "user":
      return <>{step.employee_name ?? t("workflows.resolver.user")}</>;
  }
}
