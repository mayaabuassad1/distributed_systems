# Part II template: State Machine

The key-value example of Part I, now with **real state on a single server**. Use it as a reference while you add the same to **your Part I project**: you do not start over, and you do not copy the key-value code (none may remain in your submission). **Follow [TUTORIAL.md](TUTORIAL.md)**: the example running, then the five steps on your own project.

```
                       Submit(cmd)              one at a time            sm.Execute
RPC handler ─────────▶  queue (Go channel) ─────────────▶ executor ─────────────▶ state
(internal/grpcsvc)  ◀──────────────── result on the request's reply channel ◀──────┘
```

Every RPC converts its request into **one command**, submits it, waits for the result and converts it back. One goroutine (the executor) runs the commands in queue order, so the state needs no locks. In Part III the queue is replaced by the replicated log; the state machine stays as it is.

## The steps (assignment PDF, Part II)

| # | Step | Example files | State of the example |
|---|------|---------------|----------------------|
| 1 | State and commands in protobuf; converters between the API and commands | `proto/kvs/v1/sm.proto`, `internal/grpcsvc/convert.go` | complete |
| 2 | Command logic: `Execute` (changes the state; a failed command changes nothing), snapshots | `internal/sm/sm.go` | complete |
| 3 | Tests of the command logic: code + state after, in prototext | `internal/sm/sm_test.go` | a few cases: extend them |
| 4 | A single server with a command queue | `internal/executor/executor.go` | **skeleton: TODO 1-5 are yours** |
| 5 | Test the server with the tests above, plus concurrency | `internal/executor/executor_test.go` (skipped until step 4 works), `etc/check.sh` | **must pass** with your executor |

Until you finish step 4 the server builds and starts, but every request answers *500: executor: not implemented yet*.

## Quick start

```sh
make test         # state-machine tests; executor tests are skipped until step 4 is done
make run          # builds, starts n1 with the sample data (etc/sample-snapshot.txtpb)
./etc/demo.sh     # in another terminal: writes are kept, batches are atomic
make check        # everything: build, two nodes, a stateful sequence, 40 concurrent writes
```

**Swagger UI** at http://localhost:8080/docs: "Try it out" now runs real commands. Write a value, read it back, delete it, and see the `If-Match` versions grow. The Swagger Editor is at http://localhost:8080/editor.

The state is in memory: restarting the server starts again from the snapshot. A snapshot is a `Snapshot` message (`sm.proto`) in protobuf's text format; start empty by running `./bin/server` without `-snapshot`.

## What else changed since Part I

- **`fin` on every stream message** (`kvs.proto`): the last message of each server stream has `fin = true`, also when it carries nothing else (an empty `Read`, a deleted query), so a client can tell a complete answer from a cut one. The REST layer checks it.
- **Queries** keep their cursor in the gRPC service, not in the state: each batch is a `Read` command with `start_after` and `limit`.

## Layout (new or changed in Part II)

```
proto/kvs/v1/sm.proto        step 1: State, Snapshot, Command, Result
internal/grpcsvc/convert.go  step 1: API request <-> Command, Result -> response / gRPC status
internal/sm/sm.go            step 2: Execute, TakeSnapshot, Restore (deterministic)
internal/sm/sm_test.go       step 3: table tests in prototext
internal/executor/executor.go step 4: the queue and the executor goroutine (TODO 1-5)
internal/grpcsvc/server.go   step 4: every RPC submits a command and waits
etc/sample-snapshot.txtpb    the initial state of `make run` / `make check`
etc/check.sh, etc/demo.sh    end-to-end check and curl walkthrough
```
