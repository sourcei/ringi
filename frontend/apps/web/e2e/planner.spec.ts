import { expect, test } from "@playwright/test";

import { navigate, signIn } from "./session";

test("a manager creates a project and moves an issue across its board", async ({ page }, info) => {
  await signIn(page, "arjun@demo.ringi.local");
  await navigate(page, "Projects");
  await page.getByRole("button", { name: "New project" }).click();
  const name = `Board ${info.project.name} ${Date.now()}`;
  await page.getByLabel("Name", { exact: true }).fill(name);
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("heading", { name, level: 1 })).toBeVisible();

  const column = (c: string) => page.getByRole("region", { name: new RegExp(`^${c}`) });
  await page.getByRole("button", { name: "Add issue to To do" }).click();
  for (const title of ["First issue", "Second issue"]) {
    await page.getByLabel("Title").fill(title);
    await page.getByLabel("Title").press("Enter");
    await expect(column("To do").getByRole("link", { name: title })).toBeVisible();
  }

  // With a mouse: drag. On a phone: change the column on the issue.
  const moved = page.waitForResponse((r) => r.url().endsWith("/move") && r.ok());
  if (info.project.name === "mobile") {
    await column("To do").getByRole("link", { name: "First issue" }).click();
    await page.getByLabel("Column").selectOption({ label: "In progress" });
    await page.getByRole("button", { name: "Save" }).click();
    await moved;
    await page.getByRole("link", { name }).click();
  } else {
    await column("To do").getByRole("listitem").filter({ hasText: "First issue" }).dragTo(column("In progress"));
    await moved;
  }
  await page.reload();
  await expect(column("In progress").getByRole("link", { name: "First issue" })).toBeVisible();
  await expect(column("To do").getByRole("link", { name: "Second issue" })).toBeVisible();
});
