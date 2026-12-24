import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";

import { Mark } from "./icons";
import { AppVersion } from "./AppVersion";

/**
 * Sign-in and account pages: a dark stage carries the page's context (the
 * live day on sign-in, what a step does elsewhere); the form sits beside it.
 */
export function AuthLayout({ aside, children }: { aside: ReactNode; children: ReactNode }) {
  const { t } = useTranslation();
  return (
    <div className="auth">
      <section className="auth__stage">
        <span className="brand brand--night">
          <Mark size={34} />
          <span className="wordmark">{t("app.name")}</span>
        </span>
        <div className="auth__aside">{aside}</div>
      </section>
      <main className="auth__main">
        <div className="auth__panel">{children}</div>
        <AppVersion className="about auth__about" />
      </main>
    </div>
  );
}
