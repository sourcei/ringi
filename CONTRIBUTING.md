# Contributing to Ringi

Thanks for helping. This guide covers how we work and the rules every change
must follow.

## License and CLA

Ringi is licensed under the [AGPL-3.0](LICENSE). Before your first pull request
can be merged, you sign the [Contributor License Agreement](CLA.md). You keep
the copyright in your work; the agreement lets the project use your
contribution under the AGPL and under other licences in future.

To sign, read the agreement and post this comment on your pull request:

```
I have read the Ringi CLA and I hereby sign it.
```

A bot records the signature and sets the **CLA** check on the pull request.
You sign once; it covers your later contributions too. Every commit must be
made with an email address linked to your GitHub account, so the bot can match
it to your signature.

## Before you start

- For anything beyond a small fix, open an issue first so we can agree on the approach.
- Explain significant design decisions in the pull request description.

## Making a change

Work in this order, in one pull-request-sized change:

1. **Spec:** edit `backend/api/openapi.yaml`.
2. **Migration:** add a new file in `backend/migrations` (never edit a merged one; every migration must roll back cleanly).
3. **Queries:** add sqlc queries in `backend/queries/<module>`.
4. Run `make gen`.
5. **Service, policy and handler** in `backend/internal/<module>`.
6. **UI** in `frontend/apps/web`, with every string in `src/i18n/locales`.
7. **Tests:** unit and integration tests, including a **cross-tenant test** proving tenant B cannot read or change tenant A's data.
8. **README** updated in the same pull request when settings, commands or behaviour change.

## Rules that reviewers check

- Every tenant-owned table has `tenant_id uuid not null`, RLS enabled and forced, and a policy on `current_setting('app.tenant_id')`. `TestEveryTableHasTenantRLS` enforces this.
- Every state change writes an audit event in the same transaction.
- Background jobs embed `jobs.TenantArgs` and are enqueued with `jobs.Enqueuer.EnqueueTx` in the same transaction as the change.
- Authorization lives in the module's `policy.go`; handlers never check roles themselves.
- Business logic takes a `clock.Clock`; never call `time.Now()` there (lint enforces this).
- Money is `bigint` minor units plus an ISO currency code; never floats.
- Never log tokens, passwords, bank details or government IDs.
- No hand-written types for anything the OpenAPI spec defines.

## Checks

```sh
make gen && make lint && make test
```

CI runs the same checks plus image builds, a vulnerability scan and Playwright e2e tests.

## Commits

Use [Conventional Commits](https://www.conventionalcommits.org/): `feat(leave): add carry-forward`,
`fix(rls): force RLS on sessions`, `docs: …`, `chore: …`.

## Conduct

Participation is governed by our [Code of Conduct](CODE_OF_CONDUCT.md).
