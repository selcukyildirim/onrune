# Onrune

**Define goals, not screens.**

An Apache-2.0, self-hosted engine for goal-driven product onboarding. This is a pre-alpha starter, not a production-ready agent platform.

## Quick start

Requires Go 1.23+. No dependencies outside the standard library.

```sh
go test ./...
go run ./cmd/onrune validate examples/crm.json
go run ./cmd/onrune demo examples/crm.json sales_ready
```

The CLI asks only for facts required by the selected goal, requests approval where declared, and records simulated action outputs. It never calls external product APIs. Try `workspace_ready` to see a shorter dynamically derived flow.

## Architecture

A JSON manifest declares input fields, capabilities, dependencies and desired output facts. The deterministic planner resolves missing facts recursively. The runtime validates user answers and only records the currently permitted action's outputs, after approval where required. Output facts in this demo represent simulation results; real integration must verify them against the product API.

See [AGENTS.md](AGENTS.md) for the implementation backlog and constraints.

## Status

Implemented: manifest parser, dependency planning, typed input, approval checks, simulated executor, CLI, unit tests.

Not yet implemented: LLM conversation, HTTP/SSE gateway, Vue renderer, durable sessions, REST/MCP adapters, tenant authorization, real verification, OpenAPI import, Studio, production website.

## License

Apache-2.0. See LICENSE.
