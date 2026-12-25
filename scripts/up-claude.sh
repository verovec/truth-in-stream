#!/bin/sh
# Runs a command that starts the stack (`make up`) with the Claude bridge beside it,
# and stops the bridge when the command ends. See "Using your Claude subscription"
# in docs/configuration.md.
# The bridge is reachable from this machine only, so the containers must share its
# loopback interface, as they do with Docker Desktop.
#   sh scripts/up-claude.sh <command>
set -eu
cd "$(dirname "$0")/.."

if [ ! -f .env ]; then
  echo "There is no .env yet: run 'make bootstrap' first." >&2
  exit 1
fi

# Compose reads .env for us, so the bridge and the backend always agree on it.
# On its own line, so the script stops here when Compose cannot read .env.
settings=$(docker compose config --environment)

if ! echo "$settings" | grep -q '^CLAUDE_BRIDGE_TOKEN=.'; then
  printf '\nCLAUDE_BRIDGE_TOKEN=%s\n' "$(openssl rand -hex 32)" >> .env
  settings=$(docker compose config --environment)
fi

compose_files=$(echo "$settings" | sed -n 's/^COMPOSE_FILE=//p')
export COMPOSE_FILE="${compose_files:-docker-compose.yml}:docker-compose.claude.yml"

programs=$(mktemp -d)
bridge=
stop_bridge() {
  [ -z "$bridge" ] || kill "$bridge" 2>/dev/null || true
  rm -rf "$programs"
}
trap stop_bridge EXIT
# Some shells skip the EXIT trap when a signal ends them.
trap 'exit 1' HUP INT TERM

"${GO:-go}" -C stack/backend build -o "$programs/claude-bridge" ./cmd/claude-bridge
# Unquoted on purpose: one KEY=value argument per line.
env $(echo "$settings" | grep '^CLAUDE_BRIDGE_') "$programs/claude-bridge" &
bridge=$!

sleep 1
if ! kill -0 "$bridge" 2>/dev/null; then
  echo "The Claude bridge stopped: its message is above." >&2
  exit 1
fi
"$@"
