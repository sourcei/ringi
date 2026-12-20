// i18n setup. Every user-facing string lives in locales/*.json; components
// use t("key"). ESLint (i18next/no-literal-string) rejects literal JSX text.
import i18n from "i18next";
import { initReactI18next } from "react-i18next";

import en from "./locales/en.json";

export const resources = { en: { translation: en } } as const;

void i18n.use(initReactI18next).init({
  resources,
  lng: typeof navigator !== "undefined" ? navigator.language.split("-")[0] : "en",
  fallbackLng: "en",
  supportedLngs: ["en"],
  interpolation: { escapeValue: false },
  returnNull: false,
});

export default i18n;
