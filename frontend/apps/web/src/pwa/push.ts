import { api } from "../api/client";
import { idempotencyKey, unwrap } from "../api/query";

export type PushState = "unsupported" | "server-off" | "blocked" | "off" | "on";

export function pushSupported(): boolean {
  return typeof window !== "undefined" && "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;
}

function keyBytes(base64url: string): Uint8Array<ArrayBuffer> {
  const pad = "=".repeat((4 - (base64url.length % 4)) % 4);
  const raw = atob((base64url + pad).replace(/-/g, "+").replace(/_/g, "/"));
  const out = new Uint8Array(new ArrayBuffer(raw.length));
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

async function registration(): Promise<ServiceWorkerRegistration | undefined> {
  return navigator.serviceWorker.getRegistration();
}

/** Works out whether this device gets push notifications. */
export async function pushState(): Promise<PushState> {
  if (!pushSupported()) return "unsupported";
  const cfg = await unwrap(api.GET("/push/config"));
  if (!cfg.enabled) return "server-off";
  if (Notification.permission === "denied") return "blocked";
  const reg = await registration();
  const sub = await reg?.pushManager.getSubscription();
  return sub ? "on" : "off";
}

/** Asks permission, subscribes this browser and registers it with the server. */
export async function enablePush(): Promise<PushState> {
  const cfg = await unwrap(api.GET("/push/config"));
  if (!cfg.enabled || !cfg.public_key) return "server-off";
  const permission = await Notification.requestPermission();
  if (permission !== "granted") return permission === "denied" ? "blocked" : "off";
  const reg = (await registration()) ?? (await navigator.serviceWorker.register("/sw.js"));
  await navigator.serviceWorker.ready;
  const sub = (await reg.pushManager.getSubscription()) ?? (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(cfg.public_key) }));
  const json = sub.toJSON();
  await unwrap(
    api.POST("/me/push-subscriptions", {
      params: { header: { "Idempotency-Key": idempotencyKey() } },
      body: { endpoint: sub.endpoint, keys: { p256dh: json.keys?.p256dh ?? "", auth: json.keys?.auth ?? "" } },
    }),
  );
  return "on";
}

/**
 * Stops push to this browser. Called on sign-out too, so the next person on a
 * shared device doesn't receive the previous person's notifications.
 */
export async function disablePush(): Promise<void> {
  if (!pushSupported()) return;
  const sub = await (await registration())?.pushManager.getSubscription();
  if (!sub) return;
  await api.DELETE("/me/push-subscriptions", { params: { query: { endpoint: sub.endpoint } } }).catch(() => undefined);
  await sub.unsubscribe().catch(() => false);
}
