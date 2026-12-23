import { expect, type Locator, type Page } from "@playwright/test";

export const demoPassword = process.env.RINGI_DEMO_PASSWORD ?? "ringi-demo-password";

/**
 * Signs in from the sign-in page. The page asks for the organisation only
 * when it can't tell (a device that signed in before remembers it), so the
 * identifier is filled in only when the box is shown.
 */
export async function signIn(page: Page, email: string, password = demoPassword, organisation = "demo") {
  await page.goto("/login");
  const box = page.getByLabel("Organisation identifier");
  const known = page.getByRole("heading", { name: /^Sign in to / });
  await expect(box.or(known)).toBeVisible();
  if (await box.isVisible()) {
    await box.fill(organisation);
  }
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: /^Welcome/ })).toBeVisible();
}

/**
 * Returns a main-navigation link that can be clicked. On phones most pages
 * sit behind the "More" tab, so it opens that sheet first when the link isn't
 * visible in the rail or the tab bar.
 */
export async function navLink(page: Page, name: string): Promise<Locator> {
  const visible = page.getByRole("link", { name, exact: true }).locator("visible=true").first();
  const more = page.getByRole("button", { name: "More" }).locator("visible=true");
  await expect(visible.or(more).first()).toBeVisible();
  if (await visible.isVisible()) {
    return visible;
  }
  await more.click();
  return page.getByRole("dialog", { name: "More" }).getByRole("link", { name, exact: true });
}

/** Opens a page from the main navigation. */
export async function navigate(page: Page, name: string) {
  await (await navLink(page, name)).click();
}

/** Signs out from the rail on wide screens or the "More" sheet on phones. */
export async function signOut(page: Page) {
  const visible = page.getByRole("button", { name: "Sign out" }).locator("visible=true").first();
  const more = page.getByRole("button", { name: "More" }).locator("visible=true");
  await expect(visible.or(more).first()).toBeVisible();
  if (await visible.isVisible()) {
    await visible.click();
  } else {
    await more.click();
    await page.getByRole("dialog", { name: "More" }).getByRole("button", { name: "Sign out" }).click();
  }
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
}
