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

const defaultTimeZone = Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

export function RegisterPage() {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const invite = fragmentParam(useLocation().hash, "invite");
  const lookup = useQuery({
    queryKey: ["organisation-invite", invite],
    enabled: invite !== "",
    retry: false,
    queryFn: async () => {
      const { data } = await api.POST("/auth/organisation-invites/lookup", { body: { token: invite } });
      return data ?? null;
    },
  });
  const [form, setForm] = useState({ name: "", slug: "", timeZone: defaultTimeZone, fullName: "", password: "" });
  const [error, setError] = useState<string | null>(null);
  const [fields, setFields] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  // One key per form submission attempt, so a retried request is not applied twice.
  const [idempotencyKey, setIdempotencyKey] = useState(() => crypto.randomUUID());

  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) => {
    setForm((f) => ({ ...f, [k]: e.target.value }));
    setIdempotencyKey(crypto.randomUUID());
  };

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    setFields({});
    const { data, error: problem } = await api
      .POST("/auth/register", {
        params: { header: { "Idempotency-Key": idempotencyKey } },
        body: {
          tenant: { name: form.name.trim(), slug: form.slug.trim(), time_zone: form.timeZone, locale: i18n.language },
          admin: { full_name: form.fullName.trim(), email: lookup.data?.email ?? "", password: form.password },
          invite_token: invite,
        },
      })
      .catch((err: unknown) => ({ data: undefined, error: err }));
    setBusy(false);
    if (data) {
      navigate("/login", { state: { registered: data.tenant.slug } });
      return;
    }
    setError(problemMessage(t, problem));
    setFields(fieldErrors(t, problem));
  }

  const aside = (
    <>
      <h1 className="auth__display">{t("register.title")}</h1>
      <p className="auth__lede">{t("register.lede")}</p>
    </>
  );
  if (invite === "" || lookup.data === null || lookup.isError) {
    return (
      <AuthLayout aside={aside}>
        <Alert tone="info">{invite === "" ? t("register.inviteOnly") : t("register.inviteInvalid")}</Alert>
        <p className="auth__switch">
          {t("register.haveAccount")} <Link to="/login">{t("register.loginLink")}</Link>
        </p>
      </AuthLayout>
    );
  }
  if (!lookup.data) {
    return <AuthLayout aside={aside}><p className="muted">{t("common.loading")}</p></AuthLayout>;
  }

  return (
    <AuthLayout aside={aside}>
        {error ? <Alert tone="error">{error}</Alert> : null}
        <form onSubmit={onSubmit} noValidate>
          <fieldset className="auth__group">
            <legend>{t("register.orgSection")}</legend>
          <TextField label={t("register.orgName")} name="name" value={form.name} onChange={set("name")} error={fields["tenant.name"]} required />
          <TextField
            label={t("register.slug")}
            hint={t("register.slugHint")}
            name="slug"
            value={form.slug}
            onChange={set("slug")}
            error={fields["tenant.slug"]}
            required
          />
          <TextField label={t("register.timeZone")} name="timeZone" value={form.timeZone} onChange={set("timeZone")} error={fields["tenant.time_zone"]} />
          </fieldset>
          <fieldset className="auth__group">
            <legend>{t("register.adminSection")}</legend>
          <TextField label={t("register.fullName")} name="fullName" autoComplete="name" value={form.fullName} onChange={set("fullName")} error={fields["admin.full_name"]} required />
          <TextField label={t("register.email")} hint={t("register.emailFixed")} name="email" type="email" autoComplete="email" value={lookup.data.email} readOnly error={fields["admin.email"]} />
          <PasswordField
            label={t("register.password")}
            hint={t("register.passwordHint")}
            name="password"
            autoComplete="new-password"
            value={form.password}
            onChange={set("password")}
            error={fields["admin.password"]}
            required
          />
          </fieldset>
          <Button type="submit" busy={busy} className="auth__submit">
            {t("register.submit")}
          </Button>
        </form>
        <p className="auth__switch">
          {t("register.haveAccount")} <Link to="/login">{t("register.loginLink")}</Link>
        </p>
    </AuthLayout>
  );
}
