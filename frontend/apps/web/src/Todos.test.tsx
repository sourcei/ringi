import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { formatDate } from "./i18n/format";
import { json, mockApi, renderAt, session, tokens } from "./test/helpers";

const base = {
  "POST /auth/refresh": () => json(tokens),
  "GET /notifications": () => json({ items: [], unread_count: 0 }),
  "GET /auth/session": () => json(session(["employee"])),
};

const TODAY = "2026-03-04";
const build = { id: "tk1", project_id: "p1", name: "Build", billable: true, archived: false };
const meetings = { id: "tk2", project_id: "p1", name: "Meetings", billable: false, archived: false };
const myProjects = { items: [{ id: "p1", name: "Portal", code: "PRT", client_name: "Globex", tasks: [build, meetings] }] };
const todo = (id: string, title: string, over: Record<string, unknown> = {}) => ({
  id, title, day: TODAY, status: "open", logged_minutes: 0, logs: [], created_at: "2026-03-04T04:00:00Z", updated_at: "2026-03-04T04:00:00Z", ...over,
});
const day = (items: object[], carried: object[] = [], d = TODAY) => ({ day: d, today: TODAY, items, carried_over: carried });

describe("to-dos", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-03-04T10:00:00Z") });
  });
  afterEach(() => vi.useRealTimers());

  it("adds a to-do with a project task and estimate, ticks it off and reorders", async () => {
    const user = userEvent.setup();
    let items: Record<string, unknown>[] = [todo("a", "Write tests")];
    const created: Record<string, unknown>[] = [];
    const updated: Record<string, unknown>[] = [];
    let order: unknown;
    mockApi({
      ...base,
      "GET /me/projects": () => json(myProjects),
      "GET /me/todos": () => json(day(items)),
      "POST /me/todos": async (req) => {
        const body = (await req.json()) as Record<string, unknown>;
        created.push(body);
        const t = todo("b", body.title as string, { project_id: "p1", project_name: "Portal", task_id: "tk1", task_name: "Build", estimate_minutes: 90 });
        items = [...items, t];
        return json(t, 201);
      },
      "PUT /me/todos/a": async (req) => {
        const body = (await req.json()) as Record<string, unknown>;
        updated.push(body);
        items = items.map((x) => (x.id === "a" ? { ...x, status: body.done ? "done" : "open" } : x));
        return json(items.find((x) => x.id === "a"));
      },
      "PUT /me/todos/order": async (req) => {
        order = await req.json();
        return new Response(null, { status: 204 });
      },
    });
    renderAt("/todos");
    expect(await screen.findByRole("heading", { name: `Today, ${formatDate(TODAY)}` })).toBeInTheDocument();

    await user.type(screen.getByLabelText("What needs doing?"), "Fix login bug");
    await user.click(screen.getByRole("button", { name: "More details" }));
    await user.selectOptions(screen.getByLabelText("Project"), "p1");
    await user.selectOptions(screen.getByLabelText("Task"), "tk1");
    await user.type(screen.getByLabelText(/^Estimate/), "1:30");
    await user.click(screen.getByRole("button", { name: "Add" }));
    expect(await screen.findByText("Fix login bug")).toBeInTheDocument();
    expect(created[0]).toEqual({ title: "Fix login bug", day: TODAY, estimate_minutes: 90, project_id: "p1", task_id: "tk1" });
    expect(screen.getByText("Portal / Build")).toBeInTheDocument();
    expect(screen.getByText("Estimate 1:30")).toBeInTheDocument();

    await user.click(screen.getByLabelText("Write tests"));
    expect(updated[0]).toMatchObject({ title: "Write tests", day: TODAY, done: true });

    await user.click(await screen.findByRole("button", { name: "Move Fix login bug up" }));
    expect(order).toEqual({ day: TODAY, ids: ["b", "a"] });
  });

  it("shows overdue to-dos and moves carried-over ones to today", async () => {
    const user = userEvent.setup();
    let moved: Record<string, unknown> | undefined;
    const old = todo("c", "Send report", { day: "2026-03-02", due_date: "2026-03-03", status: "overdue" });
    mockApi({
      ...base,
      "GET /me/projects": () => json(myProjects),
      "GET /me/todos": () => json(day([], moved ? [] : [old])),
      "PUT /me/todos/c": async (req) => {
        moved = (await req.json()) as Record<string, unknown>;
        return json({ ...old, day: TODAY });
      },
    });
    renderAt("/todos");
    const carried = await screen.findByRole("region", { name: "Carried over (1)" });
    expect(within(carried).getByText("Overdue")).toBeInTheDocument();
    expect(within(carried).getByText(`Planned for ${formatDate("2026-03-02")}`)).toBeInTheDocument();
    await user.click(within(carried).getByRole("button", { name: "Move to today" }));
    expect(moved).toMatchObject({ title: "Send report", day: TODAY, due_date: "2026-03-03", done: false });
  });

  it("logs an unlinked to-do's time to a chosen task", async () => {
    const user = userEvent.setup();
    let logged: Record<string, unknown> | undefined;
    mockApi({
      ...base,
      "GET /me/projects": () => json(myProjects),
      "GET /me/todos": () =>
        json(day([logged ? todo("a", "Plan sprint", { logged_minutes: 30, task_id: "tk2", project_id: "p1", logs: [{ task_id: "tk2", date: TODAY, minutes: 30, week_start: "2026-03-02", logged_at: "2026-03-04T10:00:00Z" }] }) : todo("a", "Plan sprint")])),
      "POST /me/todos/a/log": async (req) => {
        logged = (await req.json()) as Record<string, unknown>;
        return json(todo("a", "Plan sprint", { logged_minutes: 30 }));
      },
    });
    renderAt("/todos");
    await user.click(await screen.findByRole("button", { name: "Log time" }));
    const form = screen.getByRole("form", { name: "Log time for Plan sprint" });
    const submit = within(form).getByRole("button", { name: "Log to timesheet" });
    expect(submit).toBeDisabled();
    await user.type(within(form).getByLabelText(/^Hours/), "0.5");
    await user.selectOptions(within(form).getByLabelText("Project"), "p1");
    await user.selectOptions(within(form).getByLabelText("Task"), "tk2");
    await user.click(submit);
    expect(logged).toEqual({ minutes: 30, task_id: "tk2", date: TODAY });
    expect(await screen.findByRole("link", { name: "Logged 0:30" })).toHaveAttribute("href", "/timesheets?week=2026-03-02");
  });

  it("shows today's to-dos on Home and adds one", async () => {
    const user = userEvent.setup();
    let items: Record<string, unknown>[] = [todo("a", "Write tests"), todo("d", "Done thing", { status: "done" })];
    mockApi({
      ...base,
      "GET /me/checkins": () => json({ date: TODAY, time_zone: "UTC", checked_in: false, checkins: [] }),
      "GET /inbox": () => json({ items: [] }),
      "GET /me/todos": () => json(day(items)),
      "POST /me/todos": async (req) => {
        const body = (await req.json()) as Record<string, unknown>;
        const t = todo("e", body.title as string);
        items = [...items, t];
        return json(t, 201);
      },
    });
    renderAt("/");
    const card = await screen.findByRole("region", { name: "My day" });
    expect(await within(card).findByText("Write tests")).toBeInTheDocument();
    expect(within(card).queryByText("Done thing")).not.toBeInTheDocument();
    expect(within(card).getByText("1 of 2 done")).toBeInTheDocument();
    await user.type(within(card).getByLabelText("Add a to-do for today"), "Call Max");
    await user.click(within(card).getByRole("button", { name: "Add" }));
    expect(await within(card).findByText("Call Max")).toBeInTheDocument();
  });
});
