import { createRingiClient, type TokenPair } from "@ringi/api-client";

import { tokenStore } from "../auth/tokenStore";

let refreshing: Promise<boolean> | null = null;
let onSessionLost: () => void = () => {};

/** Registers the callback run when a refresh fails (session ended). */
export function setSessionLostHandler(fn: () => void) {
  onSessionLost = fn;
}

export function storeTokens(pair: TokenPair) {
  // The refresh token arrives as an HttpOnly cookie; the body copy is for
  // non-browser clients and is deliberately not kept.
  tokenStore.setAccess(pair.access_token);
  tokenStore.setSignedIn(true);
}

/**
 * Exchanges the refresh cookie for a new pair. Concurrent callers share one
 * request, because refresh tokens are single use.
 */
export function refreshTokens(): Promise<boolean> {
  refreshing ??= (async () => {
    if (!tokenStore.hasSession()) return false;
    try {
      const { data } = await api.POST("/auth/refresh", {});
      if (!data) {
        tokenStore.clear();
        onSessionLost();
        return false;
      }
      storeTokens(data);
      return true;
    } catch {
      return false;
    }
  })().finally(() => {
    refreshing = null;
  });
  return refreshing;
}

// The API is served from the same origin (Vite proxy in development, the web
// container's reverse proxy in production). An absolute URL is required by the
// Fetch Request constructor outside a browser page (e.g. in tests).
export const baseUrl = new URL(import.meta.env.VITE_API_BASE_URL ?? "/api/v1", window.location.origin).toString().replace(/\/$/, "");

export const api = createRingiClient({
  baseUrl,
  getAccessToken: tokenStore.getAccess,
  onUnauthorized: refreshTokens,
});
