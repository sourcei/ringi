import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { formatDate } from "./i18n/format";
import { formatHours, isMonday, mondayOf, parseHours } from "./routes/timesheets/format";
import { json, mockApi, renderAt, session, tokens } from "./test/helpers";

const base = {
  "POST /auth/refresh": () => json(tokens),
  "GET /notifications": () => json({ items: [], unread_count: 0 }),
};

const WEEK = "2026-03-02";
const hoursOn = (task: string, iso: string) => `Hours on ${task}, ${formatDate(iso)}`;
const dates = ["2026-03-02", "2026-03-03", "2026-03-04", "2026-03-05", "2026-03-06", "2026-03-07", "2026-03-08"];
const days = (over: Record<string, object> = {}) =>
  dates.map((date) => ({ date, logged_minutes: 0, ...(over[date] ?? {}) }));
const build = { id: "tk1", project_id: "p1", name: "Build", billable: true, archived: false };
const meetings = { id: "tk2", project_id: "p1", name: "Meetings", billable: false, archived: false };
const myProjects = { items: [{ id: "p1", name: "Portal", code: "PRT", client_name: "Globex", tasks: [build, meetings] }] };
const sheet = (over: Record<string, unknown> = {}) => ({
  employee_id: "e1", employee_name: "Eve Test", week_start: WEEK, week_end: "2026-03-08", status: "not_started", logged_minutes: 0,
  billable_minutes: 0, warnings: 0, entries: [], days: days(), ...over,
});
const entry = (task: typeof build, date: string, minutes: number, note?: string) => ({
  task_id: task.id, task_name: task.name, project_id: "p1", project_name: "Portal", client_name: "Globex", billable: task.billable, date, minutes, note,
});

describe("timesheet helpers", () => {
  it("reads hours the way people type them", () => {
    expect(parseHours("")).toBe(0);
    expect(parseHours("7.5")).toBe(450);
    expect(parseHours("7,5")).toBe(450);
    expect(parseHours("7:30")).toBe(450);
    expect(parseHours("7h30")).toBe(450);
    expect(parseHours("8h")).toBe(480);
    expect(parseHours("45m")).toBe(45);
    expect(parseHours(".25")).toBe(15);
    expect(parseHours("7:75")).toBeNull();
    expect(parseHours("seven")).toBeNull();
    expect(formatHours(450)).toBe("7:30");
    expect(formatHours(0, true)).toBe("");
  });

  it("finds the week's Monday", () => {
    expect(mondayOf("2026-03-08")).toBe("2026-03-02");
    expect(mondayOf("2026-03-02")).toBe("2026-03-02");
    expect(isMonday("2026-03-02")).toBe(true);
    expect(isMonday("2026-03-03")).toBe(false);
    expect(isMonday("2026-02-30")).toBe(false);
  });
});

