import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { json, mockApi, renderAt, session, tokens } from "./test/helpers";

const base = {
  "POST /auth/refresh": () => json(tokens),
  "GET /auth/session": () => json(session(["employee"])),
  "GET /notifications": () => json({ items: [], unread_count: 0 }),
};
const annual = {
  id: "lt1", code: "AL", name: "Annual leave", paid: true, allow_half_day: true, tracks_balance: true, min_tenure_days: 0, active: true,
  created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z",
};
const balance = {
  leave_type_id: "lt1", leave_type_code: "AL", leave_type_name: "Annual leave", tracks_balance: true,
  balance: 7.5, pending: 1, available: 6.5, accrued_this_year: 7.5, taken_this_year: 0, as_of: "2026-04-10",
};

describe("my leave", () => {
  it("shows balances, quotes the request day by day and sends it", async () => {
    const user = userEvent.setup();
    let sent: Record<string, unknown> | undefined;
    mockApi({
      ...base,
      "GET /me/leave-balances": () => json({ items: [balance] }),
      "GET /leave-types": () => json({ items: [annual] }),
      "GET /leave-requests": () => json({ items: [] }),
      "POST /leave-requests/quote": () =>
        json({
          days: 1.5,
          available_after: 5,
          attachment_required: false,
          breakdown: [
            { date: "2026-04-10", kind: "working", days: 1 },
            { date: "2026-04-11", kind: "weekly_off", days: 0 },
            { date: "2026-04-12", kind: "holiday", days: 0, holiday_name: "Founders Day" },
            { date: "2026-04-13", kind: "working", days: 0.5 },
          ],
        }),
      "POST /leave-requests": async (req) => {
        sent = (await req.json()) as Record<string, unknown>;
        return json({ id: "r1" }, 201);
      },
    });
    renderAt("/leave");
    const balances = await screen.findByRole("heading", { name: "Balances" });
    expect(await within(balances.closest("section")!).findByText("6.5 days")).toBeInTheDocument();

    await user.selectOptions(screen.getByLabelText("Type of leave"), "lt1");
    expect(await screen.findByText("Founders Day")).toBeInTheDocument();
    expect(screen.getByText("Weekly off")).toBeInTheDocument();
    expect(screen.getByText("This takes 1.5 days.")).toBeInTheDocument();
    expect(screen.getByText("You will have 5 days left.")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Send for approval" }));
    expect(await screen.findByText(/Sent for approval/)).toBeInTheDocument();
    expect(sent).toMatchObject({ leave_type_id: "lt1", start_half: false, end_half: false });
  });

  it("clears a failed submit's error when the dates change", async () => {
    const user = userEvent.setup();
    mockApi({
      ...base,
      "GET /me/leave-balances": () => json({ items: [balance] }),
      "GET /leave-types": () => json({ items: [annual] }),
      "GET /leave-requests": () => json({ items: [] }),
      "POST /leave-requests/quote": () => json({ days: 1, available_after: 5.5, attachment_required: false, breakdown: [{ date: "2026-04-10", kind: "working", days: 1 }] }),
      "POST /leave-requests": () => json({ type: "/problems/overlap", title: "Overlap", status: 409, code: "leave_overlap" }, 409),
    });
    renderAt("/leave");
    await screen.findByRole("option", { name: "Annual leave" });
    await user.selectOptions(screen.getByLabelText("Type of leave"), "lt1");
    await screen.findByText("This takes 1 day.");
    await user.click(screen.getByRole("button", { name: "Send for approval" }));
    const alert = await screen.findByText("You already have leave on some of these days.");
    await user.clear(screen.getByLabelText("First day"));
    await user.type(screen.getByLabelText("First day"), "2026-05-04");
    expect(alert).not.toBeInTheDocument();
  });

  it("explains why a request can't be made", async () => {
    const user = userEvent.setup();
    mockApi({
      ...base,
      "GET /me/leave-balances": () => json({ items: [] }),
      "GET /leave-types": () => json({ items: [annual] }),
      "GET /leave-requests": () => json({ items: [] }),
      "POST /leave-requests/quote": () =>
        json({ type: "/problems/insufficient_balance", title: "Insufficient balance", status: 422, code: "insufficient_balance" }, 422),
    });
    renderAt("/leave");
    expect(await screen.findByText(/No leave policy covers you yet/)).toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("Type of leave"), "lt1");
    expect(await screen.findByText("There isn't enough balance for this request.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Send for approval" })).toBeDisabled();
  });

  it("lets people withdraw a pending request", async () => {
    const user = userEvent.setup();
    let cancelled = false;
    mockApi({
      ...base,
      "GET /me/leave-balances": () => json({ items: [balance] }),
      "GET /leave-types": () => json({ items: [annual] }),
      "GET /leave-requests": () =>
        json({
          items: [
            {
              id: "r1", employee_id: "e1", employee_name: "Leo Lead", leave_type_id: "lt1", leave_type_name: "Annual leave",
              start_date: "2099-05-04", end_date: "2099-05-04", start_half: false, end_half: true, days: 0.5, status: "pending",
              approval_id: "a1", created_at: "2026-04-10T00:00:00Z", breakdown: [],
            },
          ],
        }),
      "POST /leave-requests/r1/cancel": () => {
        cancelled = true;
        return json({});
      },
    });
    renderAt("/leave");
    const row = (await screen.findByText(/morning of/)).closest("tr")!;
    expect(within(row).getByText("Waiting for approval")).toBeInTheDocument();
    await user.click(within(row).getByRole("button", { name: "Withdraw" }));
    await vi.waitFor(() => expect(cancelled).toBe(true));
  });
});

describe("team leave calendar", () => {
  it("marks who is away on which days", async () => {
    mockApi({
      ...base,
      "GET /team/leave-calendar": () =>
        json({
          items: [
            {
              employee_id: "e2", employee_name: "Ana Test", leave_type_name: "Annual leave",
              start_date: "2026-12-14", end_date: "2026-12-15", start_half: false, end_half: false, status: "approved",
            },
          ],
          holidays: [{ date: "2026-12-25", name: "Christmas", optional: false }],
        }),
    });
    vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-12-16T09:00:00Z") });
    try {
      renderAt("/leave/team");
      const grid = await screen.findByRole("table", { name: "Who is away in December 2026" });
      const row = within(grid).getByRole("row", { name: /Ana Test/ });
      expect(within(row).getAllByText(/Ana Test: Annual leave/)).toHaveLength(2);
    } finally {
      vi.useRealTimers();
    }
  });
});
