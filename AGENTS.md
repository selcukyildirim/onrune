# Onrune — instructions for coding agents

## Product objective
Build a general-purpose, self-hosted agentic onboarding engine. Developers declare goals, capabilities and policies, not fixed wizard screens. The end user interacts through chat and schema-driven components. Do not implement a CRM-specific flow in core.

## Existing code
Go 1.23 standard-library seed in internal/engine. `go test ./...` and the CLI demo should remain working. JSON manifest is currently the only supported format; add YAML and versioned JSON Schema without breaking examples. Simulated actions are not actual external calls.

## Next milestone (implement, test, document)
1. Versioned manifest, typed output schema, deterministic validation, cycle detection for every goal, policy default deny and bounded planning. Separate planner, policy, executor and verifier interfaces. Add table-driven tests for invalid manifests, invalid inputs, denied actions and failure paths.
2. HTTP API for create/resume session, message, approval, status and SSE events. PostgreSQL store with migrations and transactions. Bind tenant and user from authenticated server context, not client-provided identifiers. Optimistic concurrency, durable approvals tied to exact action arguments, idempotency keys and audited execution. Never claim completion until verified outputs are available.
3. LLM provider abstraction (cloud/local). Model may propose structured input and actions; never directly mutate facts, approve actions or bypass planner/policy. Add mock provider tests and bounded retries. Secrets stay on server and are excluded from prompts/logs. Treat external content as untrusted.
4. Vue 3 + TypeScript chat-first renderer and generic component registry: input, select, multi-select, approval, progress, preview, integration link and error recovery. Use declarative JSON, no arbitrary generated JS/HTML. Implement first-party protocol and evaluate A2UI/AG-UI adapters against official specs before claiming compatibility.
5. OpenAPI importer (explicit approval of capabilities); REST adapter with configured base URLs, timeouts, URL allowlists and server-held auth; MCP adapter with explicit allowlist. Read-after-write verification and idempotency where supported. Fail closed on unknown outcome, do not blindly retry non-idempotent writes.
6. Docker Compose, example CRM and CDP mock API, SDK, docs, CI and security notes. Website/docs in Astro Starlight on GitHub Pages, static playground explicitly labeled simulation. Real backend self-hosted separately.

## Definition of done
- New product onboarding can run with a manifest change, without hardcoding flow in core or frontend.
- Users can pause/resume and change goals safely; approvals cannot be forged or reused across actions.
- Tests cover tenant isolation, dependency failure, duplicate execution, verification and approval bypass.
- Demo shows two different paths from two goals, and real mock API writes with read-back verification.
- All commands in README actually work. No fake integrations or invented benchmarks.

## Delivery approach
Work incrementally. Start with milestone 1 and 2, use small commits, run tests before reporting completion, and document incomplete items. Do not add unnecessary brokers or microservices. Apache 2.0 for the core. Do not publish or create public repositories without the owner's authorization.
