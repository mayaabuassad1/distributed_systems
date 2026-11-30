# Part II walkthrough

Use the [README](README.md) to install the generators and start the seeded
leaderboard with `make run`. The five steps below follow the Part II handout.

## Try a write and a failed batch

In [Swagger UI](http://localhost:8080/docs), use the following requests on a
fresh server with the sample snapshot.

1. `GET /v1/players/alice` returns Alice with score `100`.
2. `PATCH /v1/players/alice` with `{"increment":5}` returns score `105`.
3. `PATCH /v1/players` with
   `{"updates":[{"id":"alice","increment":5},{"id":"missing","increment":1}]}`
   returns `404` because the second player does not exist.
4. `GET /v1/players/alice` still returns score `105`. Restart with `make run`
   and Alice's score returns to `100`.

## Step 1 — State and commands in protobuf

[`sm.proto`](proto/leaderboard/v1/sm.proto) defines `State`, `Snapshot`,
`Command`, and `Result`. Each command selects a read, create, increment, or
delete operation. [`convert.go`](internal/grpcsvc/convert.go) maps an entire
increment stream to one command and maps result codes to gRPC statuses.
[`leaderboard.proto`](proto/leaderboard/v1/leaderboard.proto) defines the
`fin` marker on the last message of each successful read stream.

Run `make gen-proto` to regenerate the Go code.

## Step 2 — Command logic

[`sm.go`](internal/sm/sm.go) implements `Execute`, `TakeSnapshot`, and
`Restore`. Increment and delete validate their batch before changing any
players. Reads sort by score descending and ID ascending before applying the
limit. The [server entry point](cmd/server/main.go) loads the snapshot before
starting the executor.

## Step 3 — State-machine tests

[`sm_test.go`](internal/sm/sm_test.go) defines protobuf text cases and runs them
against fresh states. It compares results and states with `proto.Equal` and
covers failed batches, deterministic replay, and snapshot round trips. The
queue parity test replays the same cases through the executor.

After generating the Go code, run `go test ./internal/sm`.

## Step 4 — Command queue

[`executor.go`](internal/executor/executor.go) runs commands in queue order in
one goroutine. Each request carries a buffered reply channel. The
[gRPC service](internal/grpcsvc/server.go) converts requests, submits commands,
waits for their results, and returns replies or statuses.

## Step 5 — Server checks

Run `make test` for race-checked tests covering executor parity and concurrent
increments. Run `make check` to build the server and exercise the stateful
REST demo directly and through a forwarding node. The demo covers all seven
REST operations and verifies that failed batches leave scores intact.
