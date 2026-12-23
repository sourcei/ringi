import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { json, mockApi, renderAt, session, tokens } from "./test/helpers";

const task = {
  id: "t1", approval_id: "a1", request_type: "profile_change", employee_id: "e1", employee_name: "Eve Test",
  summary: { kind: "legal_name", legal_name: "Eve Q. Test" }, step: 1, total_steps: 2, origin: "assigned",
  created_at: "2026-03-02T09:00:00Z", due_at: "2026-03-03T09:00:00Z",
};
const base = {
  "POST /auth/refresh": () => json(tokens),
  "GET /auth/session": () => json(session(["employee", "manager"])),
  "GET /notifications": () => json({ items: [], unread_count: 3 }),
};

describe("approvals inbox", () => {
  it("shows what is waiting and requires a reason to reject", async () => {
    const user = userEvent.setup();
    let rejectedWith: unknown;
    const fetchMock = mockApi({
      ...base,
      "GET /inbox": () => json({ items: [task] }),
      "POST /approval-tasks/t1/reject": async (req) => {
        rejectedWith = await req.json();
        return json({});
      },
    });
    renderAt("/inbox");
    const item = (await screen.findByRole("link", { name: "Eve Test" })).closest("li")!;
    expect(within(item as HTMLElement).getByText("Legal name to Eve Q. Test")).toBeInTheDocument();
    expect(within(item as HTMLElement).getByText(/Step 1 of 2/)).toBeInTheDocument();

    await user.click(within(item as HTMLElement).getByRole("button", { name: "Reject" }));
    const confirm = screen.getByRole("button", { name: "Reject request" });
    expect(confirm).toBeDisabled();
    await user.type(screen.getByLabelText(/Reason for rejecting/), "Needs proof");
    await user.click(confirm);
    await vi.waitFor(() => expect(rejectedWith).toEqual({ comment: "Needs proof" }));
    const call = fetchMock.mock.calls.find(([r]) => r.url.endsWith("/reject"));
    expect(call?.[0].headers.get("Idempotency-Key")).toBeTruthy();
  });

  it("approves in one click", async () => {
    const user = userEvent.setup();
    let approved = false;
    mockApi({
      ...base,
      "GET /inbox": () => json({ items: approved ? [] : [task] }),
      "POST /approval-tasks/t1/approve": () => {
        approved = true;
        return json({});
      },
    });
    renderAt("/inbox");
    await user.click(await screen.findByRole("button", { name: "Approve" }));
    // The approver's seal is stamped on the card, then it leaves the inbox.
    expect(await screen.findByText("Approved")).toBeInTheDocument();
    expect(await screen.findByText("Nothing is waiting for you.", {}, { timeout: 3000 })).toBeInTheDocument();
  });

  it("shows the unread count on the bell", async () => {
    mockApi({ ...base, "GET /inbox": () => json({ items: [] }) });
    renderAt("/inbox");
    expect(await screen.findByRole("link", { name: "Notifications, 3 unread" })).toHaveAttribute("href", "/notifications");
  });
});

describe("approval timeline", () => {
  it("shows each step and decision", async () => {
    mockApi({
      ...base,
      "GET /approvals/a1": () =>
        json({
          id: "a1", request_type: "profile_change", subject_id: "s1", employee_id: "e1", employee_name: "Eve Test", status: "pending",
          current_step: 2, summary: { kind: "legal_name", legal_name: "Eve Q. Test" }, created_at: "2026-03-02T09:00:00Z",
          steps: [{ resolver: "direct_manager" }, { resolver: "role", role: "hr_admin" }],
          tasks: [
            { id: "k1", step: 1, assignee_name: "Max Test", status: "approved", origin: "assigned", created_at: "2026-03-02T09:00:00Z", decided_at: "2026-03-02T10:00:00Z" },
            { id: "k2", step: 2, assignee_name: "Hana Test", status: "pending", origin: "assigned", created_at: "2026-03-02T10:00:00Z" },
          ],
        }),
    });
    renderAt("/approvals/a1");
    expect(await screen.findByRole("heading", { name: "Profile change from Eve Test" })).toBeInTheDocument();
    expect(screen.getByText("Their manager")).toBeInTheDocument();
    expect(screen.getByText("Any HR admin")).toBeInTheDocument();
    expect(screen.getByText("Max Test")).toBeInTheDocument();
    expect(screen.getByText("In progress")).toBeInTheDocument();
  });
});
