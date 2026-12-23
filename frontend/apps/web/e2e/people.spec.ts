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

test("HR imports employees from a CSV file", async ({ page }, info) => {
  test.skip(info.project.name !== "chromium", "Creates employees; once per run is enough.");
  const tag = Date.now().toString(36).toUpperCase();
  const header =
    "employee_code,first_name,last_name,work_email,date_of_joining,company,branch,department,designation,manager_code,employment_type,phone,date_of_birth,gender\n";
  const csv =
    header +
    `I${tag}1,Ira,Import,ira.${tag.toLowerCase()}@demo.ringi.local,2026-12-01,Demo Company,Bengaluru,,,E001,full_time,,,\n` +
    `I${tag}2,Ivo,Import,ivo.${tag.toLowerCase()}@demo.ringi.local,2026-12-01,Demo Company,Dubai,,,I${tag}1,full_time,,,\n`;
  await signIn(page, "admin@demo.ringi.local");
  await page.goto("/people/import");

  // A broken file imports nothing and says which row is wrong.
  await page.getByLabel("Or paste CSV").fill(header + `X${tag},No,Date,x.${tag.toLowerCase()}@demo.ringi.local,not-a-date,Demo Company,Bengaluru,,,,full_time,,,\n`);
  await page.getByRole("button", { name: "Check file" }).click();
  await expect(page.getByText(/Found 1 problem/)).toBeVisible();

  await page.locator("#import-file").setInputFiles({ name: "people.csv", mimeType: "text/csv", buffer: Buffer.from(csv) });
  await page.getByRole("button", { name: "Check file" }).click();
  await expect(page.getByText("2 employees are ready to import.")).toBeVisible();
  await page.getByRole("button", { name: "Import", exact: true }).click();
  await expect(page.getByText("Imported 2 employees.")).toBeVisible();
});
