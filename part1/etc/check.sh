#!/usr/bin/env sh
# Run the stateful demo directly and through a forwarding node.
set -eu
cd "$(dirname "$0")/.."
make build
LOGS=$(mktemp -d)
P1= P2=
cleanup() {
  [ -z "$P1" ] || kill "$P1" 2>/dev/null || true
  [ -z "$P2" ] || kill "$P2" 2>/dev/null || true
  rm -f "$LOGS/n1.log" "$LOGS/n2.log" "$LOGS/snapshot.txtpb" "$LOGS/batch.json"
  rmdir "$LOGS"
}
trap cleanup EXIT
# Verify both endpoints serve this run's unique player before clearing a board.
probe="check-${LOGS##*/}"
# The first batch reply uses 34 bytes of protobuf framing and scores.
# Give the two names 4 MiB minus 34 bytes, so the first reply fits exactly.
awk -v probe="$probe" 'BEGIN {
  block = "x"
  for (i = 0; i < 10; i++) block = block block
  printf "state { players { key: \"%s\" value { name: \"Startup probe\" score: 100 } }\n", probe
  printf "players { key: \"alice\" value { name: \""
  for (i = 0; i < 3072; i++) printf "%s", block
  printf "\" score: 126 } }\nplayers { key: \"bob\" value { name: \""
  for (i = 0; i < 1023; i++) printf "%s", block
  printf "%s\" } } }\n", substr(block, 1, 990)
}' >"$LOGS/snapshot.txtpb"
./bin/server -id n1 -http 127.0.0.1:18080 -grpc 127.0.0.1:15051 -snapshot "$LOGS/snapshot.txtpb" >"$LOGS/n1.log" 2>&1 & P1=$!
./bin/server -id n2 -http 127.0.0.1:18081 -grpc 127.0.0.1:15052 -target 127.0.0.1:15051 >"$LOGS/n2.log" 2>&1 & P2=$!

for port in 18080 18081; do
  ready=0
  for i in 1 2 3 4 5 6 7 8 9 10; do
    if curl --max-time 1 -fsS "http://127.0.0.1:$port/v1/players/$probe" 2>/dev/null | grep -Eq '"score"[[:space:]]*:[[:space:]]*100([,}])'; then
      ready=1
      break
    fi
    sleep 0.3
  done
  if [ "$ready" != 1 ]; then cat "$LOGS/n1.log" "$LOGS/n2.log"; exit 1; fi
done

expect_batch() {
  want=$1 port=$2
  got=$(curl --max-time 10 -sS -o "$LOGS/batch.json" -w '%{http_code}' \
    -X PATCH "http://127.0.0.1:$port/v1/players" -H 'Content-Type: application/json' \
    -d '{"updates":[{"id":"alice","increment":1},{"id":"bob","increment":1}]}')
  if [ "$got" != "$want" ]; then
    printf 'FAIL: batch on port %s returned %s, expected %s\n' "$port" "$got" "$want" >&2
    exit 1
  fi
}

expect_batch 200 18080
# The next score for Alice, 128, takes one more byte. Reject both the
# forwarded request and its direct retry without applying either increment.
expect_batch 400 18081
grep -Fq 'increment result exceeds 4194304 bytes' "$LOGS/batch.json"
expect_batch 400 18080
grep -Fq 'increment result exceeds 4194304 bytes' "$LOGS/batch.json"
for player in alice bob; do
  case $player in alice) score=127 ;; bob) score=1 ;; esac
  if ! curl --max-time 10 -fsS "http://127.0.0.1:18080/v1/players/$player" |
    grep -Eq "\"score\"[[:space:]]*:[[:space:]]*$score([,}])"; then
    printf 'FAIL: %s score changed after rejected batch\n' "$player" >&2
    exit 1
  fi
done
echo 'Batch reply limit and unchanged scores verified'

for port in 18080 18081; do
  sh ./etc/demo.sh "http://127.0.0.1:$port"
done
echo 'ALL CHECKS PASSED: direct and forwarded requests used the stateful server'
