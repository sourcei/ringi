import type { Role } from "@ringi/api-client";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Navigate, useLocation } from "react-router";

import { useAuth } from "../auth/AuthProvider";
import { NotFoundPage } from "./NotFoundPage";

export function FullPageLoading() {
  const { t } = useTranslation();
  return (
    <div className="page-loading" role="status">
      {t("app.loading")}
    </div>
  );
}

/** Renders children only for signed-in users, optionally with given roles. */
export function RequireAuth({ roles, children }: { roles?: Role[]; children: ReactNode }) {
  const { status, hasRole } = useAuth();
  const location = useLocation();
  if (status === "loading") return <FullPageLoading />;
  if (status === "anonymous") return <Navigate to="/login" replace state={{ from: location.pathname }} />;
  // Hide pages the user may not open rather than revealing they exist.
  if (roles && roles.length > 0 && !hasRole(...roles)) return <NotFoundPage />;
  return <>{children}</>;
}

/** Redirects signed-in users away from the login and register pages. */
export function AnonymousOnly({ children }: { children: ReactNode }) {
  const { status } = useAuth();
  if (status === "loading") return <FullPageLoading />;
  if (status === "authenticated") return <Navigate to="/" replace />;
  return <>{children}</>;
}
