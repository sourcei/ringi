import { expect, test } from "@playwright/test";
import { signIn, signOut } from "./session";



test("check in and out at a geofenced branch", async ({ browser }) => {
  const mobile = test.info().project.name.includes("mobile");
  // Dubai's branch enforces a 300 m geofence; stand in the office.
  const context = await browser.newContext({ geolocation: { latitude: 25.2049, longitude: 55.2709, accuracy: 10 }, permissions: ["geolocation"] });
  const page = await context.newPage();
  await signIn(page, mobile ? "layla@demo.ringi.local" : "omar@demo.ringi.local");
  await page.goto("/attendance");
  await expect(page.getByText("Your workplace checks your location when you check in or out.")).toBeVisible();
  const button = page.getByRole("button", { name: /^Check (in|out)$/ });
  const before = await button.textContent();
  await button.click();
  // The state flips, unless an earlier run punched less than a minute ago.
  const flipped = page.getByRole("button", { name: before === "Check in" ? "Check out" : "Check in" });
  const tooSoon = page.getByText("You checked in or out less than a minute ago.");
  await expect(flipped.or(tooSoon)).toBeVisible();
  if (await flipped.isVisible()) {
    await expect(page.getByText(before === "Check in" ? /Checked in since/ : /Checked out at/)).toBeVisible();
  }
  await context.close();
});

test("a missed check-in is corrected and approved by the manager", async ({ browser }) => {
  const mobile = test.info().project.name.includes("mobile");
  const who = mobile ? { email: "aditya", name: "Aditya Joshi" } : { email: "vikram", name: "Vikram Singh" };
  // A weekday about a week ago.
  const d = new Date();
  d.setDate(d.getDate() - 7);
  while (d.getDay() === 0 || d.getDay() === 6) d.setDate(d.getDate() - 1);
  const label = new RegExp(`(${d.getDate()} ${d.toLocaleString("en-GB", { month: "short" })}|${d.toLocaleString("en-US", { month: "short" })} ${d.getDate()}),? ${d.getFullYear()}`);
  const reason = `Badge reader down ${Date.now().toString(36)}`;

  const employee = await browser.newPage();
  await signIn(employee, `${who.email}@demo.ringi.local`);
  await employee.goto("/attendance");
  const corrections = employee.getByRole("region", { name: "Your corrections" });
  if (await corrections.isVisible()) for (const btn of await corrections.getByRole("button", { name: "Withdraw" }).all()) await btn.click();
  if (d.getMonth() !== new Date().getMonth()) await employee.getByRole("button", { name: "Previous month" }).click();
  await employee.getByRole("button", { name: label }).first().click();
  await employee.getByLabel("Check-in time").fill("09:20");
  await employee.getByLabel("What happened?").fill(reason);
  await employee.getByRole("button", { name: "Send for approval" }).click();
  await expect(employee.getByText("Sent for approval.")).toBeVisible();

  const manager = await browser.newPage();
  await signIn(manager, "arjun@demo.ringi.local");
  await manager.getByRole("link", { name: "Inbox" }).click();
  const item = manager.getByRole("listitem").filter({ hasText: who.name }).filter({ hasText: reason });
  await expect(item).toBeVisible();
  await expect(item.getByText(/in at 09:20/)).toBeVisible();
  await item.getByRole("button", { name: "Approve" }).click();
  await expect(item).toHaveCount(0);

  await employee.reload();
  await expect(employee.getByRole("region", { name: "Your corrections" }).getByText("Approved").first()).toBeVisible();
});

test("managers see their team's month and HR manages shifts", async ({ page }) => {
  await signIn(page, "arjun@demo.ringi.local");
  await page.goto("/attendance/team");
  await expect(page.getByRole("table", { name: /Team attendance in/ })).toBeVisible();
  await expect(page.getByRole("rowheader", { name: "Kavya Iyer" })).toBeVisible();

  await signOut(page);
  await signIn(page, "priya@demo.ringi.local");
  await page.goto("/admin/shifts");
  await expect(page.getByRole("cell", { name: /^US hours/ }).first()).toBeVisible();
  await expect(page.getByRole("cell", { name: "Karan Malhotra", exact: true })).toBeVisible();
});
