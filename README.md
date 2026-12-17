# Onrune

**Define goals, not screens.**

Onrune is a self-hosted onboarding engine. Declare what a user should achieve,
what inputs and actions are allowed, and how to verify the result. Onrune
chooses the next step and renders it in a conversation; no fixed wizard,
product-specific code, or LLM is required.

**Status: source preview candidate.** Local demo and native server paths have
been tested. Container startup in the target environment and live provider
acceptance are not yet verified.

[Run locally](#run-locally) · [Self-host](#persistent-self-hosting) ·
[Contribute](CONTRIBUTING.md) · [Change log](CHANGELOG.md) · [Security](SECURITY.md)

## Run locally

Use Go 1.26.12 or newer. For the web UI you also need Node.js 24. The CLI demos use sample data and make no product API calls.

    go test ./...
    go run ./cmd/onrune validate examples/crm.json
    go run ./cmd/onrune validate examples/data-platform.yaml
    printf 'Acme\n3\ny\n' | go run ./cmd/onrune demo examples/crm.json sales_ready
    printf 'Acme\n' | go run ./cmd/onrune demo examples/crm.json workspace_ready

Build and run the same-origin web demo:

    (cd web && npm ci && npm test && npm run build)
    TOKEN="$(openssl rand -hex 32)"
    export ONRUNE_TOKENS="{\"$TOKEN\":{\"tenant\":\"demo\",\"user\":\"operator\",\"admin\":true}}"
    go run ./cmd/onrune-server -demo -web web/dist

Open http://127.0.0.1:8080 and enter the value of `$TOKEN` (the key, not the JSON). Static tokens are accepted only in demo mode. Keep the demo on loopback and use a fresh random value. Pass -manifest examples/data-platform.yaml to try a different vertical without editing the code. With no database configured, sessions are in memory and disappear at restart.

## Persistent self-hosting

Set ONRUNE_DATABASE_URL to a PostgreSQL URL, then run go run ./cmd/onrune-server -migrate before starting the server. Use an operator migration role and grant the application role DML on the session and audit tables and SELECT on onrune_schema. Enable authenticated TLS for remote database connections. To run the Docker Compose **simulation**:

    export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
    TOKEN="$(openssl rand -hex 32)"
    export ONRUNE_TOKENS="{\"$TOKEN\":{\"tenant\":\"demo\",\"user\":\"operator\",\"admin\":true}}"
    docker compose up --build -d

Compose binds the app to loopback and does not expose the database port. GET /healthz checks the process; GET /readyz checks database/schema readiness when PostgreSQL is configured. Run bash scripts/compose-smoke.sh with a working Docker Engine to build, start and restart an isolated test stack; it removes only its own test volumes. Set up HTTPS on your reverse proxy before exposing any real deployment. Make a database backup and exercise restore, token rotation and pending-action reconciliation first.

### Docker Compose with signed access

Use `compose.production.yaml` on a staging or production host with an existing PostgreSQL database and a TLS reverse proxy. It runs without simulation, binds only to loopback, and mounts separate connection files for migration and serving. Configure four absolute host paths:

| Environment variable | File |
|---|---|
| `ONRUNE_MANIFEST_FILE` | Versioned onboarding manifest (JSON or YAML) |
| `ONRUNE_AUTH_FILE` | Public issuer keys and subject map from the next section |
| `ONRUNE_MIGRATION_DSN_FILE` | One PostgreSQL DSN for the schema owner |
| `ONRUNE_RUNTIME_DSN_FILE` | One PostgreSQL DSN for the restricted runtime role |

Both roles need database connect and schema usage. For a remote database, use `sslmode=verify-full` with a trusted CA (mount a private CA via a Compose override if needed). Docker file secrets use local mounts: keep their host directory restricted and confirm the files are readable by the image’s non-root UID 65532. Do not commit credentials or bake them into the image.

    docker compose -f compose.production.yaml run --rm --build migrate

After migration, as the schema owner, grant the runtime role the following privileges in your chosen schema (shown with `public`; use the same schema in both DSNs):

    GRANT USAGE ON SCHEMA public TO onrune_runtime;
    GRANT SELECT ON public.onrune_schema TO onrune_runtime;
    GRANT SELECT, INSERT, UPDATE ON public.onrune_sessions TO onrune_runtime;
    GRANT INSERT ON public.onrune_transitions TO onrune_runtime;

Then start the app and wait until the schema and runtime grants pass readiness:

    docker compose -f compose.production.yaml up --build --wait onrune
    curl --fail http://127.0.0.1:8080/readyz

This base profile does not activate external integrations, retention preview or metrics.
For an operator overlay that enables `-retention-report`, also grant
`SELECT ON public.onrune_transitions` to the runtime role after migrating to
version 3 (adjust the schema as appropriate). The base profile does not need
that additional grant. Do not resolve a readiness failure by granting the
runtime role schema ownership.

On a machine with a local Docker Engine, Compose, Python 3 and OpenSSL, run
`bash scripts/compose-signed-smoke.sh` from the exact revision under test. It
creates a disposable PostgreSQL database, generates a local signing key that
is never mounted in the container, and tests unauthorized/expired access,
tenant isolation, SSE delivery and session resume after restarting Onrune.
It uses a unique Compose project and a loopback-only port (18084 by default;
override with `ONRUNE_SIGNED_SMOKE_PORT`). `--config-only` checks configuration
without starting a stack and is not a smoke-test pass.

Terminate HTTPS before forwarding to the loopback listener and disable buffering for SSE in that proxy. Configure integrations explicitly before permitting external actions. Keep runtime and migration roles separate, and rehearse backup/restore and token rotation on staging before exposing the service.

## Signed access tokens for self-hosting

Outside `-demo`, set `ONRUNE_ACCESS_AUTH_FILE` (or pass `-access-auth`) to a JSON file. Do not set `ONRUNE_TOKENS` at the same time. This is a verifier for a trusted application backend or dedicated issuer, not an OIDC login flow or token vending endpoint. Use HTTPS and keep the signing private key outside Onrune.

```json
{
  "issuer": "https://identity.example.com/onrune",
  "audience": "onrune.example.com",
  "keys": {"key-1": "<unpadded base64url of the 32 raw Ed25519 public-key bytes>"},
  "subjects": {
    "issuer-user-123": {"tenant": "acme", "user": "employee-42"},
    "issuer-admin-456": {"tenant": "acme", "user": "operator-7", "admin": true}
  }
}
```

The issuer authenticates its users before issuing signed JWTs with header `alg: EdDSA`, `typ: at+jwt`, and configured `kid`. Supply exact `iss`, a single matching `aud`, mapped `sub`, and NumericDate `iat` and `exp` no more than 15 minutes apart. Optional `nbf` is enforced. Synchronize clocks. Request data and token claims cannot grant tenant or admin access. Preserve stable tenant/user IDs when upgrading an existing store so historical sessions can still be found.

Rotate by adding the new public key under a new key ID and restarting all verifiers before issuing with it; retire the old key after its tokens expire. Remove an affected key or subject and restart all instances for early revocation. Streams close at expiry. Enter a fresh access token in the UI to reopen the current session without reloading. A different user cannot resume it. No interrupted action is replayed; review current state and any pending operation before acting. The browser never holds a refresh token.

## API and client

Authenticate with Authorization: Bearer TOKEN. The server binds tenant/user from its credential configuration; identifiers in client JSON cannot override identity. GET /v1/projects lists available goals. POST /v1/sessions takes project and goal. GET /v1/sessions/{id} resumes the view; GET /v1/sessions/{id}/events is the authenticated SSE snapshot stream. Reconnect gets the latest snapshot, not historical replay. Mutations under /v1/sessions/{id}/ use POST, a fresh Idempotency-Key per distinct intent, and the current version. Endpoints: message ({field,value}), advance, approval ({approval,accept}), goal ({goal}), pause and resume. Retry the same completed intent only with its original body/key. Unknown execution outcomes are blocked, not automatically retried.

Studio is operator-only. Validate/edit/export JSON or YAML, and review operations from OpenAPI 3 JSON/YAML. Draft validation does not publish or enable a discovered operation. The manifest contract and schema are in [schemas/manifest-v1.json](schemas/manifest-v1.json); runtime validation additionally rejects invalid dependency graphs. Live integration manifests remain operator-managed.


### Publish or roll back a simulated release

Studio release management is **off by default**. To enable it for one tenant on a disposable simulation with PostgreSQL, run the migration command again to apply schema version 2, then use the existing demo/web launch command with `-studio-release-tenant demo`. Only an administrator of that tenant can publish. Review the draft in Studio, load release history, then explicitly confirm Publish or Roll back. Existing sessions keep their original manifest, approvals, and goals.

API: GET and POST `/v1/studio/releases/{project}`. Publish with `{"operation":"publish","generation":0,"manifest":"..."}` or roll back with `{"operation":"rollback","generation":1,"revision":"..."}`. Always use the generation returned by GET; a stale generation returns 409 and the operator must review the new state. New sessions in the opted-in tenant include the `revision` reported by GET /v1/projects. A stale selection is rejected rather than silently starting on another revision. Repeating a completed create request still returns the original session.

When using a restricted database role, grant SELECT and INSERT on `onrune_release_revisions` and `onrune_release_events` and SELECT, INSERT and UPDATE on `onrune_release_heads` in the configured schema. Back up all release tables with the session tables. Keep release mode and the tenant configuration in place while sessions depend on published revisions. Do not delete revision rows for active or historical sessions. Release history keeps an audit of activations and exposes the latest 25 in Studio; it is not collaborative draft management. Actual integration bindings cannot be enabled from this endpoint.

To reproduce the browser smoke after building the UI, use a fresh simulated target and admin token, set `ONRUNE_TEST_RELEASES=1`, `ONRUNE_TEST_TOKEN`, and `ONRUNE_TEST_ORIGIN` (loopback port, default 18083), then run `node scripts/browser-studio-release-smoke.mjs` with Playwright installed.

Embed under the same origin (use a reverse proxy if the app is hosted separately). For the supplied root deployment, pass an existing authenticated user's credential, never a shared admin token:

    import { mountOnrune } from '/onrune-sdk.js'
    const widget = mountOnrune(document.querySelector('#onboarding'), { token })
    // widget.destroy() removes the iframe.

To reconnect an embed without remounting, pass an `onAuthRequired` callback that fetches a fresh access token from your own authenticated backend and calls `widget.setToken(newToken)`. Keep issuer failures visible in your host app. The widget validates the replacement and reopens only a session that the new credential can access.

The SDK uses origin- and frame-checked messaging and keeps credentials out of URLs and storage. Do not embed on an origin that runs untrusted scripts.

## Optional model-assisted answers

The application runs without a model. To test the [Ollama-compatible chat completions contract](https://docs.ollama.com/api/openai-compatibility), select an installed local model and run:

    go run ./cmd/onrune-server -demo -web web/dist -manifest examples/data-platform.yaml -assist-endpoint http://127.0.0.1:11434/v1/chat/completions -assist-local-http -assist-model YOUR_MODEL -assist-tenant demo

Operators opt in individual non-sensitive manifest fields with assist: true. The sample permits the source-type field. The user expressly chooses to send the current answer, reviews the suggestion, and selects “Use this answer” to save it. Typed answers remain available. Only the active ask's label, type, choices and new text reach the model; no session history, workspace facts, action arguments, or server-held credentials are included. Provider-facing requests use ONRUNE_ASSIST_TOKEN as an optional Bearer header, not prompt content. Use an operator-controlled HTTPS endpoint for remote providers; loopback HTTP requires an explicit flag. Browser chat credentials are unrelated to provider credentials.

POST /v1/sessions/{id}/suggest takes version, field, text and consent: true. It is read-only. Results are discarded if the session changes or the value is invalid; neither the model nor this route can approve or invoke an action. The configured tenant is the only tenant allowed to use it. The per-process limits are eight in-flight and thirty model requests per minute, with one eight-second attempt per request. The model provider may retain submitted text under its own policy; do not opt in passwords, secrets, or confidential fields to an unapproved endpoint.

## Real integrations

Turn off -demo. Set PostgreSQL, then pass -integrations config.json and -integration-tenant YOUR_TENANT. Bind each approved manifest capability to exact operator-controlled endpoints. Real capabilities must declare approval: true. Store tokens in server environment variables referenced via auth_env. Config changes invalidate an already-open session's pinned project revision; reconcile pending sessions before a rollout.

    {
      "origins": ["https://integration.example"],
      "bindings": {
        "resource.create": {
          "execute": {"protocol":"rest","url":"https://integration.example/write","auth_env":"PRODUCT_TOKEN","idempotent":true},
          "verify": {"protocol":"rest","url":"https://integration.example/read-back","auth_env":"PRODUCT_TOKEN"}
        }
      }
    }

REST calls use a JSON POST contract. Execution receives the capability arguments; verification receives args and claimed_outputs and must query the downstream source and return its independently observed output object. Use a wrapper for APIs with a different contract; importing OpenAPI does not generate an arbitrary client. Set idempotent only when the downstream API documents support for that key. MCP supports explicitly mapped Streamable HTTP tools, protocol 2025-06-18, with JSON or SSE responses and structuredContent. Use separate write and read-back tools, not echo endpoints. Unknown output or mismatched read-back cannot complete the goal. Restrict egress at the network layer if tenant data is sensitive. Do not put secrets in manifests, session facts, approval previews, or model prompts.

### Reconcile an uncertain REST write

Configure an optional recover target on the binding, for example:

    "recover": {"protocol":"rest","url":"https://integration.example/operations","auth_env":"PRODUCT_READ_TOKEN"}

Onrune sends Onrune-Operation-ID and Onrune-Invocation-Fingerprint with the original REST write. The downstream wrapper must persist both values atomically with the effect and expose a read-only GET lookup by operation_id. The handler must independently read its durable committed record and return:

    {"status":"committed","operation_id":"<original id>","fingerprint":"<original fingerprint>","outputs":{"resource_id":"<verified id>"}}

Do not echo an unverified request or report committed before the write is durable. Pending, missing, mismatched or malformed receipts leave the session blocked. Recovery is not supported for MCP writes or earlier sessions without operation metadata. Reconciliation never calls the write adapter again.

In Studio, enter the session ID and its actor identity (not a token), inspect the operation, and verify the original receipt. This is restricted to an administrator from the same tenant. A still-pending operation is eligible after one minute to let the original request finish. Operators can also GET /v1/studio/sessions/{id}/reconciliation?actor=ACTOR and POST the same path with actor, version and operation_id plus an Idempotency-Key. Result status is recorded in the session document; output facts are not returned by Studio.



## Retention preview

This read-only feature is off by default and requires PostgreSQL. Apply migrations, including schema version 3 (the retention index; schedule this during an appropriate maintenance window on large existing tables). Grant the runtime role SELECT on `onrune_transitions` in the configured schema in addition to the normal runtime grants. Start with `-retention-report` and use an administrator credential for the tenant:

    curl --fail -H "Authorization: Bearer $ONRUNE_ADMIN_TOKEN"       'http://127.0.0.1:8080/v1/studio/retention?days=90'

The age is based on the last persisted update, in UTC, and accepts 30 to 3650 days (default 90). The result shows aggregate counts only for up to 100 of that tenant’s oldest sessions past the cutoff. When `truncated` is true, this is an incomplete sample, not a tenant-wide total. No session identifiers, actors, or facts are exported. Pending, unverified, paused, incomplete, missing-revision, inconsistent-audit, or oversized sessions are not candidates. An apparently complete session must still have the recorded producer and acceptable target outputs. Reports can become stale as sessions change; they are not deletion approvals. There is no deletion endpoint, retention job, or automatic expiry.

## Operational metrics

Scraping is off by default. Generate a separate random 32-byte hex token (for example with `openssl rand -hex 32`), write it to a restricted file readable by the server, and set `ONRUNE_METRICS_TOKEN_FILE` to that path. Use a read-only secret mount in Docker. The scraper sends `Authorization: Bearer TOKEN` to `GET /metrics` over the private network or HTTPS. Do not reuse application, integration, or demo credentials. A normal user or Studio admin token is not a metrics credential.

The endpoint uses [Prometheus text exposition](https://prometheus.io/docs/instrumenting/exposition_formats/) and only fixed operation groups, status classes and outcome labels. It never exports tokens, URLs, session IDs, tenant identifiers, prompts, or answers. Counters reset on restart; the database audit remains authoritative. An action is counted as verified only when verified output was saved by the state store. A failed verification or final save increments the review counter; a process crash can interrupt in-memory measurements.

For a pilot, start with `increase(onrune_action_results_total{result="needs_review"}[5m]) > 0` and monitor failed readiness checks separately. Use the latency histogram for interactive routes, not SSE: the `stream` group measures connection lifetime. Configure and test scrape/alert delivery in your actual monitoring environment.

## Verification and deployment

    go vet ./...
    go test -race -count=1 ./...
    (cd web && npm ci && npm test && npm run build)
    (cd site && npm ci && npm run build)

Set ONRUNE_TEST_DATABASE_URL to a disposable database to run the PostgreSQL test. The optional scripts/browser-smoke.mjs requires Playwright with Chromium and a disposable demo admin token via ONRUNE_TEST_TOKEN. Use ONRUNE_TEST_ORIGIN for a non-default origin. After building the web app, run `node scripts/browser-reauth-smoke.mjs` with Playwright installed (or set `PLAYWRIGHT_MODULE` to its module path); this uses an isolated mock HTTP API. GitHub Pages builds only the static Astro/Starlight docs; after explicitly enabling Pages on an authorized repository, run the manual workflow from main. It never publishes the backend. See [DEVELOPMENT.md](DEVELOPMENT.md) for gates and [SECURITY.md](SECURITY.md) for operational limits.

## Contributing and release process

See [CONTRIBUTING.md](CONTRIBUTING.md) for development and PR checks,
[RELEASING.md](RELEASING.md) for reproducible release validation, and
[CHANGELOG.md](CHANGELOG.md) for features and known limits.

## License

[Apache-2.0](LICENSE).
