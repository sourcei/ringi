import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { vi } from "vitest";

import { AuthProvider } from "../auth/AuthProvider";
import { tokenStore } from "../auth/tokenStore";
import { routes } from "../router";

export type Handler = (req: Request) => Response | Promise<Response>;

export function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" } });
}

export function mockApi(handlers: Record<string, Handler>) {
  const fetchMock = vi.fn(async (input: Request) => {
    const path = new URL(input.url).pathname.replace("/api/v1", "");
    const h = handlers[`${input.method} ${path}`];
    return h ? h(input) : json({ type: "/problems/not_found", title: "Not found", status: 404, code: "not_found" }, 404);
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

export const tokens = { access_token: "a", token_type: "Bearer", expires_in: 900, refresh_token: "r", refresh_expires_in: 3600 };
export const session = (roles: string[]) => ({
  user: { id: "u1", email: "leo@acme.test", full_name: "Leo Lead", status: "active", created_at: "2026-01-01T00:00:00Z" },
  tenant: { id: "t1", name: "Acme", slug: "acme", time_zone: "UTC", locale: "en", created_at: "2026-01-01T00:00:00Z" },
  roles,
});
export const emp = (id: string, first: string, extra: Record<string, unknown> = {}) => ({
  id, employee_code: id.toUpperCase(), first_name: first, last_name: "Test", full_name: `${first} Test`, date_of_joining: "2025-01-06",
  employment_type: "full_time", status: "active", company_id: "c1", created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z", ...extra,
});

export function renderAt(path: string) {
  tokenStore.setSignedIn(true);
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AuthProvider>
        <RouterProvider router={router} />
      </AuthProvider>
    </QueryClientProvider>,
  );
  return router;
}

afterEach(() => {
  vi.unstubAllGlobals();
  tokenStore.clear();
});
