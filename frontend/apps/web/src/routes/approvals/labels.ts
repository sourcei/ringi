import type { TFunction } from "i18next";

type T = TFunction;

const KNOWN = ["profile_change", "leave", "leave_cancellation", "attendance_regularization", "timesheet"] as const;
type Known = (typeof KNOWN)[number];

export function requestTypeLabel(t: T, type: string): string {
  return (KNOWN as readonly string[]).includes(type) ? t(`approvals.type.${type as Known}`) : type.replaceAll("_", " ");
}

/** The request type as it reads in the middle of a sentence ("Your leave request was approved"). */
export function requestTypeInline(t: T, type: string): string {
  return (KNOWN as readonly string[]).includes(type) ? t(`approvals.typeInline.${type as Known}`) : type.replaceAll("_", " ");
}
