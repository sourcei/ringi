# Ringi

**Open-source, multi-tenant HR system for employee and manager self-service, HR administration, leave, attendance, timesheets, to-dos and project boards.**

One server can host a single company or many separate organisations, with each organisation's data isolated by PostgreSQL row-level security. Ringi runs as a single binary for small installs or as dedicated API, worker and web processes for scale.

![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-16+-4169E1?style=flat&logo=postgresql&logoColor=white)
![React](https://img.shields.io/badge/React-19-149ECA?style=flat&logo=react&logoColor=white)
![OpenAPI](https://img.shields.io/badge/OpenAPI-3.1-6BA539?style=flat&logo=openapiinitiative&logoColor=white)
![License](https://img.shields.io/badge/license-AGPL--3.0-blue?style=flat)
![Status](https://img.shields.io/badge/status-pre--release-lightgrey?style=flat)

> [!NOTE]
> Version 1 is feature-complete and not yet released.

## Contents

- [Features](#features)
- [Roles](#roles)
- [Technology](#technology)
- [Getting started](#getting-started)
- [Deployment](#deployment)
- [Configuration](#configuration)
- [Command-line reference](#command-line-reference)
- [HTTP API](#http-api)
- [Architecture](#architecture)
- [Development](#development)
- [License](#license)

## Features

### Self-service

- Home page with the day's shift, check-ins, pending approvals and upcoming holidays
- Check in and check out, with an optional branch geofence
- Leave requests with a day-by-day quote before submitting, half days and attachments
- Leave balances and a full ledger of every credit and deduction
- Attendance calendar with holidays highlighted
- Weekly timesheets: hours per task and day, with notes, checked against attendance
- Project boards: issues in columns, with assignees, priorities, due dates and labels
- Personal to-dos for planning the day, with due dates, overdue flags and one-click logging to the timesheet
- Contact details editable directly; legal name, bank details and government IDs changed through approval
- In-app, email and web push notifications, with per-person preferences
- Installable web app (PWA) with an offline shell, light and dark themes, and two colour palettes (the organisation picks the default, people can choose their own)

### Managers

- One inbox for every request type, with bulk approval
- Delegation while away and automatic escalation when a request waits too long
- Who's in today, and a team leave calendar
- The team's timesheets for any week
- Scope limited to direct and indirect reports

### Leave

- Leave types: paid or unpaid, half days, minimum tenure, eligibility by gender, attachments required after a number of days
- Effective-dated policies with yearly or monthly accrual, proration for joiners, carry-forward limits and expiry, maximum consecutive days and optional negative balances
- Append-only balance ledger; balances are derived, never overwritten
- HR adjustments recorded in the ledger with a note

### Attendance

- Shift types, including overnight shifts, and rosters per employee
- Attendance days settled from shifts, check-ins, leave, weekly offs and holidays
- Several check-ins and check-outs a day; breaks between them don't count as worked time
- Managers and HR open any day in the team grid to see each check-in, the breaks and any corrections
- Corrections (regularization) through approval
- Holiday calendars per branch, with yearly recurring holidays, region-limited holidays and optional holidays

### Timesheets

- Clients and projects with codes, descriptions and optional budget hours
- Tasks per project, each billable or not
- Only project members see a project in their timesheet
- One timesheet a week per person, saved as a draft and sent to the manager for approval; withdraw to edit, resubmit after a rejection
- Days where logged time and attendance disagree are flagged for the person and the approver (time on leave, holidays, weekly offs or absent days, more than attended, attended with nothing logged); flags warn but don't block
- Utilisation report (billable against logged time, beside attended time) and project hours report against budget, both with CSV export

### Projects and boards

- Issues numbered per project (PRT-42), each a task, bug or story with a priority, assignee, due date, estimate, labels and description
- A board with columns set per project; move issues by dragging or with the keyboard
- A list of every issue with search and filters
- Project leads manage details, members, tasks and columns; managers, leads and HR create projects
- The same projects as in timesheets; time tracking can be turned off per project

### To-dos

- My day on Home and a To-dos page per day; unfinished to-dos carry over into today
- Due dates with an Overdue status, estimates, notes, and an optional link to a project and task
- Log a to-do's time straight into the timesheet entry for its task and day
- Private to their owner; only the title of a logged to-do appears on the timesheet entry

### Approvals

- A single workflow engine for leave, attendance corrections, timesheets and profile changes
- Up to 10 steps per request type; each step resolves to the direct manager, a manager further up the line, everyone with a role, or a named person
- Configurable escalation time per workflow

### People and organisation

- Companies, branches with time zones, departments and designations
- Employee records, reporting lines and CSV import
- Invite employees by email or set an initial password for people without email
- Bank details and government IDs encrypted with a per-organisation key, revealed only on request and audited
- Leave balance, attendance, timesheet utilisation and project hours reports with CSV export

### Security

- Organisations are created by invitation only
- Single sign-on with OpenID Connect (Google Workspace, Microsoft Entra ID, Okta, Keycloak and others), set up by each organisation's admins in the app; optional or required
- Password reset by email; a reset signs the person out on every device
- Short-lived access tokens in memory and refresh tokens in an HttpOnly, SameSite=Strict cookie
- Rate limits on sign-in, sign-up and token refresh, and a pause after repeated failed sign-ins
- Argon2id password hashing
- Append-only audit log written in the same transaction as every change
- Content security policy and security headers on the web app and API
- Master key rotation

### Operations

- Single binary with the web app embedded, or dedicated processes with Docker Compose
- Signed release images with SBOM and provenance
- Prometheus metrics, OpenTelemetry traces, structured JSON logs
- Liveness and readiness endpoints
- Local disk or any S3-compatible service for uploaded files

## Roles

| Role | Access |
| --- | --- |
| `employee` | Own profile, leave, attendance, timesheets, to-dos, boards of their projects, requests and notifications |
| `manager` | Everything an employee has, plus approvals and team views for direct and indirect reports, and creating projects |
| `hr_admin` | Employees and their logins, organisation structure, leave and attendance setup, projects, workflows, reports |
| `tenant_admin` | Everything HR admins have, plus assigning roles to logins |
| `platform_admin` | Invites new organisations to the server |

## Technology

| Layer | Technology |
| --- | --- |
| Backend | Go, Chi, oapi-codegen (OpenAPI 3.1, contract-first) |
| Database | PostgreSQL 16+, pgx, sqlc, goose migrations, row-level security |
| Background jobs | River, with jobs stored in PostgreSQL |
| Cache and rate limits | Redis (dedicated processes) or in-process memory (single binary) |
| Frontend | React 19, TypeScript, Vite, TanStack Query, i18next, generated API client |
| Observability | `log/slog`, OpenTelemetry, Prometheus |
| Testing | Go tests with testcontainers, Vitest, Playwright, k6 |

## Getting started

Requirements: Docker with Compose v2, Go 1.26+, Node 22+ with pnpm (`corepack enable`) and GNU Make.

```sh
make dev
```

This builds and starts PostgreSQL, Redis, the API, the worker, the web app and a mail catcher, applies the migrations and creates a demo organisation. Open <http://localhost:3000> and sign in:

| Organisation | Email | Password |
| --- | --- | --- |
| `demo` | `admin@demo.ringi.local` | `ringi-demo-password` |

| Service | Address |
| --- | --- |
| Web app | <http://localhost:3000> |
| API | <http://localhost:8080/api/v1> |
| Metrics | <http://localhost:9090/metrics> |
| Mail catcher (Mailpit) | <http://localhost:8025> |

On first run `make dev` copies `deploy/.env.example` to `deploy/.env`. If a port is already in use, change the matching `RINGI_*_PORT` value there. Stop the stack with `make dev-down`, or delete all local data with `make dev-reset`.

## Deployment

The same code runs in two shapes. Both have every feature; choose by size.

| | Single binary | Dedicated processes |
| --- | --- | --- |
| Runs | `ringi`: API, web app and worker in one process on one port | `api`, `worker` and `web` (Caddy), each in its own container |
| Needs | PostgreSQL | PostgreSQL and Redis |
| Scaling | One copy | Any number of `api` and `worker` copies |
| Rate limits and idempotency cache | In memory | Shared in Redis |
| Suited to | One company, a small team, a VM without Docker | Larger installs, high availability, rolling upgrades |

Both use the same database, so you can move between them without migrating data.

### Database roles

Ringi connects to PostgreSQL with two roles:

- An **owner** role that applies migrations (`RINGI_MIGRATION_DATABASE_URL`).
- An **application** role without `BYPASSRLS` that serves requests (`RINGI_DATABASE_URL`). `deploy/postgres/init-app-role.sh` shows how to create it.

### Single binary

Download the archive for your platform from the [releases page](https://github.com/sourcei/ringi/releases). Each one holds `ringi` (`ringi.exe` on Windows) with the web app built in, plus `env.example`:

| Platform | Archive |
| --- | --- |
| Linux x86-64 | `ringi_<version>_linux_amd64.tar.gz` |
| Linux ARM64 | `ringi_<version>_linux_arm64.tar.gz` |
| Windows x86-64 | `ringi_<version>_windows_amd64.zip` |
| Windows ARM64 | `ringi_<version>_windows_arm64.zip` |

Check the download against `SHA256SUMS`, or against the build attestation with `gh attestation verify ringi_<version>_linux_amd64.tar.gz --repo sourcei/ringi`.

Or build it from source. The web app is compiled and embedded into the binary:

```sh
make build            # writes backend/bin/ringi
make dist             # writes the release archives for every platform to dist/
```

Create a `.env` file in the directory you start it from:

```sh
RINGI_DATABASE_URL=postgres://ringi_app:APP_PASSWORD@db.example.com:5432/ringi
RINGI_MIGRATION_DATABASE_URL=postgres://ringi:OWNER_PASSWORD@db.example.com:5432/ringi
RINGI_JWT_SECRET=...      # openssl rand -base64 48
RINGI_MASTER_KEY=...      # openssl rand -base64 32
RINGI_PUBLIC_URL=https://hr.example.com
RINGI_ENV=production
```

Start it, applying migrations first:

```sh
./ringi serve --port 8080 --migrate
```

On Windows, run `ringi.exe serve --port 8080 --migrate` from a terminal. Ringi runs as a console program; to start it with the machine, use Task Scheduler or a service wrapper.

| Option | Environment | Default | Effect |
| --- | --- | --- | --- |
| `--port 3000` | `PORT` | `8080` | Listen on this port on every interface |
| `--addr 127.0.0.1:3000` | `RINGI_HTTP_ADDR` | `:8080` | Listen on a specific address; flags win over the environment, and `RINGI_HTTP_ADDR` wins over `PORT` |
| `--migrate` | `RINGI_AUTO_MIGRATE=true` | off | Apply migrations before serving |
| `--no-worker` | | off | Do not run background jobs in this process; run `worker` separately |
| `--env-file FILE` | `RINGI_ENV_FILE` | `.env` | Read settings from another file; given before the command, e.g. `ringi --env-file /etc/ringi.env serve` |

In single-binary mode, metrics are off unless `RINGI_METRICS_ADDR` is set, `RINGI_PUBLIC_URL` defaults to `http://localhost:<port>`, and rate limits use memory unless `RINGI_REDIS_ADDR` is set.

> [!IMPORTANT]
> Run one copy of the single binary. Its rate limits and idempotency cache live in memory and are not shared. To run more than one copy, use dedicated processes, or set `RINGI_REDIS_ADDR`.

Place a TLS-terminating reverse proxy (Caddy, nginx, a load balancer) in front of it. The binary sends the same security headers and cache rules as the `web` container.

### Dedicated processes

| Process | Source | Role | Scaling |
| --- | --- | --- | --- |
| `api` | `backend/cmd/api` | HTTP API under `/api/v1` | Add copies behind the web proxy |
| `worker` | `backend/cmd/worker` | Email, push, accruals, attendance settlement, escalations | Add copies; River distributes jobs safely |
| `web` | `frontend/Dockerfile` | Caddy serving the web app and proxying `/api` | Add copies behind your load balancer |

For production, run the published images with the production overlay:

```sh
cd deploy
cp .env.example .env      # set every secret, RINGI_VERSION and RINGI_PUBLIC_URL
docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d
```

Images are published to `ghcr.io/sourcei/ringi-api`, `ringi-worker` and `ringi-web`. Put a TLS-terminating proxy in front of the web port and list it in `RINGI_WEB_TRUSTED_PROXIES`.

### First organisation

Organisations are created by invitation. Print a one-time sign-up link and open it in a browser:

```sh
ringi invite-organisation owner@example.com
```

To let someone invite further organisations from the web app, grant them platform admin:

```sh
ringi grant-platform-admin <organisation> <email>
```

With the dedicated processes, run the same commands through the `api` binary, for example `docker compose run --rm api invite-organisation owner@example.com`.

### Single sign-on

Each organisation connects its own identity provider in the app, under **Admin console, Single sign-on** (tenant admins only). Nothing is configured on the server.

1. Register an OpenID Connect web application at the provider, with the redirect URI shown on that page: `<RINGI_PUBLIC_URL>/api/v1/auth/sso/<organisation>/callback`.
2. Enter the issuer URL, client ID and client secret, and the email domains whose people may sign in. Ringi fetches the issuer's discovery document when you save.
3. Choose **Optional** (single sign-on or a password) or **Required** (single sign-on only; tenant admins keep their password in case the provider is down).

Only people who already have a Ringi account can sign in: the first time by a verified email at an allowed domain, afterwards by the provider's account ID. The client secret is encrypted with the organisation's key and never shown again.

The server only calls identity providers on public addresses. For an in-house provider on a private network, such as Keycloak on the LAN, set `RINGI_SSO_ALLOW_PRIVATE_ISSUERS=true`.

### Upgrading

Back up the database, replace the binary or image tag, and apply migrations: `ringi serve --migrate`, `ringi migrate up`, or the `migrate` service in Docker Compose.

## Configuration

Every binary reads settings from environment variables. A `.env` file in the working directory, or the file named by `--env-file` or `RINGI_ENV_FILE`, is read first; variables already set in the environment take precedence. The file accepts `KEY=value`, `export KEY=value`, quoted values and `#` comments. Keep it readable only by the service account (`chmod 600`).

<details open>
<summary>Required</summary>

| Variable | Description |
| --- | --- |
| `RINGI_DATABASE_URL` | PostgreSQL URL for the application role |
| `RINGI_MIGRATION_DATABASE_URL` | PostgreSQL URL for the owner role, used by migrations |
| `RINGI_JWT_SECRET` | Token signing secret, base64, at least 32 bytes (`openssl rand -base64 48`) |
| `RINGI_MASTER_KEY` | Key that wraps per-organisation encryption keys, base64, 32 bytes (`openssl rand -base64 32`) |

</details>

<details>
<summary>Server and tenancy</summary>

| Variable | Default | Description |
| --- | --- | --- |
| `RINGI_ENV` | `development` | `production` refuses demo seeding |
| `RINGI_HTTP_ADDR` | `:8080` | API listen address |
| `RINGI_METRICS_ADDR` | `:9090` | Prometheus metrics address |
| `RINGI_PUBLIC_URL` | `http://localhost:3000` | Public address of the web app, used in emailed links |
| `RINGI_SSO_ALLOW_PRIVATE_ISSUERS` | `false` | Let organisations use an identity provider on a private address or plain HTTP, such as an in-house Keycloak |
| `RINGI_SOURCE_URL` | `https://github.com/sourcei/ringi` | Source code address returned by `GET /api/v1/about`. If you run a modified version, point it at your modified source (AGPL-3.0) |
| `RINGI_DEFAULT_TENANT` | | Organisation used when none is given (single-company installs) |
| `RINGI_BASE_DOMAIN` | | Resolve organisations from subdomains, e.g. `acme.hr.example.com` |
| `RINGI_TRUSTED_PROXIES` | | Comma-separated CIDRs whose `X-Forwarded-For` the API trusts |
| `RINGI_WEB_TRUSTED_PROXIES` | `private_ranges` | Proxies in front of the `web` container (Docker only) |
| `RINGI_REDIS_ADDR` | `localhost:6379` | Redis address (dedicated processes) |
| `RINGI_REDIS_PASSWORD` | | Redis password |

</details>

<details>
<summary>Authentication and security</summary>

| Variable | Default | Description |
| --- | --- | --- |
| `RINGI_ACCESS_TOKEN_TTL` | `15m` | Access token lifetime |
| `RINGI_REFRESH_TOKEN_TTL` | `720h` | Refresh token lifetime |
| `RINGI_MASTER_KEY_PREVIOUS` | | Previous master key, only while rotating |
| `RINGI_RATE_LIMIT` | `true` | Enable request rate limits |
| `RINGI_RATE_LIMIT_LOGINS_PER_MINUTE` | `60` | Sign-in attempts and sign-in page organisation lookups per client address per minute |
| `RINGI_RATE_LIMIT_SIGNUPS_PER_HOUR` | `10` | Organisation sign-ups per client address per hour |
| `RINGI_ARGON2_MEMORY_KIB` | `65536` | Argon2id memory |
| `RINGI_ARGON2_ITERATIONS` | `1` | Argon2id iterations |
| `RINGI_ARGON2_PARALLELISM` | `4` | Argon2id parallelism |

</details>

<details>
<summary>Email and push notifications</summary>

| Variable | Default | Description |
| --- | --- | --- |
| `RINGI_SMTP_ADDR` | | SMTP server `host:port`; empty logs emails instead of sending |
| `RINGI_SMTP_FROM` | `Ringi <no-reply@ringi.local>` | Sender address |
| `RINGI_SMTP_USERNAME` | | SMTP user |
| `RINGI_SMTP_PASSWORD` | | SMTP password |
| `RINGI_VAPID_PUBLIC_KEY` | | Web push public key; empty disables push (`ringi vapid-keys`) |
| `RINGI_VAPID_PRIVATE_KEY` | | Web push private key |
| `RINGI_VAPID_SUBJECT` | `RINGI_PUBLIC_URL` | Contact for push services (`mailto:` or `https:`) |

</details>

<details>
<summary>File storage</summary>

| Variable | Default | Description |
| --- | --- | --- |
| `RINGI_STORAGE_DRIVER` | `local` | `local` or `s3` |
| `RINGI_STORAGE_DIR` | `./data/files` | Directory for the `local` driver |
| `RINGI_S3_ENDPOINT` | | S3-compatible endpoint |
| `RINGI_S3_BUCKET` | | Bucket name |
| `RINGI_S3_REGION` | | Region |
| `RINGI_S3_ACCESS_KEY` | | Access key |
| `RINGI_S3_SECRET_KEY` | | Secret key |
| `RINGI_S3_USE_SSL` | `true` | Use HTTPS to reach the endpoint |
| `RINGI_MAX_UPLOAD_MB` | `10` | Maximum upload size |

</details>

<details>
<summary>Logging and telemetry</summary>

| Variable | Default | Description |
| --- | --- | --- |
| `RINGI_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `RINGI_LOG_FORMAT` | `json` | `json` or `text` |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | | OpenTelemetry collector for traces |

</details>

## Command-line reference

`ringi` and `api` share these commands. `worker` takes no command.

| Command | Description |
| --- | --- |
| `serve` | Serve HTTP (the default) |
| `migrate up\|down\|reset\|status` | Manage database migrations |
| `invite-organisation <email>` | Print a one-time link to create an organisation |
| `grant-platform-admin <organisation> <email>` | Allow a user to invite organisations from the web app |
| `rotate-master-key` | Re-wrap every organisation key with `RINGI_MASTER_KEY`, reading the old key from `RINGI_MASTER_KEY_PREVIOUS` |
| `vapid-keys` | Print a new web push key pair |
| `seed` | Create the demo organisation (development only) |
| `version` | Print the release version |

## HTTP API

The API is served under `/api/v1` and defined in [`backend/api/openapi.yaml`](backend/api/openapi.yaml) (OpenAPI 3.1, 120 operations). The Go server and the TypeScript client are generated from it.

- Authentication with a bearer access token; the refresh token is an HttpOnly cookie on the auth endpoints
- Errors as RFC 9457 `application/problem+json`
- `Idempotency-Key` honoured on every `POST`
- Cursor pagination on list endpoints
- `GET /healthz` (liveness) and `GET /readyz` (database and cache readiness) outside `/api/v1`

| Area | Paths |
| --- | --- |
| Authentication | `/auth/*` |
| Current user | `/me/*` |
| People | `/employees/*` |
| Organisation | `/companies`, `/branches`, `/departments`, `/designations`, `/holiday-calendars` |
| Leave | `/leave-types`, `/leave-policies`, `/leave-requests` |
| Attendance | `/attendance`, `/shift-types`, `/shift-assignments`, `/regularization-requests` |
| Timesheets | `/clients`, `/projects`, `/project-tasks`, `/me/projects`, `/me/timesheets`, `/timesheets` |
| To-dos | `/me/todos` |
| Project boards | `/planner/projects`, `/projects/{id}/board`, `/projects/{id}/columns`, `/projects/{id}/issues`, `/issues` |
| Approvals | `/inbox`, `/approvals`, `/approval-tasks`, `/workflow-definitions`, `/profile-change-requests` |
| Team | `/team/today`, `/team/leave-calendar` |
| Notifications | `/notifications`, `/push` |
| Reports | `/reports/leave-balances`, `/reports/attendance-summary`, `/reports/timesheet-utilisation`, `/reports/project-hours` |
| Files | `/files` |
| Platform | `/platform/*` |

## Architecture

```mermaid
flowchart LR
    B[Browser / PWA] --> W[web: Caddy]
    W --> A[api]
    A --> P[(PostgreSQL)]
    A --> R[(Redis)]
    K[worker] --> P
    K --> M[SMTP]
    K --> N[Web push]
    A --> S[(Local disk or S3)]
```

In single-binary mode, `web`, `api` and `worker` run in one `ringi` process and Redis is replaced by memory.

- Modular monolith: each module owns its handlers, service, queries and tests, and modules call each other through interfaces.
- Tenant isolation: every tenant table carries `tenant_id` with a row-level security policy. The application role cannot bypass RLS, and every transaction sets the tenant with `SET LOCAL`. Background jobs carry the tenant and set the same context.
- Jobs are enqueued in the same transaction as the change that triggers them, so a rolled-back change leaves no job behind.
- Every state change writes an audit event in the same transaction.
- Leave balances are an append-only ledger.

## Development

| Command | Description |
| --- | --- |
| `make dev` | Start the full stack and seed the demo organisation |
| `make build` | Build `backend/bin/ringi` with the web app embedded |
| `make gen` | Regenerate sqlc stores, the Go API server and the TypeScript client |
| `make migrate` / `make migrate-down` | Apply or roll back migrations |
| `make test` | Go unit and integration tests (testcontainers) and frontend tests |
| `make e2e` | Playwright end-to-end tests against the running stack |
| `make lint` | golangci-lint, ESLint, TypeScript, OpenAPI breaking-change check and generated-code drift |
| `make load` | k6 load test against a running stack |

Changes to the API start in `backend/api/openapi.yaml`, followed by `make gen`. Run `make gen`, `make lint` and `make test` before opening a pull request.

For hot reload, run the backend with `make dev` and the web app with Vite:

```sh
cd frontend && pnpm install && pnpm dev   # http://localhost:5173, proxies /api to :8080
```

<details>
<summary>Repository layout</summary>

```
backend/
  api/openapi.yaml    API contract
  cmd/ringi           single binary: API, embedded web app and worker
  cmd/api             dedicated API process
  cmd/worker          dedicated background-job process
  internal/           feature modules and platform packages
  migrations/         goose SQL migrations
  queries/            sqlc queries, one folder per module
frontend/
  apps/web            React PWA
  packages/ui         shared components
  packages/api-client generated API client
deploy/               Docker Compose files, environment example, k6 load test
```

</details>

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Contributors sign the [Contributor License Agreement](CLA.md) once, by commenting on their first pull request. Report security issues as described in [SECURITY.md](SECURITY.md).

## License

Ringi is licensed under the [GNU Affero General Public License v3.0](LICENSE) (AGPL-3.0-only). You can use, modify and self-host it, including commercially. If you modify Ringi and let people use it over a network, you must offer them the source code of your modified version. Set `RINGI_SOURCE_URL` to that source; `GET /api/v1/about` returns it.
