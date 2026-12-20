import { Alert, Button, TextField } from "@ringi/ui";
import { useQuery } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link, useLocation, useNavigate, useParams } from "react-router";

import { api } from "../api/client";
import { problemMessage } from "../api/errors";
import { useAuth } from "../auth/AuthProvider";
import { forgetOrg, rememberOrg, rememberedOrg } from "../auth/rememberedOrg";
import { AuthLayout } from "../layout/AuthLayout";
import { LiveDay } from "../layout/LiveDay";

export function LoginPage() {
  const { t } = useTranslation();
  const { login } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const state = location.state as { from?: string; registered?: string; passwordSet?: string } | null;
  const { org: orgParam } = useParams();

  // Which organisation, in order: the sign-in link (/login/acme), a page that
  // just named it, this device's last sign-in, then whatever the server
  // infers from the address or its default. Only if none works do we ask.
  const [candidate, setCandidate] = useState(
    () => orgParam ?? state?.registered ?? state?.passwordSet ?? rememberedOrg()?.slug ?? "",
  );
  const [asking, setAsking] = useState(false);
  const org = useQuery({
    queryKey: ["signin-organisation", candidate],
    enabled: !asking,
    retry: false,
    staleTime: 5 * 60_000,
    queryFn: async () => {
      const { data } = await api.GET("/auth/organisation", { params: { query: candidate ? { slug: candidate } : {} } });
      return data ?? null;
    },
  });
  const known = !asking && org.data ? org.data : null;
  const askForOrg = !known && (asking || org.isFetched);

  // If the organisation we tried isn't found, start the box with it so a
  // typo can be fixed.
  const [tenant, setTenant] = useState(candidate);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const slug = known ? (known.implied ? undefined : known.slug) : tenant.trim();
      await login({ tenant: slug, email: email.trim(), password });
      if (known) rememberOrg({ slug: known.slug, name: known.name });
      else if (slug) {
        // Look up the display name for next time; signing in already worked.
        const { data } = await api.GET("/auth/organisation", { params: { query: { slug } } });
        if (data) rememberOrg({ slug: data.slug, name: data.name });
      }
      navigate(state?.from ?? "/", { replace: true });
    } catch (err) {
      setError(problemMessage(t, err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <AuthLayout
      aside={<LiveDay />}
    >
        <h1 className="auth__title">{t("login.title")}</h1>
        {state?.registered && !error ? <Alert tone="success">{t("register.success")}</Alert> : null}
        {state?.passwordSet && !error ? <Alert tone="success">{t("setPassword.done")}</Alert> : null}
        {error ? <Alert tone="error">{error}</Alert> : null}
        <form onSubmit={onSubmit} noValidate>
          {known ? (
            <p className="signin-org">
              {t("login.signingInTo")} <strong>{known.name}</strong>
              {!known.implied && (
                <>
                  {" "}
                  <button
                    type="button"
                    className="link-button"
                    onClick={() => {
                      forgetOrg();
                      setTenant("");
                      setCandidate("");
                      setAsking(true);
                    }}
                  >
                    {t("login.changeOrg")}
                  </button>
                </>
              )}
            </p>
          ) : askForOrg ? (
            <TextField
              label={t("login.tenant")}
              hint={t("login.tenantHint")}
              name="tenant"
              autoComplete="organization"
              value={tenant}
              onChange={(e) => setTenant(e.target.value)}
              required
            />
          ) : null}
          <TextField
            label={t("login.email")}
            name="email"
            type="email"
            autoComplete="username"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            required
          />
          <TextField
            label={t("login.password")}
            name="password"
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            required
          />
          <Button type="submit" busy={busy} className="auth__submit">
            {t("login.submit")}
          </Button>
        </form>
        <p className="auth__switch">
          <Link to="/forgot-password" state={{ tenant: known?.slug ?? tenant }}>{t("login.forgot")}</Link>
        </p>
    </AuthLayout>
  );
}
