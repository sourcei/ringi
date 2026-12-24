import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router";
import { vi } from "vitest";

import { AuthProvider } from "./auth/AuthProvider";
import { tokenStore } from "./auth/tokenStore";
import { routes } from "./router";

type Handler = (req: Request) => Response | Promise<Response>;

function json(body: unknown, status = 200, contentType = "application/json") {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": contentType } });
}

function mockApi(handlers: Record<string, Handler>) {
  const fetchMock = vi.fn(async (input: Request) => {
    const path = new URL(input.url).pathname.replace("/api/v1", "");
    const h = handlers[`${input.method} ${path}`];
    return h ? h(input) : json({ type: "/problems/not_found", title: "Not found", status: 404, code: "not_found" }, 404, "application/problem+json");
  });
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

const session = (roles: string[]) => ({
  user: { id: "u1", email: "ana@acme.test", full_name: "Ana Admin", status: "active", created_at: "2026-01-01T00:00:00Z" },
  tenant: { id: "t1", name: "Acme", slug: "acme", time_zone: "UTC", locale: "en", created_at: "2026-01-01T00:00:00Z" },
  roles,
});

const tokens = { access_token: "access", token_type: "Bearer", expires_in: 900, refresh_token: "refresh", refresh_expires_in: 3600 };

function renderApp(path = "/") {
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(
    <QueryClientProvider client={new QueryClient()}>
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

describe("app shell", () => {
  it("redirects anonymous users to sign in", async () => {
    mockApi({});
    const router = renderApp("/");
    expect(await screen.findByRole("heading", { name: "Sign in" })).toBeInTheDocument();
    expect(router.state.location.pathname).toBe("/login");
  });

  it("signs in and shows role-based navigation", async () => {
    const fetchMock = mockApi({
      "POST /auth/login": () => json(tokens),
      "GET /auth/session": (req) =>
        req.headers.get("Authorization") === "Bearer access" ? json(session(["tenant_admin"])) : json({}, 401),
    });
    renderApp("/");
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText(/^Organisation identifier/), "acme");
    await user.type(screen.getByLabelText("Email"), "ana@acme.test");
    await user.type(screen.getByLabelText("Password"), "a-long-password");
    await user.click(screen.getByRole("button", { name: "Sign in" }));

    expect(await screen.findByRole("heading", { name: "Welcome, Ana Admin" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Admin console" })).toBeInTheDocument();
    // The refresh token stays in the HttpOnly cookie, never in storage.
    expect(tokenStore.hasSession()).toBe(true);
    expect(JSON.stringify({ ...localStorage })).not.toContain("refresh");

    const loginReq = fetchMock.mock.calls.map(([r]) => r).find((r) => r.url.endsWith("/auth/login"))!;
    expect(loginReq.headers.get("Authorization")).toBeNull();
    // The refresh token must come back only in the HttpOnly cookie.
    expect(await loginReq.clone().json()).toMatchObject({ cookie_only: true });
  });

  it("shows a translated error for bad credentials", async () => {
    mockApi({
      "POST /auth/login": () =>
        json({ type: "/problems/invalid_credentials", title: "Bad", status: 401, code: "invalid_credentials" }, 401, "application/problem+json"),
    });
    renderApp("/login");
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText(/^Organisation identifier/), "acme");
    await user.type(screen.getByLabelText("Email"), "ana@acme.test");
    await user.type(screen.getByLabelText("Password"), "wrong");
    await user.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Email or password is incorrect.");
  });

  it("restores a session from the refresh cookie and hides admin pages from employees", async () => {
    tokenStore.setSignedIn(true);
    mockApi({
      "POST /auth/refresh": () => json(tokens),
      "GET /auth/session": () => json(session(["employee"])),
    });
    renderApp("/admin");
    expect(await screen.findByRole("heading", { name: "Page not found" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Admin console" })).not.toBeInTheDocument();
  });

  it("refreshes once and retries when the access token has expired", async () => {
    let sessionCalls = 0;
    tokenStore.setSignedIn(true);
    mockApi({
      "POST /auth/refresh": () => json({ ...tokens, access_token: `access-${sessionCalls}` }),
      "GET /auth/session": () => {
        sessionCalls++;
        return sessionCalls === 1 ? json({ status: 401, title: "x", type: "x" }, 401) : json(session(["employee"]));
      },
    });
    renderApp("/");
    expect(await screen.findByRole("heading", { name: "Welcome, Ana Admin" })).toBeInTheDocument();
    expect(sessionCalls).toBe(2);
  });
});

describe("version", () => {
  it("shows the server's version on the sign-in page, without a source link", async () => {
    mockApi({
      "POST /auth/refresh": () => json({ type: "/problems/unauthorized", title: "Unauthorized", status: 401, code: "unauthorized" }, 401),
      "GET /auth/organisation": () => json({ slug: "acme", name: "Acme Ltd", implied: true }),
      "GET /about": () => json({ version: "v1.0.0", source_url: "https://git.example.com/acme/ringi" }),
    });
    renderApp("/login");
    expect(await screen.findByText("Ringi v1.0.0")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /source code/i })).not.toBeInTheDocument();
  });
});

describe("finding the organisation at sign-in", () => {
  const signedIn = {
    "POST /auth/login": () => json(tokens),
    "GET /auth/session": () => json(session(["employee"])),
    "GET /notifications": () => json({ items: [], unread_count: 0 }),
  };
  afterEach(() => localStorage.clear());

  it("doesn't ask when the address or server implies the organisation", async () => {
    let sent: Record<string, unknown> | undefined;
    mockApi({
      ...signedIn,
      "GET /auth/organisation": () => json({ slug: "acme", name: "Acme Ltd", implied: true }),
      "POST /auth/login": async (req) => {
        sent = (await req.json()) as Record<string, unknown>;
        return json(tokens);
      },
    });
    renderApp("/login");
    expect(await screen.findByRole("heading", { name: "Sign in to Acme Ltd" })).toBeInTheDocument();
    expect(screen.queryByLabelText(/^Organisation identifier/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Not your organisation?" })).not.toBeInTheDocument();
    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Email"), "ana@acme.test");
    await user.type(screen.getByLabelText("Password"), "secret-password");
    await user.click(screen.getByRole("button", { name: "Sign in" }));
    await screen.findByRole("heading", { name: /Ana Admin/ });
    expect(sent?.tenant).toBeUndefined();
  });

  it("uses the organisation's sign-in link and remembers it on this device", async () => {
    let sent: Record<string, unknown> | undefined;
    mockApi({
      ...signedIn,
      "GET /auth/organisation": (req) =>
        new URL(req.url).searchParams.get("slug") === "acme"
          ? json({ slug: "acme", name: "Acme Ltd", implied: false })
          : json({ type: "/problems/not_found", title: "Not found", status: 404, code: "not_found" }, 404, "application/problem+json"),
      "POST /auth/login": async (req) => {
        sent = (await req.json()) as Record<string, unknown>;
        return json(tokens);
      },
    });
    renderApp("/login/acme");
    expect(await screen.findByRole("heading", { name: "Sign in to Acme Ltd" })).toBeInTheDocument();
    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Email"), "ana@acme.test");
    await user.type(screen.getByLabelText("Password"), "secret-password");
    await user.click(screen.getByRole("button", { name: "Sign in" }));
    await screen.findByRole("heading", { name: /Ana Admin/ });
    expect(sent?.tenant).toBe("acme");
    expect(JSON.parse(localStorage.getItem("ringi.organisation") ?? "{}")).toEqual({ slug: "acme", name: "Acme Ltd" });
  });

  it("starts from the remembered organisation and lets people change it", async () => {
    localStorage.setItem("ringi.organisation", JSON.stringify({ slug: "acme", name: "Acme Ltd" }));
    mockApi({
      "GET /auth/organisation": (req) =>
        new URL(req.url).searchParams.get("slug") === "acme"
          ? json({ slug: "acme", name: "Acme Ltd", implied: false })
          : json({ type: "/problems/not_found", title: "Not found", status: 404, code: "not_found" }, 404, "application/problem+json"),
    });
    renderApp("/login");
    expect(await screen.findByRole("heading", { name: "Sign in to Acme Ltd" })).toBeInTheDocument();
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Not your organisation?" }));
    const box = await screen.findByLabelText(/^Organisation identifier/);
    expect(box).toHaveValue("");
    expect(localStorage.getItem("ringi.organisation")).toBeNull();
  });
});
