import { expect, test, type APIRequestContext } from "@playwright/test";
import { demoPassword, signIn } from "./session";



/** Withdraws or cancels the employee's open requests left by earlier runs. */
async function clearLeave(request: APIRequestContext, who: string) {
  const login = await request.post("/api/v1/auth/login", { data: { tenant: "demo", email: `${who}@demo.ringi.local`, password: demoPassword } });
  const headers = { Authorization: `Bearer ${((await login.json()) as { access_token: string }).access_token}` };
  const list = (await (await request.get("/api/v1/leave-requests?limit=100", { headers })).json()) as { items: { id: string; status: string }[] };
  for (const r of list.items.filter((r) => r.status === "pending" || r.status === "approved")) {
    await request.post(`/api/v1/leave-requests/${r.id}/cancel`, { headers: { ...headers, "Idempotency-Key": crypto.randomUUID() }, data: {} });
  }
}

test("leave is quoted, approved by the manager and cancelled by the employee", async ({ browser, request }) => {
  // Each project uses its own employee and date so parallel runs don't overlap.
  const mobile = test.info().project.name.includes("mobile");
  const who = mobile ? { email: "neha", name: "Neha Kulkarni", date: "2027-01-13" } : { email: "kavya", name: "Kavya Iyer", date: "2027-01-12" };

  await clearLeave(request, who.email);
  const employee = await browser.newPage();
  await signIn(employee, `${who.email}@demo.ringi.local`);
  await employee.goto("/leave");
  const mine = employee.getByRole("region", { name: "Your requests" });
  await expect(employee.getByRole("region", { name: "Balances" }).getByText("Annual leave")).toBeVisible();
  const form = employee.getByRole("region", { name: "Ask for leave" });
  await form.getByLabel("Type of leave").selectOption({ label: "Annual leave" });
  // On a reused database an earlier run may already hold the date; move on a week.
  const sent = form.getByText(/Sent for approval/);
  const taken = form.getByText("You already have leave on some of these days.");
  for (let week = 0; week < 8; week++) {
    const d = new Date(`${who.date}T00:00:00Z`);
    d.setUTCDate(d.getUTCDate() + 7 * week);
    const day = d.toISOString().slice(0, 10);
    await form.getByLabel("First day").fill(day);
    await form.getByLabel("Last day").fill(day);
    const quote = form.getByText("This takes 1 day.");
    const holiday = form.getByText("These dates are all weekly offs or holidays.");
    await expect(quote.or(taken).or(holiday).first()).toBeVisible();
    // The day count can show alongside the overlap warning; the warning wins.
    if ((await taken.isVisible()) || (await holiday.isVisible())) continue;
    await form.getByLabel("Reason (optional; your approver sees it)").fill("Family visit");
    await form.getByRole("button", { name: "Send for approval" }).click();
    await expect(sent.or(taken)).toBeVisible();
    if (await sent.isVisible()) break;
  }
  await expect(sent).toBeVisible();
  // A reused database may still hold requests from an earlier failed run.
  await expect(mine.getByText("Waiting for approval").first()).toBeVisible();

  const manager = await browser.newPage();
  await signIn(manager, "arjun@demo.ringi.local");
  await manager.getByRole("link", { name: "Inbox" }).click();
  const item = manager.getByRole("listitem").filter({ hasText: who.name }).filter({ hasText: "Family visit" });
  await expect(item).toBeVisible();
  await item.getByRole("button", { name: "Approve" }).click();
  await expect(item).toHaveCount(0);

  await employee.reload();
  // Newest first; a reused database may hold approved leave from earlier runs.
  const row = mine.getByRole("row").filter({ hasText: "Approved" }).first();
  await expect(row).toBeVisible();
  await row.getByRole("button", { name: "Cancel leave" }).click();
  await expect(mine.getByText("Cancelled").first()).toBeVisible();
});

test("HR sees leave types and the demo policy", async ({ page }) => {
  await signIn(page, "priya@demo.ringi.local");
  await page.goto("/admin/leave");
  await expect(page.getByRole("heading", { name: "Leave types and policies" })).toBeVisible();
  await expect(page.getByRole("cell", { name: "Sick leave", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Standard" })).toBeVisible();
});
