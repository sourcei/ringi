import { expect, test } from "@playwright/test";

import { organisationInvite } from "./invite";
import { navLink, signOut } from "./session";

test("register an organisation, sign in and sign out", async ({ page }) => {
  const slug = `e2e-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
  const email = `admin@${slug}.example.com`;
  const password = "e2e-password-123456";

  await page.goto(organisationInvite(email));
  await page.getByLabel("Organisation name").fill("E2E Org");
  await page.getByLabel("Identifier").fill(slug);
  await page.getByLabel("Your full name").fill("Erin Admin");
  await expect(page.getByLabel("Your work email")).toHaveValue(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Create organisation" }).click();

  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await expect(page.getByText("Signing in to")).toBeVisible();
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();

  await expect(page.getByRole("heading", { name: "Welcome, Erin Admin" })).toBeVisible();
  await expect(await navLink(page, "Admin console")).toBeVisible();

  // The session survives a reload via the refresh token.
  await page.reload();
  await expect(page.getByRole("heading", { name: "Welcome, Erin Admin" })).toBeVisible();

  await signOut(page);
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
});

test("demo tenant admin can sign in", async ({ page }) => {
  await page.goto("/login");
  await page.getByLabel("Organisation identifier").fill("demo");
  await page.getByLabel("Email").fill("admin@demo.ringi.local");
  await page.getByLabel("Password").fill(process.env.RINGI_DEMO_PASSWORD ?? "ringi-demo-password");
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Welcome, Demo Admin" })).toBeVisible();
});
