#!/usr/bin/env bash
# Disposable local test; never points at an existing Compose project.
set -euo pipefail
cd "$(dirname "$0")/.."
project="onrune-smoke-$(openssl rand -hex 6)"
dc=(docker compose -f compose.yaml -p "$project")
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
export ONRUNE_TEST_TOKEN="$(openssl rand -hex 32)"
export ONRUNE_TOKENS="{\"$ONRUNE_TEST_TOKEN\":{\"tenant\":\"smoke\",\"user\":\"smoke\"}}"
export ONRUNE_PORT="${ONRUNE_PORT:-18080}"
state="$(mktemp)"
cleanup() { rm -f "$state"; "${dc[@]}" down --volumes --remove-orphans; }
trap cleanup EXIT
"${dc[@]}" config --quiet
"${dc[@]}" up --build --wait --wait-timeout 120
python3 scripts/compose-smoke.py create >"$state"
"${dc[@]}" restart onrune
python3 scripts/compose-smoke.py resume <"$state"