describe("timesheets", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-03-06T10:00:00Z") });
  });
  afterEach(() => vi.useRealTimers());

  it("logs hours on a task, saves the week and sends it for approval", async () => {
    const user = userEvent.setup();
    let saved: { entries: Record<string, unknown>[] } | undefined;
    let submitted = false;
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee"])),
      [`GET /me/timesheets/${WEEK}`]: () => json(sheet()),
      "GET /me/projects": () => json(myProjects),
      "GET /me/timesheets": () => json({ items: [] }),
      [`PUT /me/timesheets/${WEEK}`]: async (req) => {
        saved = (await req.json()) as typeof saved;
        return json(sheet({ status: "draft", id: "ts1", logged_minutes: 450, entries: [entry(build, "2026-03-02", 450, "Login page")] }));
      },
      [`POST /me/timesheets/${WEEK}/submit`]: () => {
        submitted = true;
        return json(sheet({ status: "submitted", id: "ts1", logged_minutes: 450, entries: [entry(build, "2026-03-02", 450, "Login page")] }));
      },
    });
    renderAt("/timesheets");
    expect(await screen.findByRole("heading", { name: `${formatDate("2026-03-02")} to ${formatDate("2026-03-08")}` })).toBeInTheDocument();
    expect(await screen.findByText("Not started")).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Team" })).not.toBeInTheDocument();

    await user.selectOptions(screen.getByLabelText("Add a task"), "tk1");
    await user.click(screen.getByRole("button", { name: "Add row" }));
    const monday = screen.getByLabelText(hoursOn("Build", "2026-03-02"));
    await user.type(monday, "7.5");
    await user.tab();
    expect(monday).toHaveValue("7:30");
    // Days after today can't be logged yet.
    expect(screen.getByLabelText(hoursOn("Build", "2026-03-07"))).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Notes for Build" }));
    await user.type(screen.getByLabelText(`Note for Build, ${formatDate("2026-03-02")}`), "Login page");
    expect(screen.getByText("You have unsaved changes.")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Save draft" }));
    expect(await screen.findByText("Draft saved.")).toBeInTheDocument();
    expect(saved).toEqual({ entries: [{ task_id: "tk1", date: "2026-03-02", minutes: 450, note: "Login page" }] });

    await user.click(screen.getByRole("button", { name: "Send for approval" }));
    expect(await screen.findByText("Sent to your manager for approval.")).toBeInTheDocument();
    expect(submitted).toBe(true);
    expect(screen.queryByRole("textbox", { name: hoursOn("Build", "2026-03-02") })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Withdraw" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Save draft" })).not.toBeInTheDocument();
  });

  it("rejects hours it can't read and shows attendance warnings", async () => {
    const user = userEvent.setup();
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee"])),
      [`GET /me/timesheets/${WEEK}`]: () =>
        json(
          sheet({
            id: "ts1", status: "rejected", decision_note: "Tuesday looks high", logged_minutes: 720, warnings: 1,
            entries: [entry(build, "2026-03-03", 720)],
            days: days({ "2026-03-03": { logged_minutes: 720, attendance_status: "present", attended_minutes: 240, warning: "more_than_attended" } }),
          }),
        ),
      "GET /me/projects": () => json(myProjects),
      "GET /me/timesheets": () => json({ items: [] }),
    });
    renderAt("/timesheets");
    expect(await screen.findByText("Sent back: Tuesday looks high")).toBeInTheDocument();
    const notes = screen.getByRole("note");
    expect(within(notes).getByText("More time logged than attended")).toBeInTheDocument();
    expect(within(notes).getByText(/12:00 \/ 4:00/)).toBeInTheDocument();
    await user.clear(screen.getByLabelText(hoursOn("Build", "2026-03-03")));
    await user.type(screen.getByLabelText(hoursOn("Build", "2026-03-03")), "lots");
    expect(screen.getByText("Use hours like 7.5 or 7:30.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save draft" })).toBeDisabled();
  });

  it("explains an empty timesheet when the person is on no projects", async () => {
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee"])),
      [`GET /me/timesheets/${WEEK}`]: () => json(sheet()),
      "GET /me/projects": () => json({ items: [] }),
      "GET /me/timesheets": () => json({ items: [] }),
    });
    renderAt("/timesheets");
    expect(await screen.findByText(/You aren't on any projects yet/)).toBeInTheDocument();
  });

  it("shows a manager the team's week", async () => {
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee", "manager"])),
      "GET /timesheets": (req) => {
        expect(new URL(req.url).searchParams.get("week_start")).toBe(WEEK);
        return json({
          items: [
            { id: "ts1", employee_id: "e1", employee_name: "Eve Test", week_start: WEEK, status: "submitted", logged_minutes: 900, billable_minutes: 780, warnings: 2 },
            { employee_id: "e2", employee_name: "Nia Test", week_start: WEEK, status: "not_started", logged_minutes: 0, billable_minutes: 0, warnings: 0 },
          ],
        });
      },
    });
    renderAt("/timesheets/team");
    const table = await screen.findByRole("table");
    const eve = within(table).getByText("Eve Test").closest("tr")!;
    expect(within(eve).getByText("Waiting for approval")).toBeInTheDocument();
    expect(within(eve).getByText("15:00")).toBeInTheDocument();
    expect(within(eve).getByText("2 days to check")).toBeInTheDocument();
    expect(within(eve).getByRole("link", { name: "Open: Eve Test" })).toHaveAttribute("href", "/timesheets/ts1");
    const nia = within(table).getByText("Nia Test").closest("tr")!;
    expect(within(nia).queryByRole("link")).not.toBeInTheDocument();
  });

  it("lets HR create a project and add a task", async () => {
    const user = userEvent.setup();
    const detail = { id: "p9", name: "Portal", key: "PORT", track_time: true, archived: false, created_at: "2026-03-01T00:00:00Z", updated_at: "2026-03-01T00:00:00Z", tasks: [], members: [] };
    let created: Record<string, unknown> | undefined;
    let task: Record<string, unknown> | undefined;
    mockApi({
      ...base,
      "GET /auth/session": () => json(session(["employee", "hr_admin"])),
      "GET /projects": () => json({ items: [] }),
      "GET /clients": () => json({ items: [{ id: "c1", name: "Globex", archived: false, created_at: "2026-03-01T00:00:00Z", updated_at: "2026-03-01T00:00:00Z" }] }),
      "POST /projects": async (req) => {
        created = (await req.json()) as Record<string, unknown>;
        return json({ ...detail, client_id: "c1", client_name: "Globex", budget_minutes: 6000 }, 201);
      },
      "GET /projects/p9": () => json({ ...detail, client_id: "c1", client_name: "Globex", budget_minutes: 6000 }),
      "POST /projects/p9/tasks": async (req) => {
        task = (await req.json()) as Record<string, unknown>;
        return json({ id: "tk9", project_id: "p9", name: "Build", billable: true, archived: false }, 201);
      },
      "GET /projects/p9/people": () => json({ items: [] }),
    });
    renderAt("/admin/projects");
    expect(await screen.findByText(/No projects yet/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Add project" }));
    await user.type(screen.getByLabelText("Name", { selector: "input" }), "Portal");
    await user.selectOptions(screen.getByLabelText("Client"), "c1");
    await user.type(screen.getByLabelText(/Budget \(hours\)/), "100");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("heading", { name: /Portal/, level: 1 })).toBeInTheDocument();
    expect(created).toEqual({ name: "Portal", track_time: true, client_id: "c1", budget_minutes: 6000 });
    expect(screen.getByText("Add at least one task so people can log time.")).toBeInTheDocument();
    await user.type(screen.getByLabelText("Task name"), "Build");
    await user.click(screen.getByRole("button", { name: "Add task" }));
    await vi.waitFor(() => expect(task).toEqual({ name: "Build", billable: true }));
  });
});
