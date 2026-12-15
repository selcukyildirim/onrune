# Security and operations

- Run behind HTTPS. Terminate connections with controlled timeouts and request limits. Auth tokens act as users; scope them, rotate them out of configuration and do not expose admin tokens through the SDK.
- Treat manifests/integration configs as privileged deploy artifacts. Pin deployment inputs and network egress. Keep tenant-specific provider credentials and verify no downstream test uses production data.
- Connections are explicitly configured, redirects are not followed, and unknown outcomes hold for review. A successful provider response is not enough: verified, typed outputs must be persisted before the UI reports completion.
- Every write attempt persists a pending marker before invoking the provider. After a crash or ambiguous result, use the same-tenant administrator’s read-only receipt check for a configured REST binding, or compare external records and audit events manually. Do not reset/retry ambiguous non-idempotent writes. The recovery endpoint accepts only independently observed committed outputs with the original operation identity and fingerprint.
- PostgreSQL facts may contain customer data. Use restricted credentials, encryption at rest, backups and minimized retention. Transition audit intentionally contains no payload. Configure operator controls for cleanup; review privacy and retention rules before production.
- The static Pages docs accept no credentials. This repository does not configure production observability, backup schedules, security incident processes, or external vulnerability disclosure communications.
