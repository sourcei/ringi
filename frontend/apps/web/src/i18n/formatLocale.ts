import i18n from "./index";

/**
 * Locale for dates and numbers. UI strings come from i18n (e.g. "en"), but
 * formatting should follow the user's region (en-IN, en-GB, ar-AE …) when the
 * browser's language matches the active translation.
 */
export function formatLocale(): string {
  const lang = i18n.language || "en";
  const preferred = typeof navigator !== "undefined" ? navigator.languages : [];
  return preferred.find((l) => l.split("-")[0] === lang) ?? lang;
}
