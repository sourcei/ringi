import type { Schemas } from "@ringi/api-client";
import { Alert, Button, TextField } from "@ringi/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useId, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { unwrap } from "../../api/query";
import { formatDate } from "../../i18n/format";

type Settings = Schemas["SsoSettings"];
type Mode = Schemas["SsoMode"];

const MODES: Mode[] = ["off", "optional", "required"];

/** Single sign-on with the organisation's own identity provider (tenant admins). */
export function SsoSettingsPage() {
  const { t } = useTranslation();
  const current = useQuery({ queryKey: ["sso-settings"], queryFn: () => unwrap(api.GET("/organisation/sso")) });
  return (
    <section aria-labelledby="sso-title">
      <p className="breadcrumb">
        <Link to="/admin">{t("admin.title")}</Link>
      </p>
      <h1 id="sso-title" className="page-title">
        {t("ssoAdmin.title")}
      </h1>
      <p className="lede">{t("ssoAdmin.lede")}</p>
      {current.isError ? <Alert tone="error">{problemMessage(t, current.error)}</Alert> : null}
      {current.data ? (
        <>
          <ProviderSetup redirectUri={current.data.redirect_uri} />
          <SsoForm settings={current.data} />
        </>
      ) : null}
    </section>
  );
}

/** What to register at the provider before filling in the form. */
function ProviderSetup({ redirectUri }: { redirectUri: string }) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);
  return (
    <section aria-labelledby="sso-provider" className="panel">
      <h2 id="sso-provider" className="section-title">
        {t("ssoAdmin.providerTitle")}
      </h2>
      <p className="muted">{t("ssoAdmin.providerHelp")}</p>
      <p>
        <code className="invite-link">{redirectUri}</code>
      </p>
      <Button variant="secondary" onClick={() => void navigator.clipboard?.writeText(redirectUri).then(() => setCopied(true))}>
        {copied ? t("organisations.copied") : t("ssoAdmin.copyRedirect")}
      </Button>
      <ul className="sso-providers muted">
        <li>{t("ssoAdmin.hintGoogle")}</li>
        <li>{t("ssoAdmin.hintMicrosoft")}</li>
        <li>{t("ssoAdmin.hintOther")}</li>
      </ul>
    </section>
  );
}

function SsoForm({ settings }: { settings: Settings }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const modeName = useId();
  const [mode, setMode] = useState<Mode>(settings.mode);
  const [label, setLabel] = useState(settings.label);
  const [issuer, setIssuer] = useState(settings.issuer);
  const [clientId, setClientId] = useState(settings.client_id);
  const [secret, setSecret] = useState("");
  const [domains, setDomains] = useState(settings.allowed_domains.join(", "));

  const save = useMutation({
    mutationFn: () =>
      unwrap(
        api.PUT("/organisation/sso", {
          body: {
            mode,
            label: label.trim(),
            issuer: issuer.trim(),
            client_id: clientId.trim(),
            client_secret: secret.trim() || undefined,
            allowed_domains: domains
              .split(/[\s,]+/)
              .map((d) => d.trim())
              .filter(Boolean),
          },
        }),
      ),
    onSuccess: (data) => {
      // Show what the server kept (trimmed, normalised).
      setLabel(data.label);
      setIssuer(data.issuer);
      setClientId(data.client_id);
      setDomains(data.allowed_domains.join(", "));
      setSecret("");
      queryClient.setQueryData(["sso-settings"], data);
      void queryClient.invalidateQueries({ queryKey: ["signin-organisation"] });
    },
  });
  const errs = save.isError ? fieldErrors(t, save.error) : {};

  function onSubmit(e: FormEvent) {
    e.preventDefault();
    save.mutate();
  }

  return (
    <section aria-labelledby="sso-settings" className="panel">
      <h2 id="sso-settings" className="section-title">
        {t("ssoAdmin.settingsTitle")}
      </h2>
      <form onSubmit={onSubmit} noValidate className="form form--narrow">
        <fieldset className="choice-cards" disabled={save.isPending}>
          <legend className="theme-switch__legend">{t("ssoAdmin.mode")}</legend>
          <div className="choice-cards__options">
            {MODES.map((m) => (
              <label key={m} className="choice-cards__option">
                <input type="radio" name={modeName} value={m} checked={mode === m} onChange={() => setMode(m)} />
                <span className="choice-cards__label">{t(`ssoAdmin.modes.${m}`)}</span>
                <span className="choice-cards__hint">{t(`ssoAdmin.modeHints.${m}`)}</span>
              </label>
            ))}
          </div>
        </fieldset>
        {mode === "required" ? <Alert tone="info">{t("ssoAdmin.requiredNote")}</Alert> : null}

        <TextField
          label={t("ssoAdmin.label")}
          hint={t("ssoAdmin.labelHint")}
          value={label}
          maxLength={40}
          onChange={(e) => setLabel(e.target.value)}
          error={errs.label}
        />
        <TextField
          label={t("ssoAdmin.issuer")}
          hint={t("ssoAdmin.issuerHint")}
          type="url"
          inputMode="url"
          autoComplete="off"
          spellCheck={false}
          value={issuer}
          onChange={(e) => setIssuer(e.target.value)}
          error={errs.issuer}
        />
        <TextField
          label={t("ssoAdmin.clientId")}
          autoComplete="off"
          spellCheck={false}
          value={clientId}
          onChange={(e) => setClientId(e.target.value)}
          error={errs.client_id}
        />
        <TextField
          label={t("ssoAdmin.clientSecret")}
          hint={settings.client_secret_set ? t("ssoAdmin.clientSecretKept") : t("ssoAdmin.clientSecretHint")}
          type="password"
          autoComplete="new-password"
          value={secret}
          onChange={(e) => setSecret(e.target.value)}
          error={errs.client_secret}
        />
        <TextField
          label={t("ssoAdmin.domains")}
          hint={t("ssoAdmin.domainsHint")}
          autoComplete="off"
          spellCheck={false}
          value={domains}
          onChange={(e) => setDomains(e.target.value)}
          error={errs.allowed_domains}
        />
        {save.isError && Object.keys(errs).length === 0 ? <Alert tone="error">{problemMessage(t, save.error)}</Alert> : null}
        <div className="form__actions">
          <Button type="submit" busy={save.isPending}>
            {t("ssoAdmin.save")}
          </Button>
        </div>
        <p role="status" className="muted">
          {save.isSuccess
            ? t(`ssoAdmin.saved.${save.data.mode}`)
            : settings.updated_at
              ? t("ssoAdmin.lastChanged", { date: formatDate(settings.updated_at.slice(0, 10)) })
              : null}
        </p>
      </form>
    </section>
  );
}
