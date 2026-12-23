import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { json, mockApi, renderAt, session, tokens } from "./test/helpers";

const base = {
  "POST /auth/refresh": () => json(tokens),
  "GET /notifications": () => json({ items: [], unread_count: 0 }),
};
const org = {
  "GET /departments": () => json({ items: [{ id: "d1", company_id: "c1", name: "Engineering", archived: false }] }),
  "GET /companies": () => json({ items: [] }),
  "GET /designations": () => json({ items: [] }),
  "GET /branches": () => json({ items: [] }),
  "GET /holiday-calendars": () => json({ items: [] }),
};
const task = (id: string, name: string) => ({
  id, approval_id: `a-${id}`, request_type: "leave", employee_id: `e-${id}`, employee_name: name,
  summary: { leave_type_name: "Annual leave", start_date: "2026-12-21", end_date: "2026-12-21", start_half: false, end_half: false, days: 1 },
  step: 1, total_steps: 1, origin: "assigned", created_at: "2026-12-15T09:00:00Z",
});

describe("bulk approve", () => {
  it("approves the selected requests and reports any that failed", async () => {
    const user = userEvent.setup();
    let sent: unknown;
    let decided = false;
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee", "manager"])),
      "GET /inbox": () => json({ items: decided ? [task("t3", "Cy Test")] : [task("t1", "Ana Test"), task("t2", "Bo Test"), task("t3", "Cy Test")] }),
      "POST /approval-tasks/bulk-approve": async (req) => {
        sent = await req.json();
        decided = true;
        return json({ results: [{ task_id: "t1", ok: true }, { task_id: "t2", ok: false, code: "already_decided" }] });
      },
    });
    renderAt("/inbox");
    const bulk = await screen.findByRole("button", { name: "Approve selected" });
    expect(bulk).toBeDisabled();
    await user.click(screen.getByRole("checkbox", { name: "Select leave request from Ana Test" }));
    await user.click(screen.getByRole("checkbox", { name: "Select leave request from Bo Test" }));
    await user.click(screen.getByRole("button", { name: "Approve 2 requests" }));
    await vi.waitFor(() => expect(sent).toEqual({ task_ids: ["t1", "t2"] }));
    expect(await screen.findByText(/Approved 1 request\./)).toBeInTheDocument();
    expect(screen.getByText(/1 request couldn't be approved/)).toBeInTheDocument();
  });

  it("selects everything at once", async () => {
    const user = userEvent.setup();
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee", "manager"])),
      "GET /inbox": () => json({ items: [task("t1", "Ana Test"), task("t2", "Bo Test")] }),
    });
    renderAt("/inbox");
    await user.click(await screen.findByRole("checkbox", { name: "Select all" }));
    expect(screen.getByRole("button", { name: "Approve 2 requests" })).toBeEnabled();
  });
});

describe("home", () => {
  it("shows a manager their day, their inbox and their team", async () => {
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee", "manager"])),
      "GET /me/checkins": () =>
        json({
          work_date: "2026-12-16", time_zone: "UTC", geofence: "none", checked_in: false, worked_minutes: 0, checkins: [],
          shift: { id: "s1", name: "General", start_time: "09:30", end_time: "18:30", grace_minutes: 10, half_day_minutes: 240, absent_minutes: 60, overnight: false, is_default: true, archived: false },
        }),
      "GET /inbox": () => json({ items: [task("t1", "Ana Test")] }),
      "GET /team/today": () =>
        json({
          counts: { in: 1, out: 0, not_in: 1, on_leave: 1, off: 0 },
          items: [
            { employee_id: "e1", employee_name: "Ana Test", state: "in", since: "2026-12-16T09:20:00Z" },
            { employee_id: "e2", employee_name: "Bo Test", state: "not_in" },
            { employee_id: "e3", employee_name: "Cy Test", state: "on_leave" },
          ],
        }),
      "GET /me/leave-balances": () =>
        json({ as_of: "2026-12-16", items: [{ leave_type_id: "l1", leave_type_name: "Annual leave", tracks_balance: true, balance: 10, pending: 0, available: 8.5, accrued_this_year: 12, taken_this_year: 2 }] }),
    });
    renderAt("/");
    expect(await screen.findByText("Your shift starts at 09:30. You haven't checked in yet.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Check in" })).toHaveAttribute("href", "/attendance");
    expect(screen.getByRole("link", { name: "Review 1 request" })).toHaveAttribute("href", "/inbox");
    const team = screen.getByRole("region", { name: "Your team today" });
    const items = within(team).getAllByRole("listitem");
    // People not in yet come first.
    expect(items[0]).toHaveTextContent("Bo Test");
    expect(items[0]).toHaveTextContent("Not in yet");
    expect(within(team).getByText(/In, since/)).toBeInTheDocument();
    expect(await screen.findByText("8.5 days available")).toBeInTheDocument();
  });

  it("doesn't show a team to employees", async () => {
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee"])),
      "GET /inbox": () => json({ items: [] }),
    });
    renderAt("/");
    expect(await screen.findByRole("heading", { name: "Welcome, Leo Lead" })).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Your team today" })).not.toBeInTheDocument();
  });
});

