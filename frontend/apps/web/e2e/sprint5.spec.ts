import { expect, test, type APIRequestContext } from "@playwright/test";
import { demoPassword, navigate, signIn } from "./session";



async function token(request: APIRequestContext, who: string): Promise<string> {
  const res = await request.post("/api/v1/auth/login", { data: { tenant: "demo", email: `${who}@demo.ringi.local`, password: demoPassword } });
  expect(res.ok()).toBeTruthy();
  return ((await res.json()) as { access_token: string }).access_token;
}

/** Applies for a day of unpaid leave on a free weekday next year. */
async function applyLeave(request: APIRequestContext, who: string): Promise<void> {
  const auth = { Authorization: `Bearer ${await token(request, who)}` };
  const types = (await (await request.get("/api/v1/leave-types", { headers: auth })).json()) as { items: { id: string; code: string }[] };
  const unpaid = types.items.find((t) => t.code === "UL")!.id;
  for (let attempt = 0; attempt < 10; attempt++) {
    const d = new Date(Date.UTC(new Date().getUTCFullYear() + 1, 0, 4));
    d.setUTCDate(d.getUTCDate() + Math.floor(Math.random() * 300));
    while (d.getUTCDay() === 0 || d.getUTCDay() === 6) d.setUTCDate(d.getUTCDate() + 1);
    const day = d.toISOString().slice(0, 10);
    const res = await request.post("/api/v1/leave-requests", {
      headers: { ...auth, "Idempotency-Key": crypto.randomUUID() },
      data: { leave_type_id: unpaid, start_date: day, end_date: day, reason: "Bulk approve test" },
    });
    if (res.status() === 201) return;
  }
  throw new Error(`could not apply for leave as ${who}`);
}

test("a manager approves several requests at once", async ({ page, request }) => {
  const mobile = test.info().project.name.includes("mobile");
  const people = mobile ? [{ id: "meera", name: "Meera Krishnan" }, { id: "aditya", name: "Aditya Joshi" }] : [{ id: "sneha", name: "Sneha Pillai" }, { id: "rohan", name: "Rohan Das" }];
  for (const p of people) await applyLeave(request, p.id);

  await signIn(page, "arjun@demo.ringi.local");
  // The home page shows what's waiting and the team's day.
  await expect(page.getByRole("link", { name: /^Review \d+ requests?$/ })).toBeVisible();
  await expect(page.getByRole("region", { name: "Your team today" })).toBeVisible();

  await page.getByRole("link", { name: "Inbox", exact: true }).first().click();
  for (const p of people) {
    await page.getByRole("checkbox", { name: `Select leave request from ${p.name}` }).first().check();
  }
  await page.getByRole("button", { name: /^Approve \d+ requests$/ }).click();
  await expect(page.getByText(/Approved \d+ requests?\./)).toBeVisible();
});

test("HR downloads reports as CSV", async ({ page }) => {
  await signIn(page, "priya@demo.ringi.local");
  await navigate(page, "Reports");
  await expect(page.getByRole("table")).toBeVisible();
  await expect(page.getByRole("rowheader", { name: /Kavya Iyer/ }).first()).toBeVisible();
  const [leaveCsv] = await Promise.all([page.waitForEvent("download"), page.getByRole("link", { name: "Download CSV" }).click()]);
  expect(leaveCsv.suggestedFilename()).toMatch(/^leave-balances-\d{4}-\d{2}-\d{2}\.csv$/);

  await page.getByRole("main").getByRole("link", { name: "Attendance", exact: true }).click();
  await expect(page.getByRole("columnheader", { name: "Worked" })).toBeVisible();
  const [attCsv] = await Promise.all([page.waitForEvent("download"), page.getByRole("link", { name: "Download CSV" }).click()]);
  expect(attCsv.suggestedFilename()).toMatch(/^attendance-.*\.csv$/);
  const body = await (await attCsv.createReadStream()).toArray();
  expect(Buffer.concat(body).toString("utf8")).toContain("employee_code,employee_name,department,present");
});

test("HR sees the setup guide", async ({ page }) => {
  await signIn(page, "priya@demo.ringi.local");
  await page.goto("/admin");
  // The demo organisation is fully set up, so the guide is folded away.
  await expect(page.getByText("All set")).toBeVisible();
  await page.getByText("Set up your organisation").click();
  await expect(page.getByRole("link", { name: "Create a default shift" })).toBeVisible();
});

test("the app installs and works offline-ready", async ({ browser }) => {
  test.skip(test.info().project.name.includes("mobile"), "one browser is enough");
  const context = await browser.newContext({ permissions: ["notifications"] });
  const page = await context.newPage();
  await page.goto("/login");
  const manifest = await page.locator('link[rel="manifest"]').getAttribute("href");
  expect(manifest).toBe("/manifest.webmanifest");
  const active = await page.evaluate(async () => {
    const reg = await navigator.serviceWorker.ready;
    return !!reg.active;
  });
  expect(active).toBe(true);
  await signIn(page, "kavya@demo.ringi.local");
  await page.goto("/notifications");
  // Headless Chromium reports notifications as denied even when granted, so
  // accept the explanation shown in that case.
  await expect(page.getByRole("button", { name: "Turn on for this device" }).or(page.getByText(/Notifications are blocked for Ringi/))).toBeVisible();
  await expect(page.getByRole("columnheader", { name: "Device" })).toBeVisible();
  await context.close();
});
