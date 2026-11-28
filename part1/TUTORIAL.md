# Tutorial, Part II: from your Part I project to a state machine

**You do not start over.** You keep your Part I project (its REST layer, its `.proto` service, its build) and add a state machine behind the RPCs. This template is the key-value example of Part II: use it to see how each step looks when it is done, then do the same for **your** service. No key-value code may remain in your submission.

Part A shows the example running (about 15 minutes). Part B walks through the five steps of the assignment PDF on your own project. The PDF (Part II) is the specification; this file is the hands-on companion.

---

## Part A: the example, running

From the root of this template:

```sh
make test                        # the state-machine tests pass; the executor tests are SKIPPED
make run                         # builds and starts n1 with the sample data (REST :8080, gRPC :50051)
```

`make run` works already, but every request answers *500: executor: not implemented yet*: the executor is Step 4, and it is yours. To see the finished example first, finish Step 4 below (in this template or in your project), then come back:

```sh
./etc/demo.sh                    # in another terminal: writes are kept, batches are atomic
make check                       # build, two nodes, a stateful sequence, 40 concurrent writes
```

Open **Swagger UI** at http://localhost:8080/docs. "Try it out" runs real commands now:

1. `POST /keys/{keyId}/value` with `keyId` = `key_fruit/apple` and body `{"set": "green"}`: answer 200, version 4.
2. The same request with header `If-Match: "3"`: answer 412 with `"current": 4`. The write before it was kept.
3. `GET /keys/{keyId}`: green, version 4. Restart the server and it is red again: the state is in memory and starts from `etc/sample-snapshot.txtpb`.

Read the example in the order of the steps:

| Step | File | What to notice |
|---|---|---|
| 1 | `proto/kvs/v1/sm.proto` | `State`, `Snapshot`, ONE `Command` message (`oneof`), `Result` with a code |
| 1 | `internal/grpcsvc/convert.go` | one converter per RPC, written by hand; result codes → gRPC status in one place |
| 2 | `internal/sm/sm.go` | `Execute` is the only code that changes the state; a failed write changes nothing; sorting with a tie-break |
| 3 | `internal/sm/sm_test.go` | a fixture and the expected state after each command, written in prototext |
| 4 | `internal/grpcsvc/server.go` | an RPC converts, submits, waits, converts back; queries keep their cursor here |
| 4 | `internal/executor/executor.go` | the skeleton: the loop is given, TODO 1-5 |
| 5 | `internal/executor/executor_test.go`, `etc/check.sh` | the tests your executor must pass |

---

## Part B: your service, step by step

Work in **your Part I project**. After each step, its checkpoint must hold before you go on.

### Step 1: state and commands in protobuf

1. Create `proto/<service>/v1/sm.proto` next to your Part I `.proto`; import it to reuse your messages.
2. Write `State` (everything a replica knows, nothing else) and `Snapshot { State state; int64 applied; }`.
3. Write ONE `Command` message: a `oneof` with one field per kind of command. An operation of your API that must be all-or-nothing is ONE command.
4. Write `Result` (a code enum + what the client gets back).
5. Add `fin` to every server-stream message of your Part I `.proto`, and set it on the last message (also when that message carries nothing else).
6. Add `sm.proto` to `PROTOS` in the `Makefile`.
7. Write the converters: request → `Command`, `Result` → response or gRPC status (see `convert.go`).

**Checkpoint:** `make gen-proto` builds; every RPC maps to one kind of command.

### Step 2: the command logic

1. Create `internal/sm/` with `NewState` and `Execute(state, cmd) Result`, which runs the command on the state and changes it in place.
2. A failed command changes nothing: run a command's parts on a view of the state and copy them into the state only when all succeed.
3. Add `TakeSnapshot(state, applied)` and `Restore(snapshot)`.
4. No clock, no randomness, no files, no network, no goroutines, no globals; sort anything taken from a map.

**Checkpoint:** `go build ./internal/sm` and `grep -nE 'time\.|rand\.|os\.|go func' internal/sm/*.go` finds nothing in the logic.

### Step 3: test the command logic

1. Write a fixture in prototext that returns a fresh state on every call (see `fixture` in `sm_test.go`).
2. Write a table of cases: command (prototext), expected code, expected state after it (prototext; empty = unchanged). Compare with `proto.Equal`.
3. Cover every command, every documented error, a failing last part (the state is unchanged), determinism (two copies, the same commands), and a snapshot round trip.

**Checkpoint:** `go test ./internal/sm` passes.

### Step 4: one queue, one executor

Copy `internal/executor/executor.go` (the skeleton) and `executor_test.go` from this template into your project, and change the imports to your module and messages. Then do TODO 1-5 in order; the PDF (Part II, Step 4) explains each one.

| TODO | What | Hint |
|---|---|---|
| 1 | the request: command + reply channel | `make(chan *pb.Result, 1)`: buffered, so `Run` never waits |
| 2 | the executor's fields | the queue is a `chan request`; one more channel closed when `Run` returns |
| 3 | `New` makes the channels | queue capacity `QueueLen` |
| 4 | `Submit`: enqueue, then wait | two `select`s, each also on `<-ctx.Done()`; the second also on the "stopped" channel |
| 5 | `Run`: one command after another, in order | `defer close(...)`; `next`: `select` on the queue and `ctx.Done()`; `execute`: `sm.Execute(e.state, cmd)`, then send the result |

Then wire it in your gRPC service: start `go exec.Run(ctx)` over the restored or empty state, and make every RPC convert → `Submit` → convert back (see `server.go`).

**Checkpoint:** `go test -race ./internal/executor` passes (no test is skipped any more), and `make run` answers from real state.

### Step 5: test the server

1. `executor_test.go` (from this template) must pass under `-race`. Add a test of your own commands through `Submit`.
2. Write `etc/demo.sh` (or `etc/check.sh`): every REST operation, in an order whose answers depend on the writes before (a write is seen by later reads, a delete is kept, a failed batch leaves no trace), every documented error, and a run of concurrent writes.
3. Try your API in Swagger UI (`/docs`).

**Checkpoint:** `make test` passes; your script shows real state.

### Submit

Follow the Deliverables of Part II in the PDF: your updated project in one `.zip`, `make build` and `make test` passing, and the short report (state and commands, how requests become commands, why the logic is deterministic, your test cases; at most 2 pages). Then book the feedback meeting.

---

## When something goes wrong

| Symptom | Likely cause |
|---|---|
| `500: executor: not implemented yet` | Step 4 is not done (the skeleton's `Submit`) |
| A request hangs | `Run` was never started (`go exec.Run(ctx)`), or `Submit` waits without a `select` on `ctx.Done()` |
| `go test -race` reports a data race | something other than `Run` touches the state (e.g. an RPC reads it directly) |
| Counter lower than the number of increments | two goroutines write the state: only `Run` may |
| Tests pass alone but fail together | the fixture is shared: return a FRESH state on every call |
| A result differs between two runs | map iteration order: sort with a tie-break |
| REST answers 503 on a stream | the stream ended without a message with `fin = true` |
