// Package smtest provides command fixtures for the state-machine and executor tests.
package smtest

import (
	"testing"

	pb "github.com/mayaabuassad1/distributed_systems/gen/leaderboard/v1"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
)

// FixtureText is the initial state of every test. rabbit and cheshire are tied on
// score 200, so the tie-break (id ascending) is exercised.
const FixtureText = `
players { key: "alice" value { name: "Alice" score: 100 } }
players { key: "rabbit"   value { name: "Rabbit"   score: 200 } }
players { key: "caterpillar" value { name: "Caterpillar" score: 300 } }
players { key: "cheshire"  value { name: "Cheshire"  score: 200 } }
`

// noPlayers is the expected state "no player at all" (a comment parses to an empty State;
// proto.Equal treats an empty map and a missing map alike).
const noPlayers = `# no players`

// Parse fills msg from text; an unknown field name is an error, so typos fail loudly.
func Parse[M proto.Message](t testing.TB, text string, msg M) M {
	t.Helper()
	if err := prototext.Unmarshal([]byte(text), msg); err != nil {
		t.Fatalf("bad test text: %v\n%s", err, text)
	}
	return msg
}

// State parses a State; the map key is copied into each player's id, so the
// text does not need to repeat it.
func State(t testing.TB, text string) *pb.State {
	t.Helper()
	s := Parse(t, text, &pb.State{})
	for id, p := range s.Players {
		p.Id = id
	}
	return s
}

// Fixture returns a FRESH state on every call, so tests cannot affect each other.
func Fixture(t testing.TB) *pb.State { t.Helper(); return State(t, FixtureText) }

// Case is one command with its expected result and state.
type Case struct {
	Name    string
	Command string
	Result  string // Expected Result without the human-readable message.
	After   string // Expected State, or empty if the state stays the same.
}

