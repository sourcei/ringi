import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { json, mockApi, renderAt, session, tokens } from "./test/helpers";

const base = {
  "POST /auth/refresh": () => json(tokens),
  "GET /notifications": () => json({ items: [], unread_count: 0 }),
};
const shift = {
  id: "s1", name: "General", start_time: "09:30", end_time: "18:30", overnight: false, grace_minutes: 15, half_day_minutes: 270,
  absent_minutes: 60, is_default: true, active: true,
};
const summary = { present: 1, late: 1, half_day: 0, absent: 1, on_leave: 0, holiday: 0, weekly_off: 2, worked_minutes: 1000 };

describe("attendance", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-12-16T05:00:00Z") });
  });
  afterEach(() => vi.useRealTimers());

  it("checks in without a location when the branch has no geofence", async () => {
    const user = userEvent.setup();
    let sent: Record<string, unknown> | undefined;
    const today = { work_date: "2026-12-16", time_zone: "Asia/Kolkata", shift, checkins: [], checked_in: false, geofence: "none", worked_minutes: 0 };
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee"])),
      "GET /me/checkins": () => json(today),
      "POST /me/checkins": async (req) => {
        sent = (await req.json()) as Record<string, unknown>;
        return json({ ...today, checked_in: true, checkins: [{ id: "c1", kind: "in", at: "2026-12-16T04:00:00Z", source: "web" }] }, 201);
      },
      "GET /me/attendance": () => json({ items: [], summary, time_zone: "Asia/Kolkata" }),
      "GET /regularization-requests": () => json({ items: [] }),
    });
    renderAt("/attendance");
    expect(await screen.findByText(/General shift, 09:30 to 18:30/)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Team" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Check in" }));
    expect(await screen.findByText(/Checked in since 09:30/)).toBeInTheDocument();
    expect(sent).toEqual({ kind: "in" });
    expect(screen.getByRole("button", { name: "Check out" })).toBeInTheDocument();
  });

  it("needs a location when the branch has a geofence", async () => {
    const user = userEvent.setup();
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee"])),
      "GET /me/checkins": () => json({ work_date: "2026-12-16", time_zone: "UTC", shift, checkins: [], checked_in: false, geofence: "required" }),
      "GET /me/attendance": () => json({ items: [], summary, time_zone: "UTC" }),
      "GET /regularization-requests": () => json({ items: [] }),
    });
    renderAt("/attendance");
    await user.click(await screen.findByRole("button", { name: "Check in" }));
    expect(await screen.findByText(/Allow location access/)).toBeInTheDocument();
  });

  it("shows the month and sends a correction for a day", async () => {
    const user = userEvent.setup();
    let sent: Record<string, unknown> | undefined;
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee"])),
      "GET /me/checkins": () => json({ work_date: "2026-12-16", time_zone: "UTC", shift, checkins: [], checked_in: false, geofence: "none" }),
      "GET /me/attendance": () =>
        json({
          items: [
            { date: "2026-12-14", status: "absent", worked_minutes: 0, late_minutes: 0, half_day_leave: false, regularized: false, shift_name: "General" },
            { date: "2026-12-15", status: "late", worked_minutes: 500, late_minutes: 40, half_day_leave: false, regularized: false,
              first_in: "2026-12-15T10:10:00Z", last_out: "2026-12-15T18:30:00Z" },
          ],
          summary,
          time_zone: "UTC",
        }),
      "GET /regularization-requests": () => json({ items: [] }),
      "POST /regularization-requests": async (req) => {
        sent = (await req.json()) as Record<string, unknown>;
        return json({ id: "r1" }, 201);
      },
    });
    renderAt("/attendance");
    expect(await screen.findByRole("button", { name: /(15 Dec|Dec 15),? 2026: Late/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /(16 Dec|Dec 16),? 2026/ })).toBeEnabled();
    expect(screen.getByRole("button", { name: /(17 Dec|Dec 17),? 2026/ })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: /(14 Dec|Dec 14),? 2026: Absent/ }));
    await user.type(screen.getByLabelText("Check-in time"), "09:30");
    await user.type(screen.getByLabelText("What happened?"), "Badge reader was down");
    await user.click(screen.getByRole("button", { name: "Send for approval" }));
    expect(await screen.findByText("Sent for approval.")).toBeInTheDocument();
    expect(sent).toEqual({ date: "2026-12-14", check_in_time: "09:30", reason: "Badge reader was down" });
  });

  it("shows managers a grid of their team", async () => {
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee", "manager"])),
      "GET /departments": () => json({ items: [] }),
      "GET /companies": () => json({ items: [] }),
      "GET /designations": () => json({ items: [] }),
      "GET /branches": () => json({ items: [] }),
      "GET /attendance": () =>
        json({
          items: [
            {
              employee_id: "e2", employee_name: "Ana Test",
              days: [{ date: "2026-12-14", status: "absent", worked_minutes: 0, late_minutes: 0, half_day_leave: false, regularized: false }],
              summary: { ...summary, absent: 1, late: 0 },
            },
          ],
        }),
    });
    renderAt("/attendance/team");
    const grid = await screen.findByRole("table", { name: "Team attendance in December 2026" });
    const row = within(grid).getByRole("row", { name: /Ana Test/ });
    expect(within(row).getByRole("button", { name: /Ana Test, (14 Dec|Dec 14),? 2026: Absent/ })).toBeInTheDocument();
  });

  it("opens a person's day with every check-in and the breaks between", async () => {
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    const at = (hm: string) => `2026-12-14T${hm}:00Z`;
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee", "hr_admin"])),
      "GET /departments": () => json({ items: [] }),
      "GET /companies": () => json({ items: [] }),
      "GET /designations": () => json({ items: [] }),
      "GET /branches": () => json({ items: [] }),
      "GET /attendance": () =>
        json({
          items: [
            {
              employee_id: "e2", employee_name: "Ana Test",
              days: [{ date: "2026-12-14", status: "present", worked_minutes: 480, late_minutes: 0, half_day_leave: false, regularized: false }],
              summary,
            },
          ],
        }),
      "GET /employees/e2/attendance/2026-12-14": () =>
        json({
          employee_id: "e2", employee_name: "Ana Test", date: "2026-12-14", time_zone: "UTC", shift,
          day: { date: "2026-12-14", status: "present", worked_minutes: 480, late_minutes: 0, half_day_leave: false, regularized: false },
          checkins: [
            { id: "c1", kind: "in", at: at("09:00"), source: "web", within_geofence: true },
            { id: "c2", kind: "out", at: at("13:00"), source: "web", within_geofence: true },
            { id: "c3", kind: "in", at: at("14:00"), source: "web", within_geofence: false, distance_m: 420 },
            { id: "c4", kind: "out", at: at("18:00"), source: "regularization" },
            { id: "c5", kind: "in", at: "2026-12-15T00:30:00Z", source: "web", within_geofence: true },
          ],
          corrections: [],
        }),
    });
    renderAt("/attendance/team");
    await user.click(await screen.findByRole("button", { name: /Ana Test, .*Present/ }));
    const log = await screen.findByRole("list", { name: "Check-ins and check-outs" });
    const items = within(log).getAllByRole("listitem").map((li) => li.textContent);
    expect(items).toEqual([
      expect.stringMatching(/^09:00( AM)?In.*At the branch/),
      expect.stringMatching(/^(13:00|01:00 PM)Out/),
      "Break, 1\u00a0h\u00a000\u00a0m",
      expect.stringMatching(/^(14:00|02:00 PM)In420 m from the branch/),
      expect.stringMatching(/^(18:00|06:00 PM)OutAdded by an approved correction/),
      "Break, 6\u00a0h\u00a030\u00a0m",
      expect.stringMatching(/^(00:30|12:30 AM) \(next day\)In/),
    ]);
    expect(screen.getByRole("heading", { name: /Ana Test, (14 Dec|Dec 14),? 2026/ })).toBeInTheDocument();
  });
});
