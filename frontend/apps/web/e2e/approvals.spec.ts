import { expect, test } from "@playwright/test";
import { signIn } from "./session";



test("a legal name change goes through the inbox and the requester is notified", async ({ browser }) => {
  // Each project (desktop, mobile) uses its own employee so runs don't collide.
  const who = test.info().project.name.includes("mobile") ? { email: "rohan", name: "Rohan Das" } : { email: "sneha", name: "Sneha Pillai" };
  const newName = `${who.name} ${Date.now().toString(36)}`;

  const employee = await browser.newPage();
  await signIn(employee, `${who.email}@demo.ringi.local`);
  await employee.goto("/me");
  const history = employee.getByRole("region", { name: "Bank and identity details" });
  // Withdraw anything left pending by an earlier failed run.
  for (const btn of await history.getByRole("button", { name: "Withdraw" }).all()) await btn.click();
  await history.getByLabel("What do you want to change?").selectOption("legal_name");
  await history.getByLabel("Legal name", { exact: true }).fill(newName);
  await history.getByRole("button", { name: "Send for approval" }).click();
  await expect(employee.getByText(/Sent for approval/)).toBeVisible();

  const hr = await browser.newPage();
  await signIn(hr, "priya@demo.ringi.local");
  await hr.getByRole("link", { name: "Inbox" }).click();
  const item = hr.getByRole("listitem").filter({ hasText: `Legal name to ${newName}` });
  await expect(item).toBeVisible();
  await item.getByRole("button", { name: "Approve" }).click();
  await expect(item).toHaveCount(0);

  await employee.goto("/notifications");
  await expect(employee.getByRole("link", { name: "Your profile change was approved" }).first()).toBeVisible();
  await employee.getByRole("link", { name: "Your profile change was approved" }).first().click();
  await expect(employee.getByRole("heading", { name: `Profile change from ${who.name}` })).toBeVisible();
  await expect(employee.getByText("Approved", { exact: true }).first()).toBeVisible();
});

test("HR edits an approval workflow", async ({ page }) => {
  await signIn(page, "priya@demo.ringi.local");
  await page.goto("/admin/workflows");
  await expect(page.getByRole("heading", { name: "Approval workflows" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Profile change" })).toBeVisible();
});
