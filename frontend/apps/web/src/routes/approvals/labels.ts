import type { TFunction } from "i18next";

type T = TFunction;

const KNOWN = ["profile_change", "leave", "leave_cancellation", "attendance_regularization"] as const;
type Known = (typeof KNOWN)[number];

export function requestTypeLabel(t: T, type: string): string {
  return (KNOWN as readonly string[]).includes(type) ? t(`approvals.type.${type as Known}`) : type.replaceAll("_", " ");
}
