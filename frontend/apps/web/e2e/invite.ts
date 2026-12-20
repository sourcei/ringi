import { execSync } from "node:child_process";

/**
 * Creates a one-time organisation invitation for email with the
 * `api invite-organisation` command, and returns the /register path with it.
 *
 * By default it runs the command in the Compose stack (`make dev`). Set
 * E2E_INVITE_CMD to run it another way, for example against a local binary.
 */
export function organisationInvite(email: string): string {
  const cmd = process.env.E2E_INVITE_CMD ?? "docker compose -f ../../../deploy/docker-compose.yml exec -T api api invite-organisation";
  const out = execSync(`${cmd} ${JSON.stringify(email)}`, { encoding: "utf8" });
  const m = /#invite=([A-Za-z0-9_-]+)/.exec(out);
  if (!m) throw new Error(`no invitation link in: ${out}`);
  return `/register#invite=${m[1]}`;
}
