# Security policy

Ringi stores sensitive personal and payroll data, so we take security reports seriously.

## Reporting a vulnerability

**Please do not open a public issue.** Report vulnerabilities privately through
GitHub's [private vulnerability reporting](https://docs.github.com/en/code-security/security-advisories/guidance-on-reporting-and-writing-information-about-vulnerabilities/privately-reporting-a-security-vulnerability)
("Report a vulnerability" on the repository's Security tab).

Please include:

- the affected version or commit,
- steps to reproduce or a proof of concept,
- the impact you believe it has (for example, cross-tenant data access).

We aim to acknowledge reports within 3 working days and to agree a disclosure
timeline with you. We credit reporters who want to be credited.

## Supported versions

Ringi has not had a stable release yet. Security fixes go to the `main` branch.
Once v1.0 ships, this section will list supported release lines.

## Scope

Of particular interest:

- tenant isolation bypasses (reading or changing another tenant's data),
- authentication and session flaws (token reuse, privilege escalation between roles),
- exposure of secrets or personal data in logs, responses or files.
