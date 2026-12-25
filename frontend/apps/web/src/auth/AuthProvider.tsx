import type { Role, Session } from "@ringi/api-client";
import { useQueryClient } from "@tanstack/react-query";
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

import { api, refreshTokens, setSessionLostHandler, storeTokens } from "../api/client";
import { tokenStore } from "./tokenStore";
import { disablePush } from "../pwa/push";
import { setOrganisationPalette } from "../theme";

type Status = "loading" | "anonymous" | "authenticated";

export interface LoginInput {
  /** Omitted when the server infers the organisation from the address. */
  tenant?: string;
  email: string;
  password: string;
}

interface AuthState {
  status: Status;
  session: Session | null;
  hasRole: (...roles: Role[]) => boolean;
  login: (input: LoginInput) => Promise<void>;
  /** Finishes single sign-on with the one-time code from the callback. */
  completeSso: (code: string) => Promise<void>;
  logout: () => Promise<void>;
}

const AuthContext = createContext<AuthState | null>(null);

async function fetchSession(): Promise<Session | null> {
  const { data } = await api.GET("/auth/session");
  return data ?? null;
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();
  const [status, setStatus] = useState<Status>("loading");
  const [session, setSession] = useState<Session | null>(null);

  const reset = useCallback(() => {
    tokenStore.clear();
    setSession(null);
    setStatus("anonymous");
    queryClient.clear();
  }, [queryClient]);

  // Follow the organisation's default palette, unless this device chose another.
  const orgPalette = session?.tenant.palette;
  useEffect(() => {
    if (orgPalette) setOrganisationPalette(orgPalette);
  }, [orgPalette]);

  useEffect(() => {
    setSessionLostHandler(reset);
    let cancelled = false;
    (async () => {
      const ok = tokenStore.hasSession() ? await refreshTokens() : false;
      const s = ok ? await fetchSession() : null;
      if (cancelled) return;
      setSession(s);
      setStatus(s ? "authenticated" : "anonymous");
    })();
    return () => {
      cancelled = true;
    };
  }, [reset]);

  const login = useCallback(async (input: LoginInput) => {
    const { data, error } = await api.POST("/auth/login", { body: { ...input, cookie_only: true } });
    if (!data) throw error;
    storeTokens(data);
    const s = await fetchSession();
    if (!s) throw new Error("session unavailable after login");
    setSession(s);
    setStatus("authenticated");
  }, []);

  const completeSso = useCallback(async (code: string) => {
    // The browser sends the ringi_sso cookie that proves it started this sign-in.
    const { data, error } = await api.POST("/auth/sso/exchange", { body: { token: code } });
    if (!data) throw error;
    storeTokens(data);
    const s = await fetchSession();
    if (!s) throw new Error("session unavailable after sign-on");
    setSession(s);
    setStatus("authenticated");
  }, []);

  const logout = useCallback(async () => {
    await disablePush().catch(() => undefined);
    // The server revokes the session named by the cookie and clears it.
    await api.POST("/auth/logout", {}).catch(() => undefined);
    reset();
  }, [reset]);

  const value = useMemo<AuthState>(
    () => ({
      status,
      session,
      hasRole: (...roles) => !!session && roles.some((r) => session.roles.includes(r)),
      login,
      completeSso,
      logout,
    }),
    [status, session, login, completeSso, logout],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

// eslint-disable-next-line react-refresh/only-export-components
export function useAuth(): AuthState {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth must be used inside AuthProvider");
  return ctx;
}
