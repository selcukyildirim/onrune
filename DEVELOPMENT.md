# Development

Milestones are ordered by dependency. “Implemented” refers to source code, not a deployment or compatibility certification.

| # | Milestone | Implemented | Checks |
|---|---|---|---|
| 1 | LLM-independent runtime | Versioned JSON/YAML manifests, legacy example support, type/cycle/depth validation, bounded deterministic planning, explicit policy and execution/verification interfaces | Go engine tests; both CRM goals; alternate YAML goal with selects |
| 2 | Go REST/SSE | Authenticated project/session endpoints, pause/resume/goal changes, CAS, request deduplication, argument-bound approval, SSE snapshots | Go HTTP flow, authorization, duplicate key and forged approval checks; SSE frame check |
| 3 | Vue 3 interface | Responsive conversational view, auth, start/resume, typed answers, approvals, live status | Type check, Vite build, parser test and mobile Chromium walkthrough |
| 4 | Generative UI | Schema-driven component projection, allowlisted Vue renderer and typed choice controls; no generated executable UI | Go snapshot/flow tests and frontend build |
| 5 | OpenAPI/MCP | OpenAPI discovery for human review, bounded REST bridge, MCP Streamable HTTP subset, audited action boundaries and read-back | Mock HTTP read-back, denied target, mismatch, MCP negotiate/call/SSE and OpenAPI import |
| 6 | PostgreSQL | Explicit migration, tenant/user scoped reads, transactional CAS and transition audit, durable pending marker before execution | PostgreSQL 17.12: migration twice, a second connection sees pending state, stale write and cross-user access rejected |
| 7 | Studio/SDK | Admin draft validation/export, scoped simulated releases and rollback, OpenAPI candidates; same-origin iframe SDK | Admin-only API test; Chromium validation, reload/resume and iframe handshake passed |
| 8 | Docker/Pages | Multi-stage image, Compose, CI, static Astro/Starlight docs and manual Pages workflow | Astro docs and simulator build; Docker daemon and live Pages not verified in development environment |

Baseline: inspected AGENTS.md and README.md, pinned the original GitHub commit, recovered the absent CLI from the shipped starter, and ran all baseline tests before editing.

## Pending production gates

- Enable and verify CI on the target private repository and build/run the container on the target host. GitHub Pages publication is paused and is not an active release gate; leave Pages settings and repository visibility unchanged.
- Run disaster recovery and egress policy exercises in the target deployment. The local PostgreSQL fixture now covers competing approvals across two independently pooled API instances. An interrupted real write is intentionally held for operator review. The operator can now verify a durable receipt for a provisioned REST binding. No automatic reconciliation worker or reset-and-retry path is implemented.
- Validate the signed access-token contract with the deployment’s real issuer and rehearse rotation. Static bearer tokens are demo-only. OIDC discovery, built-in browser login and refresh-token exchange, dynamic revocation, per-project role editor and cross-origin embed are not implemented.
- Proof against each real provider: non-idempotent timeout, stale/read-after-write result, actual permissions and verified mock/real contract. Current adapters are intentionally scoped to JSON POST and structured MCP tools; no MCP compatibility certification.
- Use a paid pilot or production-equivalent test before calling the platform production-ready. An optional field-suggestion provider is shipped; the deterministic interaction still works without a model. A2UI/AG-UI adapters are not included.

Dependency audit at build time: web reported zero advisories; static docs dependencies reported six moderate advisory entries (direct and transitive). Review before publishing; no high or critical npm findings remained.

Go security gate: the inherited local Go 1.25.5 toolchain had reachable standard-library advisories. Raised the minimum to Go 1.26.12 and used it for local verification, Docker and CI; govulncheck found no vulnerabilities with that toolchain.

GitHub Actions: the first full candidate branch run ended before starting a runner or any job step. No runner logs were available. This does not verify the Docker build or diagnose the repository's Actions setup.

## Deployment continuation

- Added an actual database-backed readiness endpoint and made Compose use it. Compose v5.8.1 accepts the resolved configuration; verified loopback app binding, the migration gate, and no database host port.
- With a fresh disposable PostgreSQL 17.12 database, verified readiness returned 503 before migration and 200 after migration. The deployment smoke client completed an onboarding goal and resumed it after restarting the Go server process. This was the native process test, not a container run.
- Added end-to-end coverage through HTTP and PostgreSQL with a separate synthetic REST service. Approval could not be bypassed; after approval the runtime made one write and one independent read-back. A new API instance replayed the command without another write. Go vet and the race-enabled suite passed with PostgreSQL enabled.
- CI now runs the disposable Compose smoke, not just an image build. Full Docker execution is unverified: the local daemon was unable to create its socket under the environment's execution permissions. GitHub job metadata still showed runner ID 0 and no steps; the API did not expose the annotation body and the browser could not access the private run without signing in. No billing or settings diagnosis is asserted.

## Read-only reconciliation

