# Changelog

All notable changes are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[semantic versioning](https://semver.org).

## [Unreleased]

### Added

- **Projects** in the main menu: every project now has a board for planning
  its work.
  - Issues have a number such as PRT-42, a type (task, bug or story), a
    priority, an assignee, a due date, an estimate, labels and a description.
  - The **board** shows issues in columns. Drag an issue to move it, or focus
    it and press Shift with an arrow key. Finished issues leave the board
    after 14 days and stay in the list.
  - The **list** searches and filters every issue, finished ones included.
  - Project leads and HR rename, reorder, add and remove columns.
- **Project leads** manage a project's details, members, tasks and columns.
  Managers and leads can now create projects, and become the lead of those
  they create. Before, only HR could.
- Projects have a **key**, which starts their issue numbers. Existing projects
  get one when the server upgrades.
- **Track time in timesheets** can be turned off for a project that only needs
  a board.

### Fixed

- `make migrate`, `make migrate-down` and `make migrate-status` use the
  database in `.env` (in the project folder or `backend/`). They always used
  the development default before.

## [1.3.1] - 2026-12-29

Everyone can plan their day with to-dos, and log them straight to their
timesheet.

### Added

- **To-dos**, a private list for each day.
  - **My day** on Home lists today's to-dos and overdue ones, with a quick
    add. **To-dos** in the main menu shows any day, with unfinished to-dos
    from earlier days carried into today and a button to move them.
  - A to-do can have a due date, an estimate, a note, and a link to one of
    the person's projects and tasks. Past-due unfinished to-dos show as
    **Overdue**.
  - **Log time** adds a to-do's hours to the timesheet for its task and day,
    with the to-do as the entry's note. Logging an unlinked to-do asks for
    the task. Hours add to what is already logged; weeks waiting for or past
    approval refuse it.
  - To-dos are private to their owner. Once logged, the to-do's title shows
    on the timesheet entry, where the manager can see it. Deleting a to-do
    keeps the logged time.

### Changed

- **Home** always shows the **Your leave** and **Upcoming holidays** cards.
  When there is nothing to show they say so, with a link to Leave or the
  holiday calendar, instead of leaving an empty column.
- The bottom of the sidebar is one card: your name with a sign-out button
  beside it, and the theme switch below as three icons (System, Light,
  Dark). The names show on hover and are read by screen readers.

### Fixed

- The System icon in the theme switch no longer shrinks when its label is
  long.

## [1.3.0] - 2026-12-27

People log hours against projects and send their week for approval.

### Added

- **Timesheets.** People log hours against project tasks, one week at a time,
  and their manager approves the week through the usual approval inbox.
  - HR sets up clients and projects under **Admin console, Projects and
    clients**: a code, a description, an optional budget in hours, tasks
    that are billable or not, and the people on each project. Only members
    see a project in their timesheet.
  - **Timesheets** in the main menu shows the week as a grid of tasks and
    days, with a note per entry. Save a draft, send it for approval,
    withdraw it to make changes, and resubmit after it is sent back.
    Approved weeks are locked.
  - Each day is compared with attendance. Time logged on leave, holidays,
    weekly offs or absent days, more time than attended, and attended days
    with nothing logged are flagged for the person and the approver. Flags
    warn but don't stop the week being sent.
  - Managers see their team's week under **Timesheets, Team**; HR sees
    everyone who is on a project or logged time that week.
  - Two new reports with CSV export: **Utilisation** (billable against
    logged time, beside attended time, per person) and **Project hours**
    (approved time per project against its budget, for HR).
  - The workflow for timesheets is editable under **Admin console,
    Workflows**, like the other request types.

## [1.2.0] - 2026-12-26

Organisations can now sign in with their own identity provider.

### Added

- **Single sign-on with OpenID Connect.** Works with Google Workspace,
  Microsoft Entra ID, Okta, Keycloak, Auth0, Zitadel and other OpenID Connect
  providers. Each organisation sets up its own provider; one server can host
  organisations using different providers.
  - Organisation admins set it up under **Admin console, Single sign-on**:
    the issuer URL, client ID, client secret and the email domains allowed to
    sign in. The page shows the redirect URI to register at the provider, with
    notes for Google and Microsoft. Ringi checks it can reach the provider
    before saving.
  - Three modes: **Off**, **Optional** (single sign-on and passwords both
    work) and **Required** (only organisation admins keep a password, as a way
    in if the provider is down; everyone else signs in through the provider
    and no longer receives password reset emails).
  - The sign-in page shows a "Continue with ..." button for the organisation.
  - Only people who already have a Ringi account can sign in. The first
    sign-in matches the person by work email (it must be verified and in an
    allowed domain); after that Ringi recognises them by their account at the
    provider, so a changed or reused email address cannot take over another
    account.
  - The client secret is encrypted with the organisation's own key and is
    never shown again after saving.
  - Each sign-in uses PKCE and a nonce, is tied to the browser that started
    it, and can be used once. Successful sign-ins, linked accounts, refusals
    and settings changes are recorded in the audit log.
- `RINGI_SSO_ALLOW_PRIVATE_ISSUERS` (default `false`) allows an identity
  provider on a private network, such as Keycloak on an office LAN. Without
  it, Ringi only contacts providers on public addresses.

### Changed

- Country and currency are chosen from named lists ("India (IN)",
  "Indian Rupee (INR)") instead of typed codes, on the company, holiday
  calendar and profile address forms.
- Web push notifications now use the same protection against requests to
  private addresses as single sign-on.

### Fixed

- Fields side by side in a form now line up at the top when one of them
  shows a hint or an error.
- `make e2e` runs against the web port set in `deploy/.env` instead of
  always using port 3000.

### Upgrading

- The new database migration runs as usual (`ringi migrate up`, or
  `--migrate` when starting the server). Nothing changes for organisations
  until an admin turns single sign-on on.
- Register this redirect URI at the identity provider, replacing the
  address with your `RINGI_PUBLIC_URL` and the organisation's identifier:
  `https://hr.example.com/api/v1/auth/sso/<organisation>/callback`.
- Microsoft Entra ID: add the optional `email` claim to the ID token
  (Token configuration, Add optional claim, ID, email). Without it Ringi
  cannot match people to their accounts.
- Allowed domains match exactly: list `hr.example.com` separately if people
  sign in with addresses there as well as at `example.com`.

## [1.0.1] - 2026-12-24

### Added

- **Downloadable binaries:** each release attaches the single `ringi` binary
  for Linux and Windows (amd64 and arm64), with `SHA256SUMS` and a build
  attestation. `make dist` builds the same archives locally.

### Fixed

- Local file storage checks the storage root the same way on Windows as on
  Linux.

## [1.0.0] - 2026-12-24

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
