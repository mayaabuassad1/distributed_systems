#set page(paper: "a4", margin: 2.5cm)
#set text(font: "New Computer Modern", size: 11pt)
#set par(justify: true, leading: 0.65em)
#set heading(numbering: "1.")
#show table: set par(justify: false)

// --- Page 1: Title Page (rest of page left empty for feedback) ---
#align(center)[
  #v(3cm)
  #text(size: 18pt, weight: "bold")[Distributed Systems (236351) — Practical Assignment]
  #v(0.5em)
  #text(size: 14pt)[Part I Report: Party Leaderboard Service]
  #v(2em)
  Or Vaxman (325403871) & Maya abu assad (325226025) \
]

#pagebreak()

// --- Page 2+: Report Content ---
= Overview and Architecture

Our service implements the leaderboard of a single-player game with a party mode: a player can compete solo, or a party of several players can complete a round together. Every incoming REST request is handled by a thin HTTP translation layer implementing the Go server interface generated from `openapi.yaml`, which maps the operation to one or more RPCs issued to a gRPC service generated from our `.proto` specification.

In Part I, the gRPC service is stateless and returns well-formed dummy responses tagged with the answering server's `node_id`. To support request forwarding across nodes, a server instance can be launched with the `-target` flag pointing to another server's gRPC address, causing its HTTP layer to forward all incoming client requests to that target server over gRPC.

#figure(
  box(inset: 10pt, stroke: 0.5pt + luma(180), radius: 4pt)[
    #set align(center + horizon)
    #grid(
      columns: 7,
      gutter: 6pt,
      rect(inset: 8pt, radius: 4pt, fill: luma(245))[Client],
      [$arrow.r$],
      rect(inset: 8pt, radius: 4pt, fill: rgb("#e8f0fe"))[
        HTTP Handlers \
        #text(size: 8.5pt)[(`oapi-codegen`)]
      ],
      [$arrow.r$],
      rect(inset: 8pt, radius: 4pt, fill: rgb("#e6f4ea"))[gRPC Client],
      [$arrow.r$],
      rect(inset: 8pt, radius: 4pt, fill: rgb("#fef7e0"))[
        Dummy gRPC Service \
        #text(size: 8.5pt)[(returns `node_id`)]
      ],
    )
  ],
  kind: image,
  caption: [Single-server request flow in Part I.],
) <fig-single-server>

#figure(
  box(inset: 12pt, stroke: 0.5pt + luma(180), radius: 4pt)[
    #set align(center + horizon)
    #grid(
      columns: 3,
      row-gutter: 8pt,
      column-gutter: 8pt,
      // Row 1: Client -> Server 1
      rect(inset: 8pt, radius: 4pt, fill: luma(245))[Client],
      [$arrow.r$ #text(size: 8pt)[REST/JSON]],
      rect(inset: 8pt, radius: 4pt, stroke: (dash: "dashed", paint: rgb("#4285f4")), fill: rgb("#f8faff"))[
        *Server 1* \
        HTTP Handlers $arrow.r$ gRPC Client \
        #text(size: 8pt)[(`-target` = Server 2)]
      ],

      // Row 2: Vertical gRPC forwarding arrow under Server 1
      [],
      [],
      [#align(center)[$arrow.b$ #text(size: 8pt)[gRPC]]],

      // Row 3: Server 2
      [],
      [],
      rect(inset: 8pt, radius: 4pt, stroke: (dash: "dashed", paint: rgb("#fbbc04")), fill: rgb("#fffdf5"))[
        *Server 2* \
        Dummy gRPC Service \
        #text(size: 8pt)[(responds with Server 2 `node_id`)]
      ],
    )
  ],
  kind: image,
  caption: [Request forwarding across two servers when Server 1 is configured with `-target` pointing to Server 2.],
) <fig-forwarding>

== Code Organization

The implementation is split across five main components:
- `api/openapi.yaml` and `gen/rest/rest.gen.go`: the REST specification and generated `StrictServerInterface` types.
- `internal/httpapi/handlers.go`: `NewHTTPHandler` for router wiring, `Handlers` for translating REST requests into gRPC calls, `writeProblem` for RFC 9457 error encoding, and `httpStatusFromGRPC` for mapping gRPC status codes to HTTP responses.
- `proto/leaderboard/v1/leaderboard.proto` and `gen/leaderboard/v1/`: the internal gRPC service definition (`leaderboard.v1`) and generated Go stubs.
- `internal/grpcsvc/server.go`: the `LeaderboardService` gRPC server, request validation, and dummy responses (which tag `Player.name` with the answering `node_id`).
- `cmd/server/main.go`: CLI flag parsing (`-id`, `-http`, `-grpc`, `-target`, `-cors-origin`), gRPC client dialing (defaulting `-target` to the local `-grpc` port when unset), gRPC reflection setup, and HTTP/gRPC server startup (including `/openapi.yaml`, `/docs`, and `/editor`).

