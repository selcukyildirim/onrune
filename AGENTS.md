# Onrune development guidance

## Product objective

Build a general-purpose, self-hosted onboarding engine. Developers declare
goals, typed inputs and outputs, capabilities and policies, not fixed wizard
screens. The runtime must work without an LLM. Examples belong in `examples/`,
not in the engine or Vue renderer.

## Orientation

- Read `README.md` for public entry points, `DEVELOPMENT.md` for verified and
  pending milestones, and `CONTRIBUTING.md` for tests.
- `internal/engine` owns manifests, planning, policy and verification.
  `internal/api` owns signed access, session changes, UI projection and SSE.
  `internal/postgres` owns migrations and durable state.
- `internal/integration` contains explicitly configured REST/MCP adapters and
  OpenAPI discovery. `internal/assist` is optional field suggestion only.
- `web/` contains the Vue app, Studio and same-origin SDK. Keep UI declarative;
  never generate executable JavaScript or HTML from model or manifest input.

## Non-negotiable behavior

- Bind tenant and actor to authenticated server context. Approvals bind to the
  exact action and inputs. Preserve version checks and durable idempotency.
- A write is not complete until independently observed, typed output is
  persisted. Unknown outcomes require review; never blindly retry a write.
- Keep provider inputs bounded and credentials server-side. Model output may
  suggest a typed field, but never mutate state, approve, or dispatch actions.
- Explicitly label simulation and mock integrations. Do not claim provider
  certification or a production deployment from source-level tests.

Run the relevant tests with synthetic inputs and update `DEVELOPMENT.md` with
verified results and unfinished work. Preserve third-party notices. Do not
publish, change repository visibility, or modify hosting without owner
authorization.
