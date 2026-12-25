# Changelog

All notable changes are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[semantic versioning](https://semver.org).

## [Unreleased]

### Added

- **Single sign-on:** organisations can let people sign in with their own
  identity provider over OpenID Connect (Google Workspace, Microsoft Entra ID,
  Okta, Keycloak and others). Tenant admins set it up under Admin console,
  Single sign-on: issuer, client ID, client secret (encrypted, never shown
  again) and allowed email domains. It can be optional or required; when
  required, only tenant admins can still use a password, and password reset
  emails stop for everyone else. Only people who already have an account can
  sign in. Sign-ins use PKCE, a nonce and a cookie tying the sign-in to the
  browser, and refusals are recorded in the audit log.
- `RINGI_SSO_ALLOW_PRIVATE_ISSUERS` lets organisations use an identity provider
  on a private network.

## [1.0.1] - 2026-12-28

### Added

- **Downloadable binaries:** each release attaches the single `ringi` binary
  for Linux and Windows (amd64 and arm64), with `SHA256SUMS` and a build
  attestation. `make dist` builds the same archives locally.

### Fixed

- Local file storage checks the storage root the same way on Windows as on
  Linux.

## [1.0.0] - 2026-12-28

The first release (v1): employee and manager self-service, HR administration,
leave and attendance.

### Added

- **License:** Ringi is licensed under the GNU Affero General Public License
  v3.0 (AGPL-3.0-only). Contributions are accepted under a Contributor License
  Agreement (CLA.md), checked on every pull request.
- **Version and source address:** every page, including sign-in, shows the
  server's version. `GET /about` returns the version and the source code
  address (`RINGI_SOURCE_URL`), for servers running a modified version.

- **`.env` files:** `ringi`, `api` and `worker` read `.env` from the working
  directory, or the file named by `--env-file` or `RINGI_ENV_FILE`.
  Variables already set in the environment win, so Docker is unaffected.
- **Single binary:** `make build` produces `ringi`, which runs the API, the
  embedded web app and the background worker in one process on one port and
  needs only PostgreSQL. Options: `--port`/`--addr` (or `PORT`,
  `RINGI_HTTP_ADDR`), `--migrate`, `--no-worker`. The Docker setup with
  dedicated API, worker and web processes is unchanged and remains the way to
  scale.
- **Redesigned web app:** a live "day ribbon" on the home and sign-in pages
  shows the shift, check-ins and the current time; home is a two-column
  dashboard with requests waiting, leave balances as large figures, the team's
  day and upcoming holidays. A left rail on wide screens and a bottom tab bar on
  phones replace the top navigation. Hanken Grotesk for the interface and
  Newsreader for greetings and large headings.
- **Themes:** System, Light or Dark, and two colour palettes, Slate (default)
  and Paper, each in light and dark. The tenant admin sets the organisation's
  palette; anyone can choose another on their own device.
- **Approval seals:** each approval on a request's timeline carries the
  approver's seal, and approving from the inbox stamps the request. Reject and
  other destructive actions use an outlined red button.
- **Organisations:** invitation-based sign-up of an organisation and its first
  administrator; companies, branches with time zones and check-in geofences,
  departments, designations, holiday calendars with weekly off days, yearly
  holidays, region-limited holidays and optional holidays.
- **Easier sign-in:** the sign-in page asks for the organisation only when it
  can't tell: it uses the organisation's sign-in link (`/login/<identifier>`),
  the subdomain or the server default, and each device remembers the last one.
  The organisation is named in the page heading, and password fields have
  Show/Hide.
- **Holidays for employees:** highlighted in the Attendance calendar, with the
  month's list and upcoming holidays on the home page.
- **People:** employee records, reporting lines, CSV import, logins and roles
  (employee, manager, HR admin, tenant admin). Employees update their own
  contact details; legal name, bank details and government IDs change through
  approval. Bank details and government IDs are encrypted with a per-tenant key.
- **Approvals:** one workflow engine for every request type, with configurable
  multi-step workflows, delegation, escalation, a shared inbox and bulk approval.
- **Notifications:** in-app, email and web push, with per-person preferences.
- **Leave:** leave types, effective-dated policies with accrual, proration,
  carry-forward and limits; requests quoted day by day; an append-only balance
  ledger with HR adjustments; team leave calendar.
- **Attendance:** shifts (including overnight), rosters, check-in and check-out
  with optional geofence, corrections through approval, and attendance days
  settled from shifts, leave and holidays. Several check-ins a day are
  supported; breaks between them don't count as worked time. Managers and HR
  open any day in the team grid to see each check-in, the breaks and any
  corrections.
- **Manager and HR views:** home page with your day, waiting approvals and
  who's in today; leave balance and attendance reports with CSV export; admin
  setup guide.
- **Installable app (PWA)** with offline shell and push notifications.
- **Operations:** Docker Compose for development and production, signed
  release images with SBOM and provenance, Prometheus metrics, OpenTelemetry
  traces, health checks, install/upgrade/backup guides and a runbook.

### Security

- Invitation-only sign-up: platform admins invite organisations from the
  **Organisations** page (or `api invite-organisation`); employees are invited
  by HR and choose their own password, or HR sets one for people without email.
- Password reset by email, with one-hour links that sign the person out
  everywhere.

- Tenant isolation with PostgreSQL row-level security, tested for every table
  and endpoint.
- Refresh tokens are held in an HttpOnly, SameSite=Strict cookie scoped to the
  auth endpoints; access tokens stay in memory.
- Rate limits on sign-in, sign-up and token refresh per client address, and a
  pause after repeated failed sign-ins to one account.
- Security headers and a content security policy on the web app and API.
- Request body size limits ahead of request parsing.
- Marking an employee exited signs them out everywhere and disables their
  login; sessions last at most 90 days.
- Web push is sent only to public addresses.
- HR can't change their own bank details, IDs or leave balance directly.
- Master key rotation (`api rotate-master-key`).