== Design Choices

We consolidated the seven REST operations into four gRPC RPCs (`CreatePlayer`, `GetPlayers`, `IncrementScores`, and `DeletePlayers`) and used gRPC streams for variable-length operations. Unifying single-player and multi-player operations under the same RPCs keeps the internal gRPC interface compact and avoids duplicating validation and sorting logic across separate endpoints, while streaming avoids large repeated protobuf message fields. `GetPlayers` streams ranked players back one by one, and `IncrementScores` and `DeletePlayers` read a client stream via `recvAll` and apply the batch only after the client closes the stream.

For `Server.IncrementScores`, we validate the entire batch in a first pass before computing any updated scores. If the stream is empty or any entry has an empty ID, a non-positive increment (`delta <= 0`), a duplicate player ID, an unknown ID, or an `int64` overflow, the RPC aborts with an error so partial updates cannot happen. We also kept two different ordering rules: `Server.GetPlayers` always sorts results by score descending (breaking ties by ID ascending) before applying `limit`, whereas `Server.IncrementScores` returns players in the exact order sent by the client so party callers can match results to their input list.

Finally, `httpapi.Handlers` is completely stateless and performs no domain validation of its own. Keeping all validation and dummy response logic behind the gRPC interface ensures that a server started with `-target` forwards requests identically to a standalone node without duplicating rules in the HTTP layer.

= Service Semantics

The service stores `Player` records, each with a unique non-empty `id` (`string`), a display `name` (`string`), and a non-negative `score` (`int64`, initialized to `0`).

- *`createPlayer` (`POST /v1/players`):* Registers a new player with score `0`. Fails with `409 Conflict` if `id` already exists, or `400 Bad Request` if `id` or `name` is empty.
- *`listPlayers` (`GET /v1/players`):* Returns all players, or only those matching the repeated `id` query parameter (skipping unknown IDs and deduplicating repeated IDs), sorted by `(score DESC, id ASC)` and optionally capped by `limit` (`0` or omitted means unlimited).
- *`getPlayer` (`GET /v1/players/{id}`):* Fetches a single player by ID, returning `404 Not Found` if the player does not exist.
- *`incrementPlayer` (`PATCH /v1/players/{id}`) & `incrementPlayers` (`PATCH /v1/players`):* Atomically adds a strictly positive integer (`increment >= 1`) to one or more existing players. Every ID in a batch must exist and appear once, and `score + increment` must not overflow `int64`.
- *`deletePlayer` (`DELETE /v1/players/{id}`):* Removes one player. This operation is idempotent and returns `204 No Content` even if the ID does not exist.
- *`clearLeaderboard` (`DELETE /v1/players`):* Removes all players when a game session ends. Idempotent, returning `204 No Content` even when empty.

*Consistency:* Read operations (`listPlayers`, `getPlayer`) default to `sequential` consistency and accept `consistency=linearizable` as an optional query parameter. All write and read-modify-write operations (`createPlayer`, `incrementPlayer`, `incrementPlayers`, `deletePlayer`, `clearLeaderboard`) are `linearizable`.

= RESTful API

All endpoints accept and return `application/json`, and error responses return RFC 9457 `application/problem+json` payloads (`Problem` with `type`, `title`, `status`, and `detail`).

#figure(
  table(
    columns: (auto, auto, auto, auto, auto),
    inset: 5pt,
    align: left + horizon,
    table.header(
      [*Operation*], [*Method & Path*], [*Parameters*], [*Body (Req / Resp)*], [*Status Codes*]
    ),
    [`createPlayer`], [`POST /v1/players`], [None], [`NewPlayer (id, name)` / `Player`], [`201`, `400`, `409`],
    [`listPlayers`], [`GET /v1/players`], [Query: `id` (repeated), `limit`, `consistency`], [None / `PlayerList (players)`], [`200`, `400`],
    [`getPlayer`], [`GET /v1/players/{id}`], [Path: `id`; Query: `consistency`], [None / `Player`], [`200`, `400`, `404`],
    [`incrementPlayer`], [`PATCH /v1/players/{id}`], [Path: `id`], [`ScoreIncrement (increment)` / `Player`], [`200`, `400`, `404`],
    [`incrementPlayers`], [`PATCH /v1/players`], [None], [`ScoreBatch (updates)` / `PlayerList`], [`200`, `400`, `404`],
    [`deletePlayer`], [`DELETE /v1/players/{id}`], [Path: `id`], [None / Empty], [`204`],
    [`clearLeaderboard`], [`DELETE /v1/players`], [None], [None / Empty], [`204`],
  ),
  caption: [External REST endpoints defined in `api/openapi.yaml`.],
) <fig-rest-api>

