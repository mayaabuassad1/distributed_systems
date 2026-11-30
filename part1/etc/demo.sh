#!/usr/bin/env sh
# Exercise the REST API on a disposable leaderboard. The script clears it.
# Usage: sh etc/demo.sh [base-url]
set -eu
B=${1:-http://localhost:8080}
BODY=$(mktemp)
trap 'rm -f "$BODY"' EXIT
J='Content-Type: application/json'

body_matches() {
  if ! grep -Eq "$1" "$BODY"; then
    printf 'FAIL: response did not match %s\n' "$1" >&2
    exit 1
  fi
}

expect() {
  want=$1 method=$2 path=$3; shift 3
  got=$(curl --max-time 10 -sS -o "$BODY" -w '%{http_code}' -X "$method" "$B$path" "$@")
  printf '%s %-6s %s\n' "$got" "$method" "$path"
  cat "$BODY"; printf '\n'
  if [ "$got" != "$want" ]; then
    printf 'FAIL: expected %s\n' "$want" >&2; exit 1
  fi
  case "$want" in
    4??) body_matches "\"status\"[[:space:]]*:[[:space:]]*$want([,}])" ;;
  esac
}

# Start from an empty board to make the sequence repeatable.
expect 204 DELETE '/v1/players'
expect 200 GET '/v1/players'
body_matches '"players"[[:space:]]*:[[:space:]]*\[\]'

expect 201 POST '/v1/players' -H "$J" -d '{"id":"alice","name":"Alice"}'
body_matches '"score"[[:space:]]*:[[:space:]]*0([,}])'
expect 201 POST '/v1/players' -H "$J" -d '{"id":"bob","name":"Bob"}'
expect 200 GET '/v1/players/alice'
body_matches '"name"[[:space:]]*:[[:space:]]*"Alice"'
body_matches '"score"[[:space:]]*:[[:space:]]*0([,}])'
expect 409 POST '/v1/players' -H "$J" -d '{"id":"alice","name":"Duplicate"}'
expect 400 POST '/v1/players' -H "$J" -d '{"name":"No ID"}'
expect 400 POST '/v1/players' -H "$J" -d '{"id":"no-name"}'
expect 400 POST '/v1/players' -H "$J" -d '{'

expect 200 PATCH '/v1/players/alice' -H "$J" -d '{"increment":30}'
body_matches '"score"[[:space:]]*:[[:space:]]*30([,}])'
expect 200 PATCH '/v1/players/bob' -H "$J" -d '{"increment":40}'
expect 200 PATCH '/v1/players' -H "$J" -d '{"updates":[{"id":"alice","increment":5},{"id":"bob","increment":10}]}'
body_matches '"id"[[:space:]]*:[[:space:]]*"alice".*"id"[[:space:]]*:[[:space:]]*"bob"'
expect 200 GET '/v1/players/alice?consistency=linearizable'
body_matches '"score"[[:space:]]*:[[:space:]]*35([,}])'
expect 200 GET '/v1/players'
body_matches '"id"[[:space:]]*:[[:space:]]*"bob".*"id"[[:space:]]*:[[:space:]]*"alice"'
expect 200 GET '/v1/players?id=alice&id=bob&id=missing&id=bob&limit=1'
body_matches '"players"[[:space:]]*:[[:space:]]*\[\{[^{}]*"id"[[:space:]]*:[[:space:]]*"bob"[^{}]*\}\]'
expect 200 GET '/v1/players?id=missing'
body_matches '"players"[[:space:]]*:[[:space:]]*\[\]'
expect 404 GET '/v1/players/missing'
expect 400 GET '/v1/players/alice?consistency=unknown'
expect 400 GET '/v1/players?consistency=unknown'
expect 400 GET '/v1/players?limit=bad'
expect 400 GET '/v1/players?limit=-1'
expect 400 GET '/v1/players?id='

expect 400 PATCH '/v1/players/alice' -H "$J" -d '{"increment":0}'
expect 400 PATCH '/v1/players/alice' -H "$J" -d '{"increment":9223372036854775807}'
expect 404 PATCH '/v1/players/missing' -H "$J" -d '{"increment":1}'
expect 400 PATCH '/v1/players' -H "$J" -d '{"updates":[]}'
expect 400 PATCH '/v1/players' -H "$J" -d '{"updates":[{"id":"","increment":1}]}'
expect 400 PATCH '/v1/players' -H "$J" -d '{"updates":[{"id":"alice","increment":-1}]}'
expect 400 PATCH '/v1/players' -H "$J" -d '{"updates":[{"id":"alice","increment":1},{"id":"alice","increment":2}]}'
expect 404 PATCH '/v1/players' -H "$J" -d '{"updates":[{"id":"alice","increment":1},{"id":"missing","increment":2}]}'
expect 400 PATCH '/v1/players' -H "$J" -d '{"updates":[{"id":"alice","increment":1},{"id":"bob","increment":9223372036854775807}]}'
expect 200 GET '/v1/players/alice'
body_matches '"score"[[:space:]]*:[[:space:]]*35([,}])'
expect 200 GET '/v1/players/bob'
body_matches '"score"[[:space:]]*:[[:space:]]*50([,}])'

pids=
i=0
while [ "$i" -lt 40 ]; do
  curl --max-time 10 -fsS -o /dev/null -X PATCH "$B/v1/players/alice" -H "$J" -d '{"increment":1}' &
  pids="$pids $!"
  i=$((i + 1))
done
failed=0
for pid in $pids; do
  wait "$pid" || failed=1
done
if [ "$failed" -ne 0 ]; then
  printf 'FAIL: at least one concurrent increment failed\n' >&2
  exit 1
fi
expect 200 GET '/v1/players/alice'
body_matches '"score"[[:space:]]*:[[:space:]]*75([,}])'

expect 204 DELETE '/v1/players/alice'
expect 404 GET '/v1/players/alice'
expect 204 DELETE '/v1/players/alice'
expect 204 DELETE '/v1/players'
expect 200 GET '/v1/players'
body_matches '"players"[[:space:]]*:[[:space:]]*\[\]'
expect 204 DELETE '/v1/players'
printf 'All stateful demo requests passed at %s\n' "$B"
