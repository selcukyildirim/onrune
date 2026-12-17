# Contributing to Onrune

Onrune turns a declared goal into an onboarding conversation. Add reusable
primitives to the engine and put product details in manifests. Do not add
product-specific branches to the backend or renderer.

## Start here

1. Read [README](README.md) and [DEVELOPMENT](DEVELOPMENT.md). Try both sample
   manifests without an LLM or an external service.
2. Use Go 1.26.12+, Node.js 24, and a disposable PostgreSQL instance if changing
   persistence. Do not point tests or fixtures at shared or production data.
3. Keep changes focused and include tests that fail without your fix. Update the
   relevant docs when behavior or an operator setting changes.

From the repository root:

```sh
go vet ./...
go test -race -count=1 ./...
(cd web && npm ci && npm test && npm run build)
```

To include PostgreSQL tests, set `ONRUNE_TEST_DATABASE_URL` to a throwaway
database before running the Go tests. Tests that require PostgreSQL skip if
the variable is unset. For container changes, also run
`bash scripts/compose-smoke.sh` and `bash scripts/compose-signed-smoke.sh`
on a local Docker Engine. These are separate demo and signed-profile tests.

## What makes a useful change

- Test invariants where the change is visible: tenant-bound sessions, approval
  bound to exact inputs, replay without duplicate writes, and independently
  verified outputs before completion.
- Use synthetic tenants, opaque identifiers, and local mock providers. If a
  result is uncertain, show how the operation remains in review rather than
  retrying a write. Never include secrets or private payloads in an issue or PR.
- For a new integration, describe the operator configuration and where a test
  ends. Mock coverage is not provider certification.
- For substantial changes to the manifest or API contract, open an issue with a
  small example before committing to an implementation.

Contribute only work you have the right to submit. Preserve third-party notices
and explain the provenance of material copied or adapted from elsewhere.
Contributions are licensed under the repository's [Apache-2.0 license](LICENSE)
unless explicitly stated otherwise. Follow the [Code of Conduct](CODE_OF_CONDUCT.md).

Use the private path in [SECURITY.md](SECURITY.md) for vulnerabilities, not a
public issue or pull request.
