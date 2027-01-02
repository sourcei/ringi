import { fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { json, mockApi, renderAt, session, tokens } from "./test/helpers";

const base = {
  "POST /auth/refresh": () => json(tokens),
  "GET /notifications": () => json({ items: [], unread_count: 0 }),
  "GET /auth/session": () => json(session(["employee"])),
};
const project = { id: "p1", key: "PRT", name: "Portal", track_time: true, archived: false, created_at: "2026-03-01T00:00:00Z", updated_at: "2026-03-01T00:00:00Z" };
const columns = [
  { id: "c1", name: "To do", category: "todo" },
  { id: "c2", name: "Doing", category: "in_progress" },
  { id: "c3", name: "Done", category: "done" },
];
const issue = (n: number, title: string, over: Record<string, unknown> = {}) => ({
  id: `i${n}`, key: `PRT-${n}`, number: n, project_id: "p1", title, type: "task", priority: "medium", column_id: "c1", labels: [], can_delete: true,
  created_at: "2026-03-01T00:00:00Z", updated_at: "2026-03-01T00:00:00Z", ...over,
});
const members = [{ employee_id: "e1", employee_name: "Eve Test", lead: false }, { employee_id: "e2", employee_name: "Max Test", lead: true }];
const board = (issues: object[], over: Record<string, unknown> = {}) => ({ project, columns, issues, members, can_manage: false, ...over });
const titles = (column: string) => within(screen.getByRole("region", { name: new RegExp(`^${column}`) })).queryAllByRole("link").map((l) => l.textContent);

describe("planner", () => {
  it("moves issues with the keyboard, keeps the focus, and undoes a refused move", async () => {
    const user = userEvent.setup();
    let issues = [issue(1, "One"), issue(2, "Two"), issue(3, "Three")];
    const moves: unknown[] = [];
    let refuse = false;
    mockApi({
      ...base,
      "GET /projects/p1/board": () => json(board(issues)),
      "POST /issues/i1/move": async (req) => {
        const body = (await req.json()) as { column_id: string; before_id?: string };
        moves.push(body);
        if (refuse) return json({ type: "/problems/project_archived", title: "x", status: 409, code: "project_archived" }, 409);
        const moved = { ...issues.find((i) => i.id === "i1"), column_id: body.column_id } as (typeof issues)[number];
        const rest = issues.filter((i) => i.id !== "i1");
        const at = body.before_id ? rest.findIndex((i) => i.id === body.before_id) : rest.length;
        issues = [...rest.slice(0, at), moved, ...rest.slice(at)];
        return json(moved);
      },
    });
    renderAt("/projects/p1");
    (await screen.findByRole("link", { name: "One" })).focus();
    await user.keyboard("{Shift>}{ArrowDown}{/Shift}");
    expect(titles("To do")).toEqual(["Two", "One", "Three"]);
    await vi.waitFor(() => expect(moves).toEqual([{ column_id: "c1", before_id: "i3" }]));
    await user.keyboard("{Shift>}{ArrowRight}{/Shift}");
    expect(titles("Doing")).toEqual(["One"]);
    expect(screen.getByRole("link", { name: "One" })).toHaveFocus();
    expect(screen.getByText("PRT-1 moved to Doing, 1 of 1")).toBeInTheDocument();
    await vi.waitFor(() => expect(moves[1]).toEqual({ column_id: "c2" }));

    refuse = true;
    await user.keyboard("{Shift>}{ArrowRight}{/Shift}");
    expect(await screen.findByRole("alert")).toHaveTextContent("archived");
    await vi.waitFor(() => expect(titles("Doing")).toEqual(["One"]));
  });

  it("moves an issue by dragging it to another column", async () => {
    const moves: unknown[] = [];
    mockApi({
      ...base,
      "GET /projects/p1/board": () => json(board([issue(1, "One"), issue(2, "Two", { column_id: "c2" })])),
      "POST /issues/i1/move": async (req) => {
        moves.push(await req.json());
        return json(issue(1, "One", { column_id: "c2" }));
      },
    });
    renderAt("/projects/p1");
    const card = (await screen.findByRole("link", { name: "One" })).closest("li") as HTMLElement;
    const doing = screen.getByRole("region", { name: /^Doing/ });
    const dataTransfer = { setData: vi.fn(), effectAllowed: "" };
    fireEvent.dragStart(card, { dataTransfer });
    fireEvent.dragOver(doing, { dataTransfer });
    fireEvent.drop(doing, { dataTransfer });
    await vi.waitFor(() => expect(moves).toEqual([{ column_id: "c2" }]));
  });

  it("adds from a column and filters by assignee", async () => {
    const user = userEvent.setup();
    let issues: object[] = [issue(1, "One", { assignee_id: "e1", assignee_name: "Eve Test" })];
    let created: unknown;
    mockApi({
      ...base,
      "GET /projects/p1/board": () => json(board(issues)),
      "POST /projects/p1/issues": async (req) => {
        created = await req.json();
        const i = issue(2, "Quick one");
        issues = [...issues, i];
        return json(i, 201);
      },
    });
    renderAt("/projects/p1");
    await user.click(await screen.findByRole("button", { name: "Add issue to To do" }));
    await user.type(screen.getByLabelText("Title"), "Quick one{Enter}");
    expect(await screen.findByRole("link", { name: "Quick one" })).toBeInTheDocument();
    expect(created).toEqual({ title: "Quick one", type: "task", priority: "medium", column_id: "c1" });
    await user.selectOptions(screen.getByLabelText("Assignee"), "e1");
    expect(titles("To do")).toEqual(["One"]);
    expect(screen.queryByRole("link", { name: "Project settings" })).not.toBeInTheDocument();
  });

  it("edits an issue, moving it when the column changes", async () => {
    const user = userEvent.setup();
    let saved: unknown;
    let moved: unknown;
    const one = issue(1, "One", { estimate_minutes: 90, labels: ["api"] });
    mockApi({
      ...base,
      "GET /projects/p1/board": () => json(board([one])),
      "GET /issues/i1": () => json(one),
      "PUT /issues/i1": async (req) => {
        saved = await req.json();
        return json({ ...one, title: "Uno" });
      },
      "POST /issues/i1/move": async (req) => {
        moved = await req.json();
        return json({ ...one, title: "Uno", column_id: "c3" });
      },
    });
    renderAt("/projects/p1/issues/i1");
    const title = await screen.findByLabelText("Title");
    await user.clear(title);
    await user.type(title, "Uno");
    await user.type(screen.getByLabelText(/^Labels/), ", web");
    await user.selectOptions(screen.getByLabelText("Column"), "c3");
    await user.clear(screen.getByLabelText(/^Estimate/));
    await user.type(screen.getByLabelText(/^Estimate/), "soon");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByText("Enter hours such as 1:30, 4h or 45m.")).toBeInTheDocument();
    expect(saved).toBeUndefined();
    await user.clear(screen.getByLabelText(/^Estimate/));
    await user.type(screen.getByLabelText(/^Estimate/), "2h");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("Saved.")).toBeInTheDocument();
    expect(saved).toEqual({ title: "Uno", type: "task", priority: "medium", estimate_minutes: 120, labels: ["api", "web"] });
    expect(moved).toEqual({ column_id: "c3" });
  });

  it("lets a lead name other leads and change columns", async () => {
    const user = userEvent.setup();
    const bodies: Record<string, unknown> = {};
    const detail = { ...project, tasks: [], members };
    mockApi({
      ...base,
      "GET /projects/p1": () => json(detail),
      "GET /projects/p1/people": () => json({ items: [{ employee_id: "e3", employee_name: "Nia Test" }] }),
      "GET /projects/p1/board": () => json(board([], { can_manage: true })),
      "PUT /projects/p1/members": async (req) => {
        bodies.members = await req.json();
        return json(detail);
      },
      "PUT /projects/p1/columns": async (req) => {
        bodies.columns = await req.json();
        return json({ type: "/problems/column_not_empty", title: "x", status: 409, code: "column_not_empty" }, 409);
      },
    });
    renderAt("/projects/p1/settings");
    await user.click(await screen.findByLabelText("Nia Test"));
    await user.click(screen.getByLabelText("Nia Test leads"));
    await user.click(screen.getByRole("button", { name: "Save members" }));
    await vi.waitFor(() => expect(bodies.members).toEqual({ employee_ids: ["e1", "e2", "e3"], lead_ids: ["e2", "e3"] }));

    await user.click(await screen.findByRole("button", { name: "Move Doing up" }));
    await user.click(screen.getByRole("button", { name: "Remove To do" }));
    await user.click(screen.getByRole("button", { name: "Save columns" }));
    expect(await screen.findByText(/Move the issues out of a column/)).toBeInTheDocument();
    expect(bodies.columns).toEqual({ columns: [{ id: "c2", name: "Doing", category: "in_progress" }, { id: "c3", name: "Done", category: "done" }] });
  });
});
