#!/usr/bin/env bash
# Disposable test stack. Run only with a local Docker engine.
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
fixture="$(mktemp -d)"
project="onrune-signed-$(openssl rand -hex 8)"
dc=(docker compose --env-file /dev/null -p "$project" -f compose.production.yaml -f "$fixture/compose.yaml")
cleanup() {
  local rc=$?
  trap - EXIT
  if [[ "${stack_started:-0}" == 1 ]]; then
    if (( rc )); then "${dc[@]}" ps --all >&2 || true; "${dc[@]}" logs --tail=40 onrune >&2 || true; fi
    "${dc[@]}" down --volumes --remove-orphans || { (( rc )) || rc=1; }
  fi
  rm -rf -- "$fixture"
  exit "$rc"
}
trap cleanup EXIT
export ONRUNE_PORT="${ONRUNE_SIGNED_SMOKE_PORT:-18084}"
export ONRUNE_MANIFEST_FILE="$PWD/examples/data-platform.yaml"
export ONRUNE_AUTH_FILE="$fixture/access.json"
export ONRUNE_MIGRATION_DSN_FILE="$fixture/migration.dsn"
export ONRUNE_RUNTIME_DSN_FILE="$fixture/runtime.dsn"
admin="$(openssl rand -hex 32)"
owner="$(openssl rand -hex 32)"
runtime="$(openssl rand -hex 32)"
export ONRUNE_FIXTURE_DB_ADMIN="$admin"
printf 'postgres://onrune_owner:%s@smoke-db:5432/onrune?sslmode=disable\n' "$owner" > "$ONRUNE_MIGRATION_DSN_FILE"
printf 'postgres://onrune_runtime:%s@smoke-db:5432/onrune?sslmode=disable\n' "$runtime" > "$ONRUNE_RUNTIME_DSN_FILE"
python3 scripts/compose-signed-smoke.py setup "$fixture"
# Compose mounts host files into a container that runs as UID 65532.
# The parent directory is private on the host; the signing key stays 0600 and is never mounted.
chmod 0444 "$ONRUNE_AUTH_FILE" "$ONRUNE_MIGRATION_DSN_FILE" "$ONRUNE_RUNTIME_DSN_FILE"
# The first Compose file supplies the app build context; use no host DB port.
cat > "$fixture/compose.yaml" <<'YAML'
services:
  smoke-db:
    image: postgres:17-bookworm
    environment:
      POSTGRES_DB: onrune
      POSTGRES_PASSWORD: "${ONRUNE_FIXTURE_DB_ADMIN:?}"
    healthcheck:
      test: ["CMD", "pg_isready", "-h", "127.0.0.1", "-U", "postgres", "-d", "onrune"]
      interval: 2s
      timeout: 3s
      retries: 30
YAML
"${dc[@]}" --profile migration config --quiet
if [[ "${1:-}" == --config-only ]]; then exit 0; fi
if (( $# )); then printf 'Usage: %s [--config-only]\n' "$0" >&2; exit 2; fi
stack_started=1
"${dc[@]}" up -d --wait --wait-timeout 120 smoke-db
sql() { "${dc[@]}" exec -T smoke-db psql -X --set=ON_ERROR_STOP=1 -U postgres -d onrune "$@"; }
sql <<SQL
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
CREATE ROLE onrune_owner LOGIN PASSWORD '$owner';
CREATE ROLE onrune_runtime LOGIN PASSWORD '$runtime';
ALTER SCHEMA public OWNER TO onrune_owner;
SQL
"${dc[@]}" --profile migration run --rm --build migrate
sql <<'SQL'
GRANT USAGE ON SCHEMA public TO onrune_runtime;
GRANT SELECT ON public.onrune_schema TO onrune_runtime;
GRANT SELECT, INSERT, UPDATE ON public.onrune_sessions TO onrune_runtime;
GRANT INSERT ON public.onrune_transitions TO onrune_runtime;
SQL
"${dc[@]}" up -d --build --wait --wait-timeout 120 onrune
python3 scripts/compose-signed-smoke.py create "$fixture" > "$fixture/session.json"
"${dc[@]}" restart onrune
python3 scripts/compose-signed-smoke.py resume "$fixture"
