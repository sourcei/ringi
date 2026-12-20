import type { Schemas } from "@ringi/api-client";
import { Alert, Button, Tag, TextField } from "@ringi/ui";
import { useInfiniteQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";

import { api } from "../../api/client";
import { fieldErrors, problemMessage } from "../../api/errors";
import { idempotencyKey, unwrap } from "../../api/query";

type Invite = Schemas["OrganisationInviteAdmin"];

const TONE = { pending: "warning", used: "positive", expired: "neutral", revoked: "neutral" } as const;

/** Platform admins invite companies to set up their organisation. */
export function OrganisationsPage() {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const date = (iso: string) => new Intl.DateTimeFormat(i18n.language, { dateStyle: "medium" }).format(new Date(iso));
  const [email, setEmail] = useState("");
  const [copied, setCopied] = useState(false);

  const list = useInfiniteQuery({
    queryKey: ["organisation-invites"],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => unwrap(api.GET("/platform/organisation-invites", { params: { query: { cursor: pageParam, limit: 30 } } })),
    getNextPageParam: (last) => last.next_cursor,
  });
  const create = useMutation({
    mutationFn: () =>
      unwrap(
        api.POST("/platform/organisation-invites", {
          params: { header: { "Idempotency-Key": idempotencyKey() } },
          body: { email: email.trim() },
        }),
      ),
    onSuccess: () => {
      setEmail("");
      setCopied(false);
      void qc.invalidateQueries({ queryKey: ["organisation-invites"] });
    },
  });
  const revoke = useMutation({
    mutationFn: (id: string) =>
      unwrap(api.POST("/platform/organisation-invites/{id}/revoke", { params: { path: { id }, header: { "Idempotency-Key": idempotencyKey() } } })),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["organisation-invites"] }),
  });

  const items: Invite[] = list.data?.pages.flatMap((p) => p.items) ?? [];
  const made = create.data;
  return (
    <section aria-labelledby="orgs-title">
      <h1 id="orgs-title" className="page-title">
        {t("organisations.title")}
      </h1>
      <p className="muted">{t("organisations.lede")}</p>

      <form
        className="panel"
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          create.mutate();
        }}
        noValidate
      >
        <TextField label={t("organisations.email")} type="email" autoComplete="off" value={email}
          onChange={(e) => setEmail(e.target.value)} error={fieldErrors(t, create.error).email} required />
        {create.isError && !fieldErrors(t, create.error).email && <Alert tone="error">{problemMessage(t, create.error)}</Alert>}
        <Button type="submit" busy={create.isPending}>
          {t("organisations.invite")}
        </Button>
      </form>

      {made && (
        <div className="panel" role="status">
          <h2 className="section-title">{t("organisations.linkTitle", { email: made.invite.email })}</h2>
          <p>{t("organisations.linkHelp", { date: date(made.invite.expires_at) })}</p>
          <p>
            <code className="invite-link">{made.link}</code>
          </p>
          <Button
            variant="secondary"
            onClick={() => {
              void navigator.clipboard?.writeText(made.link).then(() => setCopied(true));
            }}
          >
            {copied ? t("organisations.copied") : t("organisations.copy")}
          </Button>
        </div>
      )}

      <h2 className="section-title">{t("organisations.listTitle")}</h2>
      {list.isError && <Alert tone="error">{problemMessage(t, list.error)}</Alert>}
      {revoke.isError && <Alert tone="error">{problemMessage(t, revoke.error)}</Alert>}
      {list.isSuccess && items.length === 0 && <p className="empty">{t("organisations.empty")}</p>}
      <ul className="invite-list">
        {items.map((inv) => (
          <li key={inv.id} className="invite-list__item">
            <div>
              <strong>{inv.email}</strong> <Tag tone={TONE[inv.status]}>{t(`organisations.status.${inv.status}`)}</Tag>
              <p className="muted">
                {inv.status === "used" && inv.used_at
                  ? t("organisations.used", { date: date(inv.used_at) })
                  : inv.status === "pending"
                    ? t("organisations.expires", { date: date(inv.expires_at) })
                    : t("organisations.created", { date: date(inv.created_at) })}
              </p>
            </div>
            {inv.status === "pending" && (
              <Button variant="secondary" aria-label={t("organisations.revokeNamed", { email: inv.email })}
                busy={revoke.isPending && revoke.variables === inv.id} onClick={() => revoke.mutate(inv.id)}>
                {t("organisations.revoke")}
              </Button>
            )}
          </li>
        ))}
      </ul>
      {list.hasNextPage && (
        <Button variant="secondary" busy={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
          {t("common.loadMore")}
        </Button>
      )}
    </section>
  );
}
