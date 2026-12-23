import { Alert, Button, TextField } from "@ringi/ui";
import { useQuery } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link, useLocation, useNavigate } from "react-router";

import { api } from "../api/client";
import { fieldErrors, problemMessage } from "../api/errors";
import { AuthLayout } from "../layout/AuthLayout";
import { PasswordField } from "../layout/PasswordField";
import { fragmentParam } from "./fragment";

/** Asks for a password reset email. The answer never says whether the account exists. */
export function ForgotPasswordPage() {
  const { t } = useTranslation();
  const state = useLocation().state as { tenant?: string } | null;
  const [tenant, setTenant] = useState(state?.tenant ?? "");
  const [email, setEmail] = useState("");
  const [sent, setSent] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    const { response, error: problem } = await api
      .POST("/auth/password-reset", { body: { tenant: tenant.trim() || undefined, email: email.trim() } })
      .catch((err: unknown) => ({ response: undefined, error: err }));
    setBusy(false);
    if (response?.status === 202) setSent(true);
    else setError(problemMessage(t, problem));
  }

  return (
    <AuthLayout
      aside={
        <>
          <h1 className="auth__display">{t("forgot.title")}</h1>
          <p className="auth__lede">{t("forgot.lede")}</p>
        </>
      }
    >
      {sent ? (
        <Alert tone="success">{t("forgot.sent")}</Alert>
      ) : (
        <>
          {error ? <Alert tone="error">{error}</Alert> : null}
          <form onSubmit={onSubmit} noValidate>
            <TextField label={t("login.tenant")} hint={t("login.tenantHint")} name="tenant" autoComplete="organization" value={tenant} onChange={(e) => setTenant(e.target.value)} />
            <TextField label={t("login.email")} name="email" type="email" autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} required />
            <Button type="submit" busy={busy} className="auth__submit">
              {t("forgot.submit")}
            </Button>
          </form>
        </>
      )}
      <p className="auth__switch">
        <Link to="/login">{t("forgot.back")}</Link>
      </p>
    </AuthLayout>
  );
}

/** Sets a password from an invitation or reset link (/set-password#token=…). */
export function SetPasswordPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const token = fragmentParam(useLocation().hash, "token");
  const link = useQuery({
    queryKey: ["auth-link", token],
    enabled: token !== "",
    retry: false,
    queryFn: async () => {
      const { data } = await api.POST("/auth/links/lookup", { body: { token } });
      return data ?? null;
    },
  });
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [fields, setFields] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setFields({});
    if (password !== confirm) {
      setFields({ confirm: t("setPassword.mismatch") });
      return;
    }
    setBusy(true);
    const { response, error: problem } = await api
      .POST("/auth/links/set-password", { body: { token, password } })
      .catch((err: unknown) => ({ response: undefined, error: err }));
    setBusy(false);
    if (response?.status === 204) {
      navigate("/login", { replace: true, state: { passwordSet: link.data?.organisation_slug ?? "" } });
      return;
    }
    setError(problemMessage(t, problem));
    setFields(fieldErrors(t, problem));
  }

  const info = link.data;
  const invalid = token === "" || info === null || link.isError;
  const title = !info ? t("setPassword.resetTitle") : info.purpose === "invite" ? t("setPassword.inviteTitle", { organisation: info.organisation_name }) : t("setPassword.resetTitle");
  return (
    <AuthLayout
      aside={
        <>
          <h1 className="auth__display">{title}</h1>
          {info ? (
            <p className="auth__lede">
              {info.purpose === "invite"
                ? t("setPassword.inviteLede", { name: info.full_name })
                : t("setPassword.resetLede", { email: info.email, organisation: info.organisation_name })}
            </p>
          ) : null}
        </>
      }
    >
      {invalid ? (
        <>
          <Alert tone="info">{t("setPassword.invalid")}</Alert>
          <p className="auth__switch">
            <Link to="/forgot-password">{t("login.forgot")}</Link>
          </p>
        </>
      ) : !info ? (
        <p className="muted">{t("common.loading")}</p>
      ) : (
        <>
          {error ? <Alert tone="error">{error}</Alert> : null}
          <form onSubmit={onSubmit} noValidate>
            {/* Lets password managers save the new password against the right account. */}
            <input type="email" name="username" autoComplete="username" value={info.email} readOnly hidden />
            <PasswordField label={t("setPassword.password")} hint={t("register.passwordHint")} name="password" autoComplete="new-password"
              value={password} onChange={(e) => setPassword(e.target.value)} error={fields.password} required />
            <PasswordField label={t("setPassword.confirm")} name="confirm" autoComplete="new-password"
              value={confirm} onChange={(e) => setConfirm(e.target.value)} error={fields.confirm} required />
            <Button type="submit" busy={busy} className="auth__submit">
              {t("setPassword.submit")}
            </Button>
          </form>
        </>
      )}
    </AuthLayout>
  );
}
