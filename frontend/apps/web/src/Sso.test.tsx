import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router";
import { vi } from "vitest";

import { AuthProvider } from "./auth/AuthProvider";
import { tokenStore } from "./auth/tokenStore";
import { routes } from "./router";
import { json, mockApi, renderAt, session, tokens } from "./test/helpers";

function renderAnon(path: string) {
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

const org = (sso?: { label: string; required: boolean }) => () => json({ slug: "acme", name: "Acme", implied: false, sso });

describe("single sign-on on the sign-in page", () => {
  it("offers the provider first and still allows a password", async () => {
    const assign = vi.fn();
    vi.stubGlobal("location", { ...window.location, assign, origin: window.location.origin });
    mockApi({ "GET /auth/organisation": org({ label: "Google", required: false }) });
    renderAnon("/login/acme");
    const button = await screen.findByRole("button", { name: "Continue with Google" });
    expect(screen.getByLabelText("Password")).toBeInTheDocument();
    await userEvent.setup().click(button);
    expect(assign).toHaveBeenCalledWith(expect.stringMatching(/\/api\/v1\/auth\/sso\/acme\/start$/));
  });

  it("folds the password form away when sign-on is required", async () => {
    mockApi({ "GET /auth/organisation": org({ label: "Microsoft", required: true }) });
    renderAnon("/login/acme");
    expect(await screen.findByRole("button", { name: "Continue with Microsoft" })).toBeInTheDocument();
    expect(screen.queryByLabelText("Password")).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Forgot your password?" })).not.toBeInTheDocument();
    await userEvent.setup().click(screen.getByRole("button", { name: /Organisation admin\? Sign in with a password/ }));
    expect(screen.getByLabelText("Password")).toBeInTheDocument();
  });

  it("shows no provider button when sign-on is off", async () => {
    mockApi({ "GET /auth/organisation": org() });
    renderAnon("/login/acme");
    expect(await screen.findByLabelText("Password")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Continue with/ })).not.toBeInTheDocument();
  });

  it("explains why a sign-on came back", async () => {
    mockApi({ "GET /auth/organisation": org({ label: "Google", required: false }) });
    renderAnon("/login/acme?sso_error=sso_no_account");
    expect(await screen.findByText(/There's no Ringi account for that sign-in/)).toBeInTheDocument();
  });

  it("ignores unknown error codes in the address", async () => {
    mockApi({ "GET /auth/organisation": org({ label: "Google", required: false }) });
    renderAnon("/login/acme?sso_error=<b>hi</b>");
    await screen.findByRole("button", { name: "Continue with Google" });
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
});

describe("finishing single sign-on", () => {
  it("exchanges the one-time code and signs in", async () => {
    let sent: unknown;
    mockApi({
      "POST /auth/sso/exchange": async (req) => {
        sent = await req.json();
        return json({ ...tokens, refresh_token: undefined });
      },
      "GET /auth/session": (req) => (req.headers.get("Authorization") === "Bearer a" ? json(session(["employee"])) : json({}, 401)),
    });
    const router = renderAnon("/sso/complete?code=one-time");
    expect(await screen.findByRole("heading", { name: "Welcome, Leo Lead" })).toBeInTheDocument();
    expect(sent).toEqual({ token: "one-time" });
    expect(router.state.location.pathname).toBe("/");
    expect(tokenStore.hasSession()).toBe(true);
  });

  it("explains an expired code and links back to sign-in", async () => {
    mockApi({
      "POST /auth/sso/exchange": () => json({ type: "/problems/invalid_sso_code", title: "x", status: 400, code: "invalid_sso_code" }, 400),
    });
    renderAnon("/sso/complete?code=stale");
    expect(await screen.findByText("This sign-in has expired. Please start again.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Back to sign-in" })).toBeInTheDocument();
  });
});

describe("single sign-on settings", () => {
  const settings = {
    mode: "off", label: "", issuer: "", client_id: "", client_secret_set: false, allowed_domains: [],
    redirect_uri: "https://hr.acme.test/api/v1/auth/sso/acme/callback",
  };

  it("shows the redirect URI and saves without resending a kept secret", async () => {
    const bodies: Record<string, unknown>[] = [];
    mockApi({
      "POST /auth/refresh": () => json(tokens),
      "GET /auth/session": () => json(session(["tenant_admin"])),
      "GET /organisation/sso": () => json({ ...settings, mode: "optional", label: "Google", issuer: "https://accounts.google.com", client_id: "cid", client_secret_set: true, allowed_domains: ["acme.test"] }),
      "PUT /organisation/sso": async (req) => {
        const b = (await req.json()) as Record<string, unknown>;
        bodies.push(b);
        return json({ ...settings, ...b, client_secret_set: true, updated_at: "2026-12-25T10:00:00Z" });
      },
    });
    renderAt("/admin/sso");
    expect(await screen.findByText(settings.redirect_uri)).toBeInTheDocument();
    expect(screen.getByText(/A secret is saved/)).toBeInTheDocument();
    const user = userEvent.setup();
    await user.click(screen.getByRole("radio", { name: /Required/ }));
    expect(screen.getByText(/Admins keep their password/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("Saved. Single sign-on is now required.")).toBeInTheDocument();
    expect(bodies[0]).toEqual({ mode: "required", label: "Google", issuer: "https://accounts.google.com", client_id: "cid", allowed_domains: ["acme.test"] });
  });

  it("is only for tenant admins", async () => {
    mockApi({
      "POST /auth/refresh": () => json(tokens),
      "GET /auth/session": () => json(session(["hr_admin"])),
    });
    renderAt("/admin/sso");
    expect(await screen.findByRole("heading", { name: "Page not found" })).toBeInTheDocument();
  });
});
