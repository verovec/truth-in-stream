#!/usr/bin/env bash
#
# Tests for scripts/up-claude.sh, with stubbed `docker` and `go` on a sandbox
# checkout, so neither Docker nor Claude Code is needed.
# Run: ./scripts/up-claude.test.sh

set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SANDBOX="$(mktemp -d)"
trap 'rm -rf "$SANDBOX"' EXIT
failures=0

ok()   { echo "  ok: $1"; }
fail() { echo "  FAIL: $1" >&2; failures=$((failures + 1)); }
assert_file_has() { grep -qE -- "$2" "$1" 2>/dev/null && ok "$3" || fail "$3 (no $2 in $1)"; }

mkdir -p "$SANDBOX/scripts" "$SANDBOX/bin"
cp "$SCRIPT_DIR/up-claude.sh" "$SANDBOX/scripts/"

# Like Compose, prints the settings of .env, without their quotes.
cat >"$SANDBOX/bin/docker" <<'STUB'
#!/bin/sh
[ -z "${UNREADABLE_ENV:-}" ] || { echo "unreadable .env" >&2; exit 1; }
sed 's/"//g' .env
STUB

# "Builds" a bridge that writes down its settings and its end.
cat >"$SANDBOX/bin/go" <<'STUB'
#!/bin/sh
while [ "$1" != "-o" ]; do shift; done
cat >"$2" <<'BRIDGE'
#!/bin/sh
[ -z "${BROKEN_BRIDGE:-}" ] || exit 1
env >bridge-env.txt
trap 'echo stopped >bridge-end.txt; exit' TERM
while :; do sleep 0.1; done
BRIDGE
chmod +x "$2"
STUB
chmod +x "$SANDBOX/bin/"*

# Runs the script on a fresh .env holding $1; the stack is a command that writes
# down the Compose files it was given.
start() {
  rm -f "$SANDBOX"/*.txt
  printf '%s\n' "$1" >"$SANDBOX/.env"
  PATH="$SANDBOX/bin:$PATH" sh "$SANDBOX/scripts/up-claude.sh" \
    sh -c 'echo "$COMPOSE_FILE" >stack.txt' >"$SANDBOX/output.txt" 2>&1
}

echo "first start"
start "CLAUDE_BRIDGE_PORT=9999" || fail "the start failed: $(cat "$SANDBOX/output.txt")"
assert_file_has "$SANDBOX/.env" '^CLAUDE_BRIDGE_TOKEN=[0-9a-f]{64}$' "creates the token"
assert_file_has "$SANDBOX/bridge-env.txt" '^CLAUDE_BRIDGE_TOKEN=[0-9a-f]{64}$' "gives the token to the bridge"
assert_file_has "$SANDBOX/bridge-env.txt" '^CLAUDE_BRIDGE_PORT=9999$' "gives the port to the bridge"
assert_file_has "$SANDBOX/stack.txt" '^docker-compose.yml:docker-compose.claude.yml$' "adds the Claude settings to the stack"
sleep 0.5
assert_file_has "$SANDBOX/bridge-end.txt" 'stopped' "stops the bridge with the stack"

echo "a token and Compose files already in .env"
start "CLAUDE_BRIDGE_TOKEN=mine
COMPOSE_FILE=\"docker-compose.yml:extra.yml\""
assert_file_has "$SANDBOX/bridge-env.txt" '^CLAUDE_BRIDGE_TOKEN=mine$' "keeps the token"
assert_file_has "$SANDBOX/stack.txt" '^docker-compose.yml:extra.yml:docker-compose.claude.yml$' "keeps the Compose files"

echo "a signal"
rm -f "$SANDBOX"/*.txt
mkdir "$SANDBOX/tmp"
# exec, so that $! is the script and not a subshell.
(TMPDIR="$SANDBOX/tmp" PATH="$SANDBOX/bin:$PATH" exec sh "$SANDBOX/scripts/up-claude.sh" sleep 3) >/dev/null 2>&1 &
script=$!
sleep 2
kill -TERM "$script"
wait "$script"
sleep 0.5
assert_file_has "$SANDBOX/bridge-end.txt" 'stopped' "stops the bridge"
[ -z "$(ls -A "$SANDBOX/tmp")" ] && ok "leaves no program behind" || fail "the bridge program is still there"

echo "failures"
BROKEN_BRIDGE=1 start "" && fail "a bridge that stops must fail the start" || ok "a bridge that stops fails the start"
[ -e "$SANDBOX/stack.txt" ] && fail "the stack started without its bridge" || ok "the stack does not start without its bridge"
rm "$SANDBOX/.env"
PATH="$SANDBOX/bin:$PATH" sh "$SANDBOX/scripts/up-claude.sh" true >/dev/null 2>&1 && fail "a missing .env must fail the start" || ok "a missing .env fails the start"
[ -e "$SANDBOX/.env" ] && fail "a .env without the other settings was created" || ok "leaves the creation of .env to make bootstrap"
UNREADABLE_ENV=1 start "" && fail "an unreadable .env must fail the start" || ok "an unreadable .env fails the start"

[ "$failures" -eq 0 ] || { echo "$failures failure(s)" >&2; exit 1; }
echo "all passed"