= Internal gRPC API

In `proto/leaderboard/v1/leaderboard.proto`, every RPC defines its own request and response message types (`CreatePlayerRequest`/`Response`, `GetPlayersRequest`/`Response`, `IncrementScoresRequest`/`Response`, `DeletePlayersRequest`/`Response`), and errors are returned via gRPC status codes rather than response fields.

#figure(
  table(
    columns: (auto, auto, auto, auto),
    inset: 5pt,
    align: left + horizon,
    table.header([*REST Operation*], [*gRPC RPC*], [*Type*], [*Notes*]),
    [`createPlayer`], [`CreatePlayer`], [Unary], [Creates player with `score = 0`],
    [`listPlayers`], [`GetPlayers`], [Server stream], [Maps repeated query `id` to `select.ids` (`PlayerIdList`), or leaves `select` unset for all; passes `limit` and `consistency`],
    [`getPlayer`], [`GetPlayers`], [Server stream], [Sets `select.id`; returns `NOT_FOUND` if missing],
    [`incrementPlayer`], [`IncrementScores`], [Client stream], [Streams 1 item (`id`, `delta = increment`) and unwraps `players[0]`],
    [`incrementPlayers`], [`IncrementScores`], [Client stream], [Streams $N$ items from `updates`; commits on `CloseAndRecv()`],
    [`deletePlayer`], [`DeletePlayers`], [Client stream], [Streams 1 item with `target.id`; ignores `deleted` count and `node_id` for HTTP `204`],
    [`clearLeaderboard`], [`DeletePlayers`], [Client stream], [Streams 1 item with `target.all = true`; ignores `deleted` count and `node_id` for HTTP `204`],
  ),
  caption: [Mapping between REST operations and `LeaderboardService` RPCs.],
) <fig-rest-grpc-map>

`httpStatusFromGRPC` in `internal/httpapi/handlers.go` translates gRPC status codes to HTTP responses:

#figure(
  table(
    columns: (auto, auto, auto),
    inset: 5pt,
    align: left + horizon,
    table.header([*gRPC Code*], [*HTTP Status*], [*When Used*]),
    [`codes.OK` (`nil`)], [`200` / `201` / `204`], [Successful read/update (`200`), create (`201`), or delete (`204`)],
    [`codes.InvalidArgument`], [`400 Bad Request`], [Empty fields or streams, `delta <= 0`, duplicate batch IDs, `int64` overflow, `limit < 0`, or `target.all = false`],
    [`codes.NotFound`], [`404 Not Found`], [Missing player in `getPlayer` (`select.id`) or `IncrementScores`],
    [`codes.AlreadyExists`], [`409 Conflict`], [Duplicate player ID in `createPlayer`],
    [`codes.Unimplemented`], [`501 Not Implemented`], [Unimplemented handler or RPC (`UnimplementedLeaderboardServiceServer`)],
    [`codes.Unavailable`], [`503 Service Unavailable`], [Target gRPC node cannot be reached (gRPC client error)],
    [`codes.DeadlineExceeded`], [`504 Gateway Timeout`], [Upstream gRPC call timed out (gRPC client error)],
  ),
  caption: [gRPC-to-HTTP error translation in `httpStatusFromGRPC`.],
) <fig-grpc-http-status>

= Limitations and Unimplemented Parts

Following the Part I specification, `internal/grpcsvc/server.go` does not store state across requests. Instead, it reads from a fixed `dummyPlayers` slice (`alice` with `100`, `bob` with `200`, `carol` with `300`), synthesizes other unknown IDs with a placeholder score of `55` (also used as the base score for `IncrementScores`), and simulates `404` and `409` error paths using sentinel IDs (`"missing"` and the existing dummy IDs). Persistent state and replication are not implemented in Part I. Similarly, while `GetPlayersRequest` forwards the `Consistency` enum from the HTTP query string to the gRPC server (and echoes it in the dummy player `name`), both `CONSISTENCY_SEQUENTIAL` and `CONSISTENCY_LINEARIZABLE` reads currently behave identically.

#pagebreak()
#heading(numbering: none)[Part II — State machine]

*State and commands.* In #raw("proto/leaderboard/v1/sm.proto"), #raw("State") maps each player ID to a name and score. A #raw("Snapshot") contains the state and an applied-command count. The server starts with an empty map or loads a protobuf text snapshot. A #raw("Command") contains one read, create, increment, or delete. An increment command can carry a full party's updates. The #raw("Result") carries an outcome code and any players or deletion count.

*Request path.* We use handwritten converters in #raw("internal/grpcsvc") to keep the state machine independent of gRPC request formats. Each valid RPC becomes one command, so an entire increment or delete stream is applied atomically. One goroutine in #raw("internal/executor") applies commands in queue order and replies on a buffered channel. The service maps results to gRPC responses or statuses, which the REST layer maps to HTTP. A successful player-read stream ends with #raw("fin"), including a marker for an empty result.

