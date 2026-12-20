import { isProblem } from "@ringi/api-client";
import type { TFunction } from "i18next";

/** Translates an API problem (by its stable code) into a user message. */
export function problemMessage(t: TFunction, error: unknown): string {
  if (isProblem(error) && error.code) {
    const key = `errors.${error.code}`;
    const msg = t(key as never);
    if (msg !== key) return msg;
  }
  if (error instanceof TypeError) return t("errors.network");
  return t("errors.generic");
}

/** Maps field errors to translated messages keyed by field path. */
export function fieldErrors(t: TFunction, error: unknown): Record<string, string> {
  const out: Record<string, string> = {};
  if (!isProblem(error) || !error.errors) return out;
  for (const fe of error.errors) {
    const key = `errors.${fe.code}`;
    const msg = t(key as never);
    out[fe.field] = msg !== key ? msg : t("errors.invalid");
  }
  return out;
}
