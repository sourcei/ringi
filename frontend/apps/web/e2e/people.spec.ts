import { expect, test } from "@playwright/test";
import { navigate, signIn } from "./session";



test("an admin sets up the organisation and adds an employee", async ({ page }) => {
  await signIn(page, "admin@demo.ringi.local");
  await navigate(page, "Admin console");
  await expect(page.getByRole("heading", { name: "Companies" })).toBeVisible();
  await expect(page.getByRole("cell", { name: "Bengaluru", exact: true })).toBeVisible();

  const desig = `Analyst ${Date.now().toString(36)}`;
  await page.getByRole("button", { name: "Add designation" }).click();
  const form = page.locator(".org-form");
  await form.getByLabel("Name").fill(desig);
  await form.getByRole("button", { name: "Add" }).click();
  await expect(page.getByRole("cell", { name: desig, exact: true })).toBeVisible();

  await navigate(page, "People");
  // Search, because reruns on a reused database add more people to page one.
  await page.getByLabel("Search by name, code or email").fill("Priya");
  await expect(page.getByRole("link", { name: "Priya Nair" })).toBeVisible();
  await page.getByRole("link", { name: "Add employee" }).click();
  const code = `E2E${Date.now().toString(36).toUpperCase()}`;
  await page.getByLabel("Employee code").fill(code);
  await page.getByLabel("First name").fill("Esha");
  await page.getByLabel("Last name").fill("Example");
  await page.getByLabel("Date of joining").fill("2026-02-02");
  await page.getByLabel("Designation").selectOption({ label: desig });
  await page.getByRole("button", { name: "Create employee" }).click();
  await expect(page.getByRole("heading", { name: "Esha Example" })).toBeVisible();
  await expect(page.getByText(code)).toBeVisible();
});

test("a manager sees only their reporting tree", async ({ page }) => {
  await signIn(page, "arjun@demo.ringi.local");
  await navigate(page, "People");
  await expect(page.getByRole("link", { name: "Tara Bose" })).toBeVisible(); // indirect report
  await expect(page.getByRole("link", { name: "Priya Nair" })).toHaveCount(0);
});

test("an employee updates their profile and asks to change bank details", async ({ page }) => {
  await signIn(page, "kavya@demo.ringi.local");
  await navigate(page, "My profile");
  await expect(page.getByRole("heading", { name: "Kavya Iyer" })).toBeVisible();
  await page.getByRole("textbox", { name: "Phone", exact: true }).first().fill("+91 98450 00000");
  await page.getByRole("button", { name: "Save" }).first().click();
  await expect(page.getByText("Saved.").first()).toBeVisible();

  const changes = page.getByRole("region", { name: "Bank and identity details" });
  await changes.getByLabel("What do you want to change?").selectOption("bank_account");
  await changes.getByLabel("Account holder").fill("Kavya Iyer");
  await changes.getByLabel("Bank", { exact: true }).fill("HDFC Bank");
  await changes.getByLabel("Account number").fill(`5010${Date.now().toString().slice(-8)}`);
  await changes.getByLabel("Bank code", { exact: true }).fill("HDFC0001234");
  await changes.getByRole("button", { name: "Send for approval" }).click();
  await expect(page.getByText(/Sent for approval|already have a pending request/)).toBeVisible();
});