*Determinism and atomicity.* #raw("Execute") in #raw("internal/sm") depends on the state and command. It sorts reads by descending score with ascending ID as a tie-breaker, and returns updated players in request order. Increment validates every item before committing the batch. Delete validates its ID targets before removing them. A failed command leaves the player records unchanged.

*Command test cases.* Each case checks the result and the resulting board against protobuf text expectations.

#let part-two-tests(rows, widths: (1fr, 1.25fr)) = table(
  columns: widths,
  inset: (x: 4pt, y: 3pt),
  align: left + top,
  table.header([*Case*], [*Expected result*]),
  ..rows.flatten(),
)

#text(size: 9pt)[
  #grid(
    columns: (1fr, 1fr),
    gutter: 8pt,
    part-two-tests((
      ([Read all], [Score then ID order]),
      ([Read with limit], [Top two players]),
      ([Read one player], [Alice's record]),
      ([Read missing player], [Not found]),
      ([Read empty ID], [Invalid argument]),
      ([Read selected IDs], [Skip missing, deduplicate]),
      ([Read unknown IDs], [Empty list]),
      ([Read filter and limit], [Limit after sorting]),
      ([Read blank list ID], [Invalid argument]),
      ([Read negative limit], [Invalid argument]),
      ([Create a player], [Score zero]),
      ([Create duplicate ID], [Already exists]),
      ([Create without name], [Invalid argument]),
      ([Create without ID], [Invalid argument]),
      ([Increment one player], [Score rises by 10]),
      ([Increment a batch], [Both change in request order]),
      ([Increment to max], [Exact int64 maximum]),
    )),
    part-two-tests((
      ([Empty score batch], [Invalid argument]),
      ([Increment empty ID], [Invalid argument]),
      ([Increment by zero], [Invalid argument]),
      ([Increment by negative], [Invalid argument]),
      ([Increment missing ID], [Not found]),
      ([Increment over int64], [Invalid argument]),
      ([Repeat increment ID], [Invalid argument]),
      ([Missing last ID], [No partial increment]),
      ([Last item overflows], [No partial increment]),
      ([Last ID repeats], [No partial increment]),
      ([Invalid last delete ID], [No partial deletion]),
      ([Delete one player], [One player removed]),
      ([Delete missing player], [Zero players removed]),
      ([Delete several players], [Count each removal once]),
      ([Clear board], [All players removed]),
      ([Delete without targets], [Invalid argument]),
      ([Empty command], [Invalid argument]),
    )),
  )
]

#pagebreak()
#heading(numbering: none)[Part II — Server and snapshot tests]

#text(size: 10pt)[
  #part-two-tests((
    ([Result isolation], [Changing a returned player leaves the state intact.]),
    ([Deterministic replay], [Equivalent states yield equal states and results.]),
    ([Score ties], [Four equal scores sort by ascending ID.]),
    ([Snapshot round trip], [Restore preserves state and count with independent copies.]),
    ([Restore protobuf text], [Restore fills IDs from keys and supports an empty board.]),
    ([Queue parity], [34 cases and the mixed sequence match direct execution.]),
    ([Concurrent queue writers], [The final score includes all 200 increments.]),
    ([Submit deadline], [A waiting caller gets a deadline error.]),
    ([Submit after shutdown], [A new request gets the stopped-executor error.]),
    ([Empty stream with fin], [HTTP returns an empty list.]),
    ([Stream missing fin], [HTTP rejects the incomplete reply.]),
    ([Message after fin], [HTTP rejects the extra message.]),
    ([Upstream error after fin], [HTTP returns the upstream failure.]),
    ([Snapshot and forwarding], [Direct and forwarded reads see the seeded test player.]),
    ([Player creation and reads], [Creation starts at zero. Duplicate IDs return 409.]),
    ([Rank, filter and limit], [Rank differs from batch order. Filters skip unknown IDs.]),
    ([Invalid REST requests], [Invalid fields return 400. Missing players return 404.]),
    ([Single and batch writes], [Reads see writes. Batch replies preserve request order.]),
    ([Failed batch writes], [Missing players and overflow leave both scores unchanged.]),
    ([Concurrent REST writers], [40 requests raise Alice's score from 35 to 75.]),
    ([Delete and clear], [Deleted players disappear. Repeated deletes succeed.]),
  ), widths: (1fr, 2.3fr))
]

*Status.* #raw("make test") passed under the race detector, and #raw("make check") passed for direct and forwarded requests. A reply over 4 MiB returns HTTP 400 before scores change. A regression test covers the exact limit and confirms an oversized retry changes no scores.