- An approved action now persists its operation ID and exact invocation fingerprint before dispatch. After an uncertain REST write, a tenant admin can inspect a limited status view and fetch a provider receipt from a separately configured GET endpoint. Missing or mismatched evidence cannot update facts. A version check and CAS prevent competing finalizers from recording another result.
- The PostgreSQL test commits to a local synthetic provider, drops the original HTTP reply, reopens through a second API instance, rejects a missing receipt and a wrong fingerprint, and verifies the matching receipt with one total write. Cross-tenant and non-admin access are refused. Repeated reconciliation does not call the provider again. Vue type check, production build and frontend tests passed.
- The configured provider must persist the operation identity and fingerprint with the write; this is not a generic repair path for older sessions, routes with incomplete evidence, or MCP. CI runner, Docker and Pages are outside this change.

## Optional model assistance

- Added a provider interface and fixed-endpoint chat completions adapter. Explicit tenant, per-field opt-in and user consent gate requests; only the active field and fresh user text are sent. No state is saved on the suggestion path. The existing input and approval endpoints retain authority.
- Tests cover limited outbound context, no forwarded credentials in prompts, rejected redirects and ambiguous/malformed results. API tests cover tenant isolation, consent, opted-out or wrong fields, typed suggestions, race with an already-saved answer, and refusal to use a suggestion as approval. The browser smoke uses a local mock model, not a live hosted provider.

## Signed identity

- Non-demo server startup requires pinned Ed25519 verification keys. Access tokens have a dedicated type, an exact issuer and single audience, and a lifetime of at most 15 minutes. Authorization only comes from the operator subject map. Invalid signed credentials never fall back to demo credentials; SSE connections terminate at expiry. No signing secret or remote key fetch in Onrune.
- Local synthetic issuer coverage includes invalid signatures/algorithm, incorrect issuer/audience, invalid lifetimes, tenant isolation, forged admin claims, legitimate mapped admin, and expiration on an open SSE connection.
- The PostgreSQL race suite passed with two separately pooled API instances. Five repeated overlap tests each rejected a competing approval while the first write was in flight, and replay after reconnect did not invoke a second write.
- A disposable clean-shutdown PostgreSQL 17.12 copy reopened on a new port with matching session and transition records, including pending transitions. This is an offline local restore exercise, not a validation of the target backup service, point-in-time recovery, or production recovery time.

## Client reauthentication

- On a 401 the Vue app stops live updates and clears displayed session/Studio data. A fresh credential can reload the prior session through an authorized GET; mutations and approvals are never automatically replayed. The same-origin SDK lets a host supply a replacement access token without remounting.
- Mobile Chromium with a disposable mock API verified a rejected approval is not replayed after reauthentication, the session survives, rejected replacement tokens can be replaced, and a different identity cannot recover the old session.

## Signed self-hosted deployment

- `compose.production.yaml` is separate from the simulation. It uses a one-shot migration profile, separate mounted PostgreSQL role credentials, loopback app ingress, a read-only filesystem, dropped capabilities, and the signed-access configuration. PostgreSQL must be provisioned separately; the app does not own migrations.
- Compose v5.8.1 resolved the file and verified migration and runtime secrets are isolated. A production-mode native smoke on disposable PostgreSQL 17.12 verified a runtime role could not migrate, incomplete grants kept readiness at 503, signed access enforced tenant isolation, and sessions survived the application restart.
- A Docker daemon was unavailable in the development environment (socket operations denied and daemon requires privileges); image startup has not been verified on the target host. The last inspected hosted GitHub CI job had no runner or executed steps. Do not infer billing, a workflow error, or a successful live deployment from that metadata.

## Studio release management

- PostgreSQL migration 2 adds immutable revisions, a per-tenant/project active pointer and an activation audit. Publish and rollback use compare-and-swap against a monotonic generation. A concurrent publisher or stale rollback cannot overwrite an unseen release.
- Session creation pins the chosen revision and rejects stale UI selections. Existing sessions, approval requests and create retries keep the original revision across publication, rollback and restart. Keep release data with session backups.
- Only an explicitly enabled simulation tenant can manage releases; live providers and production bindings cannot be activated through Studio. Real deployment promotion, role workflow, and collaborative draft storage remain pending.
- Go vet and all race-enabled tests passed on disposable PostgreSQL 17.12. Two HTTP servers verified concurrent publish, stale rollback and pinned sessions after restart, including a changed server baseline. The production Vue build passed a mobile Chromium walkthrough against the real API and PostgreSQL.

## Operational visibility

- Added default-off Prometheus-format process metrics behind a separate bearer credential. Counts, active requests and latency use fixed groups; verified and review outcomes do not expose user, tenant, session or integration data.
- Verified absent/wrong/duplicate credentials are rejected, SSE still flushes and accounts for active streams, and an uncertain write is counted once even with repeated approval attempts. A native server smoke verified a completed simulated action is counted as verified.
- Deployment-specific scraping and alert routing, applied retention policy, and live-provider acceptance remain open.

