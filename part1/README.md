# Game Leaderboard — Part II

The leaderboard stores players and scores in memory. REST handlers call the
leaderboard gRPC service, which submits commands to a queue. A single executor
applies commands in order. A batch increment updates every listed player or
leaves the board unchanged if any update fails validation.

## Build and run

Use Go 1.26 or later, `protoc`, GNU Make, a POSIX shell, and `curl`. Use a C
compiler supported by Go for the race detector. Run the commands from this directory.

```sh
go install tool   # install the generator versions pinned in go.mod
make build       # generate REST and gRPC code, vet, and build bin/server
make run         # start n1 with the sample snapshot
```

Node `n1` listens on HTTP port 8080 and gRPC port 50051. Open [Swagger UI](http://localhost:8080/docs)
to try the REST operations, or [Swagger Editor](http://localhost:8080/editor) to
inspect the OpenAPI contract. Both pages load assets from a CDN. The server
also exposes the contract at `/openapi.yaml`.

In a second terminal, run `make run2` to start `n2` on HTTP port 8081 and gRPC
port 50052. Its REST handlers forward to `n1`, so requests to ports 8080 and
8081 use the same leaderboard.

## Try the API

With `make run` running, read Alice's seeded score and then increment it.

```sh
curl -fsS http://localhost:8080/v1/players/alice
curl -fsS -X PATCH http://localhost:8080/v1/players/alice \
  -H 'Content-Type: application/json' -d '{"increment":5}'
curl -fsS http://localhost:8080/v1/players/alice
```

Reads can select IDs with repeated `id` query parameters on `/v1/players`.
Results sort by descending score, then ascending ID. `limit` applies after
sorting. Batch increment replies follow request order.

## Snapshots

`make run` loads [`etc/sample-snapshot.txtpb`](etc/sample-snapshot.txtpb). A
snapshot uses the protobuf text format defined in [`sm.proto`](proto/leaderboard/v1/sm.proto).
The map key supplies each player's ID, so `value.id` is optional. Keys and
names must be nonempty, and scores must be nonnegative. The server reports an
invalid record and exits before serving requests.

Run `./bin/server -snapshot path/to/snapshot.txtpb` to load another snapshot or
`./bin/server` to start empty. Each restart reloads the specified snapshot or
starts empty. Writes live in memory for the lifetime of the process.

## Verify

```sh
make test        # unit tests with the race detector
make check       # rebuild and test direct and forwarded REST on temporary nodes
```

The end-to-end checks cover all seven REST operations, rejected batches,
snapshot startup, and 40 concurrent writes through each HTTP endpoint. To
run the stateful demo against a disposable server, use `make demo` for `n1` or
`sh etc/demo.sh http://localhost:8081` for `n2`. The demo clears the board.

[`internal/sm`](internal/sm) implements commands and snapshots.
[`internal/executor`](internal/executor) owns the state and runs the command queue.
[`internal/grpcsvc`](internal/grpcsvc) translates RPCs and returns results, including
the `fin` marker on the last message of each successful read stream.