describe("reports", () => {
  it("shows leave balances and offers a CSV of the same filters", async () => {
    const user = userEvent.setup();
    let lastQuery = "";
    mockApi({
      ...base,
      ...org,
      "GET /auth/session": () => json(session(["employee", "hr_admin"])),
      "GET /reports/leave-balances": (req) => {
        lastQuery = new URL(req.url).search;
        return json({
          as_of: "2026-12-16",
          items: [
            { employee_id: "e1", employee_code: "E1", employee_name: "Ana Test", department_name: "Engineering", leave_type_code: "AL", leave_type_name: "Annual leave", balance: 10, accrued_this_year: 12, taken_this_year: 2, pending: 1, available: 9 },
            { employee_id: "e1", employee_code: "E1", employee_name: "Ana Test", leave_type_code: "SL", leave_type_name: "Sick leave", balance: 6, accrued_this_year: 6, taken_this_year: 0, pending: 0, available: 6 },
          ],
        });
      },
    });
    renderAt("/reports");
    const table = await screen.findByRole("table");
    expect(within(table).getAllByRole("row")).toHaveLength(3);
    expect(within(table).getByText("9 days")).toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("Department"), "d1");
    await vi.waitFor(() => expect(lastQuery).toContain("department_id=d1"));
    const csv = screen.getByRole("link", { name: "Download CSV" });
    expect(csv.getAttribute("href")).toContain("/api/v1/reports/leave-balances?format=csv");
    expect(csv.getAttribute("href")).toContain("department_id=d1");
  });

  it("totals attendance and flags absences", async () => {
    mockApi({
      ...base,
      ...org,
      "GET /auth/session": () => json(session(["employee", "manager"])),
      "GET /reports/attendance-summary": () =>
        json({
          from: "2026-12-01", to: "2026-12-16",
          items: [{ employee_id: "e1", employee_code: "E1", employee_name: "Ana Test", summary: { present: 9, late: 1, half_day: 0, absent: 2, on_leave: 0, holiday: 0, weekly_off: 4, worked_minutes: 4800 } }],
        }),
    });
    renderAt("/reports/attendance");
    const table = await screen.findByRole("table");
    const absent = within(table).getByText("2");
    expect(absent).toHaveClass("flag");
    expect(within(table).getByText("80 h 00 m")).toBeInTheDocument();
  });

  it("is not offered to employees", async () => {
    mockApi({ ...base, "GET /auth/session": () => json(session(["employee"])), "GET /inbox": () => json({ items: [] }) });
    renderAt("/");
    await screen.findByRole("heading", { name: "Welcome, Leo Lead" });
    expect(screen.queryByRole("link", { name: "Reports" })).not.toBeInTheDocument();
  });
});

describe("setup guide", () => {
  it("lists what is left and points at the next step", async () => {
    mockApi({
      ...base,
      ...org,
      "GET /auth/session": () => json(session(["employee", "hr_admin"])),
      "GET /companies": () => json({ items: [{ id: "c1", name: "Acme", country_code: "IN", currency_code: "INR", archived: false }] }),
      "GET /employees": () => json({ items: [] }),
      "GET /leave-types": () => json({ items: [] }),
      "GET /leave-policies": () => json({ items: [] }),
      "GET /shift-types": () => json({ items: [] }),
    });
    renderAt("/admin");
    // Company done; the department alone doesn't finish the structure step.
    expect(await screen.findByText("7 of 9 steps left")).toBeInTheDocument();
    const next = screen.getByRole("link", { name: "Add a branch with its time zone" }).closest("li");
    expect(next).toHaveClass("is-next");
    expect(screen.getByRole("link", { name: "Add your company" }).closest("li")).toHaveClass("is-done");
  });
});
