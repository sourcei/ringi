import { expect, test, type APIRequestContext } from "@playwright/test";
import { demoPassword, signIn, signOut } from "./session";

// Reads emails from Mailpit, the development mail catcher (make dev).
const mailpit = process.env.E2E_MAILPIT_URL ?? "http://localhost:8025";

/** Waits for the newest email to address and returns the Ringi link in it. */
async function linkFor(request: APIRequestContext, address: string, after: number): Promise<string> {
  for (let i = 0; i < 40; i++) {
    const res = await request.get(`${mailpit}/api/v1/search?query=${encodeURIComponent(`to:${address}`)}`);
    const found = (await res.json()) as { messages: { ID: string; Created: string }[] };
    const fresh = found.messages.find((m) => Date.parse(m.Created) >= after);
    if (fresh) {
      const msg = (await (await request.get(`${mailpit}/api/v1/message/${fresh.ID}`)).json()) as { Text: string };
      const m = /https?:\/\/\S+\/set-password#token=\S+/.exec(msg.Text);
      if (m) return new URL(m[0]).pathname + new URL(m[0]).hash;
    }
    await new Promise((r) => setTimeout(r, 500));
  }
  throw new Error(`no email to ${address}`);
}


test("HR invites a new employee, who sets a password and later resets it", async ({ browser, request }) => {
  test.skip(test.info().project.name.includes("mobile"), "one run is enough; the screens are covered on mobile elsewhere");
  const id = Date.now().toString(36);
  const email = `invitee-${id}@demo.ringi.local`;

  const hr = await browser.newPage();
  await signIn(hr, "priya@demo.ringi.local", demoPassword);
  await expect(hr.getByRole("heading", { name: /^Welcome/ })).toBeVisible();
  await hr.goto("/people/new");
  await hr.getByLabel("Employee code").fill(`INV${id.toUpperCase()}`);
  await hr.getByLabel("First name").fill("Ivo");
  await hr.getByLabel("Last name").fill("Invitee");
  await hr.getByLabel("Work email").fill(email);
  await hr.getByLabel("Date of joining").fill("2026-02-02");
  await hr.getByRole("button", { name: "Create employee" }).click();
  await expect(hr.getByRole("heading", { name: "Ivo Invitee" })).toBeVisible();

  const sentAt = Date.now() - 1000;
  await hr.getByRole("button", { name: "Send invitation" }).click();
  await expect(hr.getByText(`Invitation sent to ${email}.`)).toBeVisible();

  // The invitee opens the emailed link and chooses a password.
  const invitee = await browser.newPage();
  await invitee.goto(await linkFor(request, email, sentAt));
  await expect(invitee.getByRole("heading", { name: "Welcome to Demo Company" })).toBeVisible();
  await invitee.getByLabel("New password").fill("ivo-first-password");
  await invitee.getByLabel("Type it again").fill("ivo-first-password");
  await invitee.getByRole("button", { name: "Set password" }).click();
  await expect(invitee.getByText("Your password is set. Sign in with it.")).toBeVisible();
  await invitee.getByLabel("Email").fill(email);
  await invitee.getByLabel("Password", { exact: true }).fill("ivo-first-password");
  await invitee.getByRole("button", { name: "Sign in" }).click();
  await expect(invitee.getByRole("heading", { name: "Welcome, Ivo Invitee" })).toBeVisible();
  await signOut(invitee);

  // Later they forget it and reset it by email.
  const resetAt = Date.now() - 1000;
  await invitee.getByRole("link", { name: "Forgot your password?" }).click();
  await invitee.getByLabel("Organisation identifier").fill("demo");
  await invitee.getByLabel("Email").fill(email);
  await invitee.getByRole("button", { name: "Email me a link" }).click();
  await expect(invitee.getByText(/If an account exists for that email/)).toBeVisible();
  await invitee.goto(await linkFor(request, email, resetAt));
  await expect(invitee.getByRole("heading", { name: "Choose a new password" })).toBeVisible();
  await invitee.getByLabel("New password").fill("ivo-second-password");
  await invitee.getByLabel("Type it again").fill("ivo-second-password");
  await invitee.getByRole("button", { name: "Set password" }).click();
  await invitee.getByLabel("Email").fill(email);
  await invitee.getByLabel("Password", { exact: true }).fill("ivo-second-password");
  await invitee.getByRole("button", { name: "Sign in" }).click();
  await expect(invitee.getByRole("heading", { name: "Welcome, Ivo Invitee" })).toBeVisible();
});
