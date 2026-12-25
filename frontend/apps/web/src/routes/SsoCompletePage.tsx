import { Alert } from "@ringi/ui";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link, useNavigate, useSearchParams } from "react-router";

import { problemMessage } from "../api/errors";
import { useAuth } from "../auth/AuthProvider";
import { rememberedOrg } from "../auth/rememberedOrg";
import { AuthLayout } from "../layout/AuthLayout";
import { LiveDay } from "../layout/LiveDay";

const RETURN_KEY = "ringi.sso.return";

/** Remembers where to go after single sign-on, across the trip to the provider. */
// eslint-disable-next-line react-refresh/only-export-components
export function rememberSsoReturn(path: string | undefined) {
  try {
    if (path?.startsWith("/") && !path.startsWith("//")) sessionStorage.setItem(RETURN_KEY, path);
    else sessionStorage.removeItem(RETURN_KEY);
  } catch {
    // Storage can be unavailable (private mode); then we go home.
  }
}

function takeSsoReturn(): string {
  try {
    const path = sessionStorage.getItem(RETURN_KEY);
    sessionStorage.removeItem(RETURN_KEY);
    if (path?.startsWith("/") && !path.startsWith("//")) return path;
  } catch {
    // As above.
  }
  return "/";
}

/** Where the provider's callback lands: swaps the one-time code for a session. */
export function SsoCompletePage() {
  const { t } = useTranslation();
  const { completeSso } = useAuth();
  const navigate = useNavigate();
  const [search] = useSearchParams();
  // Read once: the URL is cleaned straight away.
  const [code] = useState(() => search.get("code"));
  const [failure, setFailure] = useState<string | null>(null);
  const started = useRef(false);

  useEffect(() => {
    // The code works once; React's development double effect must not spend it twice.
    if (started.current || !code) return;
    started.current = true;
    // Keep the code out of history and of any later Referer.
    window.history.replaceState(null, "", "/sso/complete");
    completeSso(code)
      .then(() => navigate(takeSsoReturn(), { replace: true }))
      .catch((err: unknown) => setFailure(problemMessage(t, err)));
  }, [code, completeSso, navigate, t]);

  const error = code ? failure : t("sso.missingCode");
  const org = rememberedOrg();
  return (
    <AuthLayout aside={<LiveDay />}>
      <h1 className="auth__title">{error ? t("sso.failedTitle") : t("sso.signingIn")}</h1>
      {error ? (
        <>
          <Alert tone="error">{error}</Alert>
          <p className="auth__switch">
            <Link to={org ? `/login/${org.slug}` : "/login"}>{t("sso.backToSignIn")}</Link>
          </p>
        </>
      ) : (
        <p className="muted" role="status">{t("sso.wait")}</p>
      )}
    </AuthLayout>
  );
}
