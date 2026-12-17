# Changelog

## Unreleased

First source preview. No production deployment or compatibility guarantee.

### Available

- Deterministic, LLM-independent runtime with versioned JSON/YAML goals,
  typed inputs and outputs, capability policies and argument-bound approvals.
- Go REST API and SSE, PostgreSQL persistence, Vue conversational UI and
  same-origin iframe SDK.
- OpenAPI discovery, explicitly configured REST and MCP integrations, and
  read-only REST receipt recovery for ambiguous writes.
- Studio validation, export, and publish/rollback for an opt-in simulation
  tenant. Optional field suggestions, metrics and retention preview.
- Local demo and signed self-hosting profiles with distinct smoke tests.

### Known limits

- Live integration deployment stays under operator control; Studio publishing
  is simulation-only. MCP support is scoped; it is not a certification.
- Non-demo access validates tokens from an external issuer. There is no built-in
  OIDC login, refresh exchange, or automatic retention deletion.
- A production rollout needs its own signed container, issuer, reverse proxy,
  provider, restore and operations acceptance. See [DEVELOPMENT.md](DEVELOPMENT.md).