## Read-only retention preview

- Added an opt-in, tenant-admin endpoint backed by a bounded PostgreSQL read-only transaction. It returns aggregate counts only and does not mutate sessions, transition logs, releases, or provider state.
- Pending, failed, paused, unresolved, inconsistent-audit, missing-revision, unfinished, invalid-output and oversized cases are protected. A verified goal requires recorded producers and typed outputs. The index supports tenant/age ordering; queries are capped, time-bounded and concurrency-limited.
- Automatic cleanup, erasure requests, audit lifecycle and backup retention policy still require an explicit policy and are not implemented.


## Signed container release gate

- CI now calls the signed-profile smoke in addition to the demo smoke. It starts a
  disposable PostgreSQL service in an isolated project, applies migrations as the
  schema owner, and serves with the limited runtime role. Checks cover missing,
  expired and cross-tenant credentials, an SSE update on an open connection, and
  resuming a persisted session after restarting the app. No external provider runs.
- Compose v5.8.1 configuration validation passed. The smoke client passed against
  the native non-demo server and fresh PostgreSQL 17.12 with distinct owner and
  runtime roles; Go vet and race-enabled tests also passed. The Docker socket
  was inaccessible here, so this is not evidence that the containers boot.
- **Target staging acceptance remains open.** Record the source SHA, deployed
  image digest and schema version. Using the intended issuer and reverse proxy,
  verify a real signed session and live SSE delivery through HTTPS, then repeat
  after app restart. Check readiness with least-privilege grants (including any
  enabled optional features), run the target backup/restore procedure, and verify
  monitoring and egress controls. Keep secrets and tenant data out of test evidence.
- For the first approved sandbox REST binding, verify that approval precedes a write,
  the output comes from a separate read-back, a committed write with a lost response
  stays in review, and an authorized read-only reconciliation resolves the same
  operation. Count exactly one write downstream after retry and restart. Record real
  sandbox evidence separately from local fixtures; an untested provider is not ready
  for live use. No Pages rollout is part of these gates.

## Open-source source preview rehearsal

- Prepared the existing Apache-2.0 license for distribution alongside a newcomer
  quickstart, contribution and conduct guides, a private security reporting
  policy, issue/PR templates, release notes and a publication checklist.
- 2026-12-17: From a fresh source archive without Git metadata, verified module
  integrity, Go vet, race-enabled tests against disposable PostgreSQL 17.12,
  two manifest formats and both documented CLI goals. Vue install/tests/build,
  web demo with a fresh token, and the local static docs build also passed.
- The source snapshot secret scan found no matches. It does not cover existing
  Git history, other refs, logs, artifacts, or the hosting account. Prefer a
  clean snapshot over making the private development repository public.
- npm audit found zero entries for the Vue app and six moderate entries in the
  separate static docs dependency tree, tracing to the `css-what` chain. The
  static build used repository-owned inputs; it does not verify safe processing
  of untrusted content. No high or critical npm entries were reported. Resolve
  or explicitly accept those docs-only findings before distributing a docs
  site build; no Pages publication was performed.
- Publication and private vulnerability reporting have not been enabled.
  Running signed Docker containers, verifying the live issuer and integration,
  and declaring production readiness are distinct from preparing source.

## 2026-12-19 candidate verification

- Retested source candidate `b94fe157`: Go module verification, vet and race
  suite on disposable PostgreSQL 17.12, Vue tests and build, both example
  manifests and the two CLI demo goals passed.
- Both checked-in smoke clients passed against native Onrune and fresh PostgreSQL
  databases. The simulation completed and resumed after restart. The signed
  profile used separate roles and verified expiry, tenant isolation, live SSE,
  pause/resume and persistence across restart.
- Mobile Chromium found an ambiguous smoke-test locator after the revision code
  was added next to the session ID. Scoped it to the actual session ID; then
  mobile approval/decline, Studio validation, reload/resume, SDK embed and
  reauthentication without mutation replay passed. No product behavior changed.
- Compose v5.8.1 validated both profiles. The full container attempts could not
  access a Docker daemon here. The GitHub Actions [retry](https://github.com/selcukyildirim/onrune/actions/runs/50052246646/attempts/2)
  ended without a runner or any executed steps; it is not container evidence.
  A real Docker host, target issuer/TLS and first live integration remain unverified.

## GitHub Pages landing refresh

- The landing page explains what Onrune does, typical onboarding uses and how
  goal selection, missing inputs, explicit approvals and verification fit together.
- The four-step walkthrough uses actual desktop and mobile captures from the
  example CRM in the running Go/Vue app (`c05ca5c`), with synthetic data in
  simulation mode. It is not a live API and uses no credentials on Pages.
- Built the site and checked manual/automatic walkthrough controls, responsive
  screenshots, playground goal selection and self-hosting navigation in Chromium.
  This page update does not change production or integration readiness.
