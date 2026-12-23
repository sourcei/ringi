import type { Schemas } from "@ringi/api-client";
import { Alert, Button } from "@ringi/ui";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { api } from "../api/client";
import { problemMessage } from "../api/errors";
import { unwrap } from "../api/query";
import { formatDateTime } from "../i18n/format";
import { requestTypeInline } from "./approvals/labels";
import { disablePush, enablePush, pushState, type PushState } from "../pwa/push";

const KINDS = ["approval.task_assigned", "approval.escalated", "approval.delegated", "approval.approved", "approval.rejected", "leave.cancelled"] as const;
type Kind = (typeof KINDS)[number];
const isKind = (k: string): k is Kind => (KINDS as readonly string[]).includes(k);

export function NotificationText({ n }: { n: Schemas["Notification"] }) {
  const { t } = useTranslation();
  if (!isKind(n.kind)) return <>{n.kind}</>;
  return <>{t(`notifications.kind.${n.kind}`, { name: n.data.employee_name, type: requestTypeInline(t, n.data.request_type ?? "") })}</>;
}

export function NotificationsPage() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const list = useInfiniteQuery({
    queryKey: ["notifications", "list"],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => unwrap(api.GET("/notifications", { params: { query: { cursor: pageParam, limit: 30 } } })),
    getNextPageParam: (last) => last.next_cursor,
  });
  const refresh = () => void qc.invalidateQueries({ queryKey: ["notifications"] });
  const readAll = useMutation({ mutationFn: () => unwrap(api.POST("/notifications/read-all")), onSuccess: refresh });
  const read = useMutation({
    mutationFn: (id: string) => unwrap(api.POST("/notifications/{id}/read", { params: { path: { id } } })),
    onSuccess: refresh,
  });
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  const unread = list.data?.pages[0]?.unread_count ?? 0;
  return (
    <section aria-labelledby="notes-title">
      <div className="page-head">
        <h1 id="notes-title" className="page-title">
          {t("notifications.title")}
        </h1>
        {unread > 0 && (
          <Button variant="secondary" busy={readAll.isPending} onClick={() => readAll.mutate()}>
            {t("notifications.markAllRead")}
          </Button>
        )}
      </div>
      {list.isError && <Alert tone="error">{problemMessage(t, list.error)}</Alert>}
      {list.isSuccess && items.length === 0 && <p className="empty">{t("notifications.empty")}</p>}
      <ul className="notice-list">
        {items.map((n) => (
          <li key={n.id} className={n.read ? "notice" : "notice notice--unread"}>
            {n.link ? (
              <Link to={n.link} onClick={() => !n.read && read.mutate(n.id)}>
                <NotificationText n={n} />
              </Link>
            ) : (
              <NotificationText n={n} />
            )}
            {n.data.comment && <q className="notice__comment">{n.data.comment}</q>}
            <span className="muted notice__when">{formatDateTime(n.created_at)}</span>
          </li>
        ))}
      </ul>
      {list.hasNextPage && (
        <Button variant="secondary" busy={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
          {t("common.loadMore")}
        </Button>
      )}
      <Preferences />
    </section>
  );
}

function Preferences() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const prefs = useQuery({ queryKey: ["notification-preferences"], queryFn: () => unwrap(api.GET("/me/notification-preferences")) });
  const save = useMutation({
    mutationFn: (items: Schemas["NotificationPreference"][]) => unwrap(api.PUT("/me/notification-preferences", { body: { items } })),
    onSuccess: (data) => qc.setQueryData(["notification-preferences"], data),
  });
  const device = useQuery({ queryKey: ["push-state"], queryFn: pushState, staleTime: Infinity });
  const showPush = device.data !== undefined && device.data !== "unsupported" && device.data !== "server-off";
  const items = prefs.data?.items.filter((p) => isKind(p.kind)) ?? [];
  return (
    <section aria-labelledby="prefs-title" className="prefs">
      <h2 id="prefs-title">{t("notifications.prefsTitle")}</h2>
      <p className="muted">{t("notifications.prefsLede")}</p>
      {showPush && <DevicePush state={device.data} />}
      {save.isError && <Alert tone="error">{problemMessage(t, save.error)}</Alert>}
      <table className="prefs__table">
        <caption className="hx-visually-hidden">{t("notifications.prefsTitle")}</caption>
        <thead>
          <tr>
            <th scope="col">{t("notifications.prefKind")}</th>
            <th scope="col">{t("notifications.channelEmail")}</th>
            {showPush && <th scope="col">{t("notifications.channelPush")}</th>}
          </tr>
        </thead>
        <tbody>
          {items.map((p) => {
            const label = t(`notifications.pref.${p.kind as Kind}`);
            return (
              <tr key={p.kind}>
                <th scope="row">{label}</th>
                <td>
                  <input
                    type="checkbox"
                    className="hx-check__box"
                    aria-label={t("notifications.emailFor", { kind: label })}
                    checked={p.email}
                    disabled={save.isPending}
                    onChange={(e) => save.mutate([{ kind: p.kind, email: e.target.checked, push: p.push }])}
                  />
                </td>
                {showPush && (
                  <td>
                    <input
                      type="checkbox"
                      className="hx-check__box"
                      aria-label={t("notifications.pushFor", { kind: label })}
                      checked={p.push ?? true}
                      disabled={save.isPending}
                      onChange={(e) => save.mutate([{ kind: p.kind, email: p.email, push: e.target.checked }])}
                    />
                  </td>
                )}
              </tr>
            );
          })}
        </tbody>
      </table>
    </section>
  );
}

function DevicePush({ state }: { state: PushState }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const toggle = useMutation({
    mutationFn: async () => (state === "on" ? disablePush().then(() => "off" as PushState) : enablePush()),
    onSuccess: (next) => qc.setQueryData(["push-state"], next),
  });
  return (
    <div className="device-push">
      <p>
        {state === "on" && t("notifications.deviceOn")}
        {state === "off" && t("notifications.deviceOff")}
        {state === "blocked" && t("notifications.deviceBlocked")}
      </p>
      {state !== "blocked" && (
        <Button variant={state === "on" ? "ghost" : "primary"} busy={toggle.isPending} onClick={() => toggle.mutate()}>
          {state === "on" ? t("notifications.deviceTurnOff") : t("notifications.deviceTurnOn")}
        </Button>
      )}
      {toggle.isError && <Alert tone="error">{problemMessage(t, toggle.error)}</Alert>}
    </div>
  );
}