// ExecuteCases returns the command cases shared by the tests.
func ExecuteCases() []Case {
	return []Case{
		// ---- reads: change nothing ----
		{"read all: score descending, ties by id",
			`read {}`,
			`players { id: "caterpillar" name: "Caterpillar"  score: 300 }
			 players { id: "cheshire"    name: "Cheshire"     score: 200 }
    		 players { id: "rabbit" 	 name: "Rabbit" score: 200 }
    		 players { id: "alice"       name: "Alice"        score: 100 }`, ``},
		{"read all with a limit",
			`read { limit: 2 }`,
			`players { id: "caterpillar" name: "Caterpillar" score: 300 }
    		 players { id: "cheshire"    name: "Cheshire"    score: 200 }`, ``},
		{"read one player",
			`read { id: "alice" }`,
			`players { id: "alice" name: "Alice" score: 100 }`, ``},
		{"read a missing player",
			`read { id: "nope" }`, `code: CODE_NOT_FOUND`, ``},
		{"read with an empty id",
			`read { id: "" }`, `code: CODE_INVALID_ARGUMENT`, ``},
		{"read several: unknown skipped, repeats once, leaderboard order",
			`read { ids { ids: ["alice", "nope", "caterpillar", "alice"] } }`,
			`players { id: "caterpillar" name: "Caterpillar" score: 300 }
			 players { id: "alice" name: "Alice" score: 100 }`, ``},
		{"read several: only unknown ids gives an empty list",
			`read { ids { ids: ["nope"] } }`, ``, ``},
		{"read several with a limit applied after sorting",
			`read { ids { ids: ["alice", "caterpillar", "rabbit"] } limit: 1 }`,
			`players { id: "caterpillar" name: "Caterpillar" score: 300 }`, ``},
		{"read several with an empty id",
			`read { ids { ids: ["alice", ""] } }`, `code: CODE_INVALID_ARGUMENT`, ``},
		{"read with a negative limit",
			`read { limit: -1 }`, `code: CODE_INVALID_ARGUMENT`, ``},

		// ---- create ----
		{"create a player with score 0",
			`create { id: "eve" name: "Eve" }`,
			`players { id: "eve" name: "Eve" score: 0 }`,
			FixtureText + `players { key: "eve" value { name: "Eve" } }`},
		{"create an existing id",
			`create { id: "alice" name: "Other" }`, `code: CODE_ALREADY_EXISTS`, ``},
		{"create without a name",
			`create { id: "eve" }`, `code: CODE_INVALID_ARGUMENT`, ``},
		{"create without an id",
			`create { name: "Eve" }`, `code: CODE_INVALID_ARGUMENT`, ``},

		// ---- increment: one player, a batch ----
		{"increment one player",
			`increment { increments { id: "alice" delta: 10 } }`,
			`players { id: "alice" name: "Alice" score: 110 }`,
			`players { key: "alice" value { name: "Alice" score: 110 } }
			 players { key: "rabbit"   value { name: "Rabbit"   score: 200 } }
			 players { key: "caterpillar" value { name: "Caterpillar" score: 300 } }
			 players { key: "cheshire"  value { name: "Cheshire"  score: 200 } }`},
		{"increment a batch: results in request order",
			`increment { increments { id: "alice" delta: 20 } increments { id: "caterpillar" delta: 5 } }`,
			`players { id: "alice" name: "Alice" score: 120 }
			 players { id: "caterpillar" name: "Caterpillar" score: 305 }`,
			`players { key: "alice" value { name: "Alice" score: 120 } }
			 players { key: "rabbit"   value { name: "Rabbit"   score: 200 } }
			 players { key: "caterpillar" value { name: "Caterpillar" score: 305 } }
			 players { key: "cheshire"  value { name: "Cheshire"  score: 200 } }`},
		{"increment to exactly the maximum score",
			`increment { increments { id: "alice" delta: 9223372036854775707 } }`,
			`players { id: "alice" name: "Alice" score: 9223372036854775807 }`,
			`players { key: "alice" value { name: "Alice" score: 9223372036854775807 } }
			 players { key: "rabbit"   value { name: "Rabbit"   score: 200 } }
			 players { key: "caterpillar" value { name: "Caterpillar" score: 300 } }
			 players { key: "cheshire"  value { name: "Cheshire"  score: 200 } }`},
		{"increment with no items",
			`increment {}`, `code: CODE_INVALID_ARGUMENT`, ``},
		{"increment with an empty id",
			`increment { increments { delta: 1 } }`, `code: CODE_INVALID_ARGUMENT`, ``},
		{"increment by zero",
			`increment { increments { id: "alice" delta: 0 } }`, `code: CODE_INVALID_ARGUMENT`, ``},
		{"increment by a negative delta",
			`increment { increments { id: "alice" delta: -5 } }`, `code: CODE_INVALID_ARGUMENT`, ``},
		{"increment a missing player",
			`increment { increments { id: "nope" delta: 1 } }`, `code: CODE_NOT_FOUND`, ``},
		{"int64 overflow",
			`increment { increments { id: "alice" delta: 9223372036854775707 } increments { id: "caterpillar" delta: 9223372036854775707 } }`,
			`code: CODE_INVALID_ARGUMENT`, ``},
		{"duplicate ids in one batch",
			`increment { increments { id: "alice" delta: 1 } increments { id: "alice" delta: 2 } }`,
			`code: CODE_INVALID_ARGUMENT`, ``},

		// ---- atomicity: the LAST part fails, nothing of the command is applied ----
		{"a batch whose last item is unknown changes nothing, not even the first item",
			`increment { increments { id: "alice" delta: 50 } increments { id: "rabbit" delta: 50 } increments { id: "nope" delta: 1 } }`,
			`code: CODE_NOT_FOUND`, ``},
		{"a batch whose last item overflows changes nothing",
			`increment { increments { id: "alice" delta: 50 } increments { id: "caterpillar" delta: 9223372036854775707 } }`,
			`code: CODE_INVALID_ARGUMENT`, ``},
		{"a batch whose last item repeats an id changes nothing",
			`increment { increments { id: "alice" delta: 50 } increments { id: "rabbit" delta: 50 } increments { id: "alice" delta: 1 } }`,
			`code: CODE_INVALID_ARGUMENT`, ``},
		{"a delete with an empty id among the targets deletes nothing",
			`delete { ids: ["alice", ""] }`, `code: CODE_INVALID_ARGUMENT`, ``},

		// ---- delete ----
		{"delete one player",
			`delete { ids: ["alice"] }`,
			`deleted: 1`,
			`players { key: "rabbit"   value { name: "Rabbit"   score: 200 } }
			 players { key: "caterpillar" value { name: "Caterpillar" score: 300 } }
			 players { key: "cheshire"  value { name: "Cheshire"  score: 200 } }`},
		{"delete a missing player is not an error",
			`delete { ids: ["nope"] }`, ``, ``},
		{"delete several: only players that existed are counted, once each",
			`delete { ids: ["alice", "nope", "alice", "rabbit"] }`,
			`deleted: 2`,
			`players { key: "caterpillar" value { name: "Caterpillar" score: 300 } }
			 players { key: "cheshire"  value { name: "Cheshire"  score: 200 } }`},
		{"delete all",
			`delete { all: true }`, `deleted: 4`, noPlayers},
		{"delete without targets",
			`delete {}`, `code: CODE_INVALID_ARGUMENT`, ``},

		// ---- malformed command ----
		{"an empty command",
			``, `code: CODE_INVALID_ARGUMENT`, ``},
	}
}

// ReplayCommands returns a sequence of reads, writes, and failures on Fixture.
func ReplayCommands() []string {
	return []string{
		`create { id: "eve" name: "Eve" }`,
		`create { id: "alice" name: "dup" }`,
		`increment { increments { id: "eve" delta: 200 } increments { id: "alice" delta: 100 } }`,
		`read {}`,
		`increment { increments { id: "alice" delta: 1 } increments { id: "nope" delta: 1 } }`,
		`read { limit: 3 }`,
		`delete { ids: ["rabbit", "nope"] }`,
		`read { ids { ids: ["alice", "eve", "cheshire"] } }`,
		`delete { all: true }`,
		`read {}`,
	}
}
