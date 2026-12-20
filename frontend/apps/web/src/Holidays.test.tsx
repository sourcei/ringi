import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { json, mockApi, renderAt, session, tokens } from "./test/helpers";

const base = {
  "POST /auth/refresh": () => json(tokens),
  "GET /notifications": () => json({ items: [], unread_count: 0 }),
};
const summary = { present: 0, late: 0, half_day: 0, absent: 0, on_leave: 0, holiday: 0, weekly_off: 0, worked_minutes: 0 };
const christmas = { holiday_id: "h1", date: "2026-12-25", name: "Christmas", optional: false };
const optional = { holiday_id: "h2", date: "2026-12-24", name: "Christmas Eve", optional: true };

describe("holidays for employees", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-12-16T05:00:00Z") });
  });
  afterEach(() => vi.useRealTimers());

  it("highlights upcoming holidays in the month calendar and lists them", async () => {
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee"])),
      "GET /me/checkins": () => json({ work_date: "2026-12-16", time_zone: "UTC", checkins: [], checked_in: false, geofence: "none", worked_minutes: 0 }),
      "GET /me/attendance": () => json({ items: [], summary, time_zone: "UTC" }),
      "GET /me/holidays": () => json({ calendar_name: "India", items: [optional, christmas] }),
      "GET /regularization-requests": () => json({ items: [] }),
    });
    renderAt("/attendance");
    const day = await screen.findByRole("button", { name: /: Christmas$/ });
    expect(day).toHaveClass("is-holiday");
    expect(day).toBeDisabled(); // in the future, but still highlighted
    const eve = screen.getByRole("button", { name: /: Christmas Eve \(optional holiday\)$/ });
    expect(eve).toHaveClass("is-optional-holiday");
    expect(eve).not.toHaveClass("is-holiday");
    const list = screen.getByRole("list", { name: "Holidays in December 2026" });
    expect(within(list).getByText("Christmas")).toBeInTheDocument();
    expect(within(list).getByText("Optional")).toBeInTheDocument();
  });

  it("shows upcoming holidays on the home page", async () => {
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee"])),
      "GET /me/holidays": () => json({ items: [optional, christmas] }),
    });
    renderAt("/");
    const list = await screen.findByRole("list", { name: "Upcoming holidays" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(2);
    expect(screen.getByRole("link", { name: "See your calendar" })).toHaveAttribute("href", "/attendance");
  });
});

describe("holiday calendar admin", () => {
  it("adds a yearly, region-limited holiday and edits it", async () => {
    let created: Record<string, unknown> | undefined;
    let updated: Record<string, unknown> | undefined;
    let items: Record<string, unknown>[] = [];
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["hr_admin"])),
      "GET /holiday-calendars/c1": () => json({ id: "c1", name: "India", country_code: "IN", weekly_off_days: [6, 7], archived: false, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z" }),
      "GET /holiday-calendars/c1/holidays": () => json({ items }),
      "POST /holiday-calendars/c1/holidays": async (req) => {
        created = (await req.json()) as Record<string, unknown>;
        items = [{ id: "h9", calendar_id: "c1", date: "2025-05-01", name: "Maharashtra Day", optional: false, recurring: true, regions: ["Maharashtra", "Goa"] }];
        return json(items[0], 201);
      },
      "PUT /holiday-calendars/c1/holidays/h9": async (req) => {
        updated = (await req.json()) as Record<string, unknown>;
        items = [{ ...items[0], name: "Maharashtra Din" }];
        return json(items[0]);
      },
    });
    renderAt("/admin/calendars/c1");
    const user = userEvent.setup();
    await screen.findByRole("heading", { name: "India" });
    await user.type(screen.getByLabelText(/^Date/), "2025-05-01");
    await user.type(screen.getByLabelText(/^Name/), "Maharashtra Day");
    await user.type(screen.getByLabelText(/^Only in these regions/), "Maharashtra, Goa, ");
    await user.click(screen.getByLabelText("Repeats every year on this day"));
    await user.click(screen.getByRole("button", { name: "Add" }));
    expect(await screen.findByText("Every year from 2025")).toBeInTheDocument();
    expect(created).toEqual({ date: "2025-05-01", name: "Maharashtra Day", optional: false, recurring: true, regions: ["Maharashtra", "Goa"] });
    expect(screen.getByText("Maharashtra, Goa")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Change Maharashtra Day" }));
    const name = screen.getByLabelText(/^Name/);
    expect(name).toHaveValue("Maharashtra Day");
    await user.clear(name);
    await user.type(name, "Maharashtra Din");
    await user.click(screen.getByRole("button", { name: "Save holiday" }));
    expect(await screen.findByText(/Maharashtra Din/)).toBeInTheDocument();
    expect(updated).toMatchObject({ name: "Maharashtra Din", recurring: true, regions: ["Maharashtra", "Goa"] });
  });
});
