# Security policy

## Report a vulnerability privately

On the official public repository, open **Security and quality → Report a
vulnerability** if private reporting is enabled. If that option is absent,
use an existing verified private channel to a maintainer. Do not post a
suspected vulnerability, proof, tokens, or customer data in a public issue.
See [GitHub's private reporting guide](https://docs.github.com/en/code-security/how-tos/report-and-fix-vulnerabilities/report-privately).

Include the affected revision, deployment mode, impact, and the minimum steps
needed to reproduce it with synthetic data. The source preview has no
guaranteed support window or response SLA.

## Operating Onrune

- Run behind HTTPS. Terminate connections with controlled timeouts and request limits. Non-demo access uses short-lived Ed25519 tokens and an operator-managed identity map. Keep issuer signing keys external, reserve a distinct audience, and never hand admin credentials to an embedded client. Restart all replicas after removing a subject or compromised key; there is no dynamic revocation.
- Treat manifests/integration configs as privileged deploy artifacts. Pin deployment inputs and network egress. Keep tenant-specific provider credentials and verify no downstream test uses production data.
- Connections are explicitly configured, redirects are not followed, and unknown outcomes hold for review. A successful provider response is not enough: verified, typed outputs must be persisted before the UI reports completion.
- Every write attempt persists a pending marker before invoking the provider. After a crash or ambiguous result, use the same-tenant administrator’s read-only receipt check for a configured REST binding, or compare external records and audit events manually. Do not reset/retry ambiguous non-idempotent writes. The recovery endpoint accepts only independently observed committed outputs with the original operation identity and fingerprint.
- PostgreSQL facts may contain customer data. Use restricted credentials, encryption at rest, backups and minimized retention. Transition audit intentionally contains no payload. Configure operator controls for cleanup; review privacy and retention rules before production.
- The static Pages docs accept no credentials. This repository does not configure production observability, backup schedules, security incident processes, or automated security incident notifications.

- Model suggestions are disabled by default and configured per tenant. Opt in only fields whose fresh user input is allowed at the selected endpoint. Provider authentication is sent only as a request header; model requests include no stored facts or session history. Model output is untrusted, schema-checked and non-authoritative. Review gateway retention and use an appropriate per-deployment quota in addition to per-process limits.
