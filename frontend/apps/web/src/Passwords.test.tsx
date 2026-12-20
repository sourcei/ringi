import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router";

import { AuthProvider } from "./auth/AuthProvider";
import { routes } from "./router";
import { emp, json, mockApi, renderAt, session, tokens } from "./test/helpers";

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

describe("invite-only sign-up", () => {
  it("explains that organisations join by invitation", async () => {
    mockApi({});
    renderAnon("/register");
    expect(await screen.findByText(/Organisations join Ringi by invitation/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Create organisation" })).not.toBeInTheDocument();
  });

  it("signs up with the invitation, using the invited email", async () => {
    let sent: Record<string, unknown> | undefined;
    mockApi({
      "POST /auth/organisation-invites/lookup": () => json({ email: "owner@acme.test", expires_at: "2026-12-30T00:00:00Z" }),
      "POST /auth/register": async (req) => {
        sent = (await req.json()) as Record<string, unknown>;
        return json({ tenant: session([]).tenant, user: session([]).user }, 201);
      },
    });
    const router = renderAnon("/register#invite=secret-invite");
    const email = await screen.findByLabelText(/Your work email/);
    expect(email).toHaveValue("owner@acme.test");
    expect(email).toHaveAttribute("readonly");
    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Organisation name"), "Acme");
    await user.type(screen.getByLabelText(/^Identifier/), "acme");
    await user.type(screen.getByLabelText("Your full name"), "Olu Owner");
    await user.type(screen.getByLabelText(/^Password/), "a-long-password-1");
    await user.click(screen.getByRole("button", { name: "Create organisation" }));
    await screen.findByRole("heading", { name: "Sign in" });
    expect(sent).toMatchObject({ invite_token: "secret-invite", admin: { email: "owner@acme.test" } });
    expect(router.state.location.pathname).toBe("/login");
  });
});

describe("password reset", () => {
  it("asks for a reset link without saying whether the account exists", async () => {
    let sent: Record<string, unknown> | undefined;
    mockApi({
      "POST /auth/password-reset": async (req) => {
        sent = (await req.json()) as Record<string, unknown>;
        return new Response(null, { status: 202 });
      },
    });
    renderAnon("/login");
    const user = userEvent.setup();
    await user.click(await screen.findByRole("link", { name: "Forgot your password?" }));
    await user.type(screen.getByLabelText(/^Organisation/), "acme");
    await user.type(screen.getByLabelText("Email"), "ana@acme.test");
    await user.click(screen.getByRole("button", { name: "Email me a link" }));
    expect(await screen.findByText(/If an account exists for that email/)).toBeInTheDocument();
    expect(sent).toEqual({ tenant: "acme", email: "ana@acme.test" });
  });

  it("sets a new password from the link and returns to sign in", async () => {
    let sent: Record<string, unknown> | undefined;
    mockApi({
      "POST /auth/links/lookup": () =>
        json({ purpose: "password_reset", email: "ana@acme.test", full_name: "Ana Admin", organisation_name: "Acme", organisation_slug: "acme" }),
      "POST /auth/links/set-password": async (req) => {
        sent = (await req.json()) as Record<string, unknown>;
        return new Response(null, { status: 204 });
      },
    });
    const router = renderAnon("/set-password#token=t1.secret");
    expect(await screen.findByText(/For ana@acme.test at Acme/)).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Choose a new password" })).toBeInTheDocument();
    const user = userEvent.setup();
    await user.type(await screen.findByLabelText(/^New password/), "fresh-password-123");
    await user.type(screen.getByLabelText("Type it again"), "fresh-password-124");
    await user.click(screen.getByRole("button", { name: "Set password" }));
    expect(await screen.findByText("The passwords don't match.")).toBeInTheDocument();
    expect(sent).toBeUndefined();

    await user.clear(screen.getByLabelText("Type it again"));
    await user.type(screen.getByLabelText("Type it again"), "fresh-password-123");
    await user.click(screen.getByRole("button", { name: "Set password" }));
    expect(await screen.findByText("Your password is set. Sign in with it.")).toBeInTheDocument();
    expect(sent).toEqual({ token: "t1.secret", password: "fresh-password-123" });
    expect(router.state.location.pathname).toBe("/login");
    expect(await screen.findByLabelText(/^Organisation identifier/)).toHaveValue("acme");
  });

  it("says when a link no longer works", async () => {
    mockApi({ "POST /auth/links/lookup": () => json({ type: "/problems/invalid_link", title: "x", status: 404, code: "invalid_link" }, 404) });
    renderAnon("/set-password#token=t1.used");
    expect(await screen.findByText(/This link is not valid/)).toBeInTheDocument();
  });
});

describe("inviting an employee", () => {
  it("sends an invitation instead of setting a password", async () => {
    let invited = false;
    const base = emp("e1", "Iris", { work_email: "iris@acme.test" });
    mockApi({
      "POST /auth/refresh": () => json(tokens),
      "GET /auth/session": () => json(session(["hr_admin"])),
      "GET /notifications": () => json({ items: [], unread_count: 0 }),
      "GET /employees/e1": () => json(base),
      "POST /employees/e1/invite": () => {
        invited = true;
        return json({ ...base, account: { user_id: "u9", email: "iris@acme.test", status: "invited", roles: ["employee"] } });
      },
    });
    renderAt("/people/e1");
    const user = userEvent.setup();
    expect(screen.queryByLabelText(/password/i)).not.toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: "Send invitation" }));
    expect(await screen.findByText("Invitation sent to iris@acme.test.")).toBeInTheDocument();
    expect(invited).toBe(true);
    expect(screen.getByText(/Invited as iris@acme.test/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Send the invitation again" })).toBeInTheDocument();
  });
});

describe("creating a login with a password", () => {
  it("lets HR set a password for someone without email", async () => {
    let sent: Record<string, unknown> | undefined;
    const base = emp("e2", "Omar", { work_email: "omar@acme.test" });
    mockApi({
      "POST /auth/refresh": () => json(tokens),
      "GET /auth/session": () => json(session(["hr_admin"])),
      "GET /notifications": () => json({ items: [], unread_count: 0 }),
      "GET /employees/e2": () => json(base),
      "POST /employees/e2/account": async (req) => {
        sent = (await req.json()) as Record<string, unknown>;
        return json({ ...base, account: { user_id: "u8", email: "omar@acme.test", status: "active", roles: ["employee"] } }, 201);
      },
    });
    renderAt("/people/e2");
    const user = userEvent.setup();
    await user.click(await screen.findByText("Or set a password for them"));
    await user.type(screen.getByLabelText(/^Password/), "omar-password-123");
    await user.click(screen.getByRole("button", { name: "Create login with this password" }));
    expect(await screen.findByText(/Signs in as omar@acme.test/)).toBeInTheDocument();
    expect(sent).toEqual({ password: "omar-password-123" });
  });
});

describe("organisation invitations", () => {
  it("creates an invitation, shows the link once and revokes", async () => {
    const pending = { id: "i1", email: "owner@new.test", status: "pending", created_at: "2026-12-16T09:00:00Z", expires_at: "2026-12-30T09:00:00Z" };
    let listed = [] as Record<string, unknown>[];
    let revoked = false;
    mockApi({
      "POST /auth/refresh": () => json(tokens),
      "GET /auth/session": () => json(session(["tenant_admin", "platform_admin"])),
      "GET /notifications": () => json({ items: [], unread_count: 0 }),
      "GET /platform/organisation-invites": () => json({ items: listed }),
      "POST /platform/organisation-invites": () => {
        listed = [pending];
        return json({ invite: pending, link: "https://hr.example.com/register#invite=abc" }, 201);
      },
      "POST /platform/organisation-invites/i1/revoke": () => {
        revoked = true;
        listed = [{ ...pending, status: "revoked" }];
        return json(listed[0]);
      },
    });
    renderAt("/organisations");
    const user = userEvent.setup();
    expect(await screen.findByText("No invitations yet.")).toBeInTheDocument();
    await user.type(screen.getByLabelText(/Email of their first admin/), "owner@new.test");
    await user.click(screen.getByRole("button", { name: "Create invitation" }));
    expect(await screen.findByText("https://hr.example.com/register#invite=abc")).toBeInTheDocument();
    expect(await screen.findByText("Waiting")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Revoke the invitation for owner@new.test" }));
    expect(await screen.findByText("Revoked")).toBeInTheDocument();
    expect(revoked).toBe(true);
  });

  it("is not reachable without the platform admin role", async () => {
    mockApi({
      "POST /auth/refresh": () => json(tokens),
      "GET /auth/session": () => json(session(["tenant_admin"])),
      "GET /notifications": () => json({ items: [], unread_count: 0 }),
    });
    renderAt("/organisations");
    expect(await screen.findByRole("heading", { level: 1 })).not.toHaveTextContent("Organisations");
    expect(screen.queryByRole("link", { name: "Organisations" })).not.toBeInTheDocument();
  });
});
