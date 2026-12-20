import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { emp, json, mockApi, renderAt, session, tokens } from "./test/helpers";

describe("people directory", () => {
  it("lists the team for a manager without HR actions", async () => {
    mockApi({
      "POST /auth/refresh": () => json(tokens),
      "GET /auth/session": () => json(session(["employee", "manager"])),
      "GET /employees": () => json({ items: [emp("l1", "Leo", { designation_name: "Lead" }), emp("i1", "Ivy", { manager_name: "Leo Test" })] }),
    });
    renderAt("/people");
    const table = await screen.findByRole("table");
    expect(within(table).getByRole("link", { name: "Ivy Test" })).toHaveAttribute("href", "/people/i1");
    expect(within(table).getAllByText("Active")).toHaveLength(2);
    expect(screen.queryByRole("link", { name: "Add employee" })).not.toBeInTheDocument();
  });

  it("hides the directory from plain employees", async () => {
    mockApi({ "POST /auth/refresh": () => json(tokens), "GET /auth/session": () => json(session(["employee"])) });
    renderAt("/people");
    expect(await screen.findByRole("heading", { name: "Page not found" })).toBeInTheDocument();
  });

  it("reports CSV problems by row", async () => {
    mockApi({
      "POST /auth/refresh": () => json(tokens),
      "GET /auth/session": () => json(session(["hr_admin"])),
      "POST /employees/import": async (req) => {
        expect(req.headers.get("Content-Type")).toBe("text/csv");
        expect(new URL(req.url).searchParams.get("dry_run")).toBe("true");
        expect(await req.text()).toContain("employee_code");
        return json({ dry_run: true, total_rows: 1, created: 0, errors: [{ row: 1, field: "company", code: "not_found" }] });
      },
    });
    renderAt("/people/import");
    const user = userEvent.setup();
    await user.click(await screen.findByLabelText("Or paste CSV"));
    await user.paste("employee_code,first_name,date_of_joining,company\nE1,Ann,2025-01-01,Nope\n");
    await user.click(screen.getByRole("button", { name: "Check file" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Found 1 problem in 1 rows");
    expect(screen.getByRole("cell", { name: "company" })).toBeInTheDocument();
  });
});

describe("my profile", () => {
  it("shows masked bank details and submits a change request for HR", async () => {
    let body: unknown;
    mockApi({
      "POST /auth/refresh": () => json(tokens),
      "GET /auth/session": () => json(session(["employee"])),
      "GET /me": () =>
        json({
          employee: emp("l1", "Leo", { work_email: "leo@acme.test" }),
          contacts: { addresses: [], emergency_contacts: [] },
          sensitive: { bank_account: { account_holder_name: "Leo", bank_name: "HDFC", account_number_last4: "4321", routing_type: "ifsc" }, government_ids: [] },
        }),
      "GET /me/profile-change-requests": () => json({ items: [] }),
      "POST /me/profile-change-requests": async (req) => {
        body = await req.json();
        expect(req.headers.get("Idempotency-Key")).toBeTruthy();
        return json({ id: "r1", employee_id: "l1", employee_name: "Leo Test", kind: "legal_name", summary: { legal_name: "Leo Q" }, status: "pending", created_at: "2026-01-01T00:00:00Z" }, 201);
      },
    });
    renderAt("/me");
    expect(await screen.findByText("HDFC, account ending in 4321")).toBeInTheDocument();
    const user = userEvent.setup();
    await user.selectOptions(screen.getByLabelText("What do you want to change?"), "legal_name");
    await user.type(screen.getAllByLabelText("Legal name").at(-1)!, "Leo Q");
    await user.click(screen.getByRole("button", { name: "Send for approval" }));
    expect(await screen.findByText("Sent for approval. You will get a notification when it is decided.")).toBeInTheDocument();
    expect(body).toEqual({ kind: "legal_name", legal_name: "Leo Q" });
  });
});
