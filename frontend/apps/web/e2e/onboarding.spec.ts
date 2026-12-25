import { expect, test } from "@playwright/test";

import { organisationInvite } from "./invite";
import { navigate } from "./session";

// A new organisation signs up and follows the setup guide's first steps.
test("a new organisation signs up and starts the setup guide", async ({ page }) => {
  const slug = `onb-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
  const email = `owner@${slug}.example.com`;
  const password = "onboarding-password-123";

  await page.goto(organisationInvite(email));
  await page.getByLabel("Organisation name").fill("Onboarding Org");
  await page.getByLabel("Identifier").fill(slug);
  await page.getByLabel("Your full name").fill("Omar Owner");
  await expect(page.getByLabel("Your work email")).toHaveValue(email);
  await page.getByLabel("Password", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Create organisation" }).click();
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Welcome, Omar Owner" })).toBeVisible();

  await navigate(page, "Admin console");
  const guide = page.locator(".setup");
  const step = (name: string) => guide.getByRole("listitem").filter({ hasText: name });
  await expect(step("Add your company")).toContainText("Next");
  await expect(step("Add a branch with its time zone")).toContainText("To do");

  await page.getByRole("button", { name: "Add company" }).click();
  const form = page.locator(".org-form");
  await form.getByLabel("Name", { exact: true }).fill("Onboarding Pvt Ltd");
  await form.getByLabel(/^Country/).selectOption("IN");
  await form.getByLabel(/^Currency/).selectOption("INR");
  await form.getByRole("button", { name: "Add" }).click();
  await expect(page.getByRole("cell", { name: "Onboarding Pvt Ltd", exact: true })).toBeVisible();

  // The guide moves on to the next step.
  await expect(step("Add your company")).toContainText("Done");
  await expect(step("Add a branch with its time zone")).toContainText("Next");

  // A new organisation is isolated: none of the demo tenant's people show.
  await navigate(page, "People");
  await page.getByLabel("Search by name, code or email").fill("Priya");
  await expect(page.getByText("No one matches that search.")).toBeVisible();
  await expect(page.getByText("Priya Nair")).toHaveCount(0);
});
