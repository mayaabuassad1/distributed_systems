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
  rm -f "$LOGS/n1.log" "$LOGS/n2.log" "$LOGS/snapshot.txtpb"
  rmdir "$LOGS"
}
trap cleanup EXIT
# Verify both endpoints serve this run's unique player before clearing a board.
probe="check-${LOGS##*/}"
printf 'state { players { key: "%s" value { name: "Startup probe" score: 100 } } }\n' "$probe" >"$LOGS/snapshot.txtpb"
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

for port in 18080 18081; do
  sh ./etc/demo.sh "http://127.0.0.1:$port"
done
echo 'ALL CHECKS PASSED: direct and forwarded requests used the stateful server'
