// PART II, STEP 3 — Testing the command logic (the EXAMPLE, a few cases).
//
// The logic has no I/O, so no server is needed: build a state, run a
// command, compare the Result's code and the state after it with what you
// expect. States and commands are written in protobuf's text format
// (prototext): short and readable. Extend this with every command and every
// error of YOUR service.
package sm

import (
	"testing"

	pb "github.com/mayaabuassad1/distributed_systems/gen/leaderboard/v1"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
)

// The tests build a state by hand, run a command and compare the Result and the
// state after it with what is expected. Commands, results and states are written
// in protobuf's text format. Messages are compared with proto.Equal, never with ==.

// fixtureText is the initial state of every test. rabbit and cheshire are tied on
// score 200, so the tie-break (id ascending) is exercised.
const fixtureText = `
players { key: "alice" value { name: "Alice" score: 100 } }
players { key: "rabbit"   value { name: "Rabbit"   score: 200 } }
players { key: "caterpillar" value { name: "Caterpillar" score: 300 } }
players { key: "cheshire"  value { name: "Cheshire"  score: 200 } }
`

// noPlayers is the expected state "no player at all" (a comment parses to an empty State;
// proto.Equal treats an empty map and a missing map alike).
const noPlayers = `# no players`

// parse fills msg from text; an unknown field name is an error, so typos fail loudly.
func parse[M proto.Message](t *testing.T, text string, msg M) M {
	t.Helper()
	if err := prototext.Unmarshal([]byte(text), msg); err != nil {
		t.Fatalf("bad test text: %v\n%s", err, text)
	}
	return msg
}

// state parses a State; the map key is copied into each player's id, so the
// text does not need to repeat it.
func state(t *testing.T, text string) *pb.State {
	t.Helper()
	s := parse(t, text, &pb.State{})
	for id, p := range s.Players {
		p.Id = id
	}
	return s
}

// fixture returns a FRESH state on every call, so tests cannot affect each other.
func fixture(t *testing.T) *pb.State { t.Helper(); return state(t, fixtureText) }

// gotResult drops the message of a Result: it is free text for people, so it is not compared.
func gotResult(r *pb.Result) *pb.Result {
	c := proto.Clone(r).(*pb.Result)
	c.Message = ""
	return c
}

func TestExecute(t *testing.T) {
	tests := []struct {
		name    string
		command string // a Command
		result  string // the expected Result (without message)
		after   string // the State after the command; "" = unchanged
	}{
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
			fixtureText + `players { key: "eve" value { name: "Eve" } }`},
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
			`increment { increments { id: "caterpillar" delta: 5 } increments { id: "alice" delta: 20 } }`,
			`players { id: "caterpillar" name: "Caterpillar" score: 305 }
			 players { id: "alice" name: "Alice" score: 120 }`,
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
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := fixture(t)
			r := Execute(s, parse(t, tc.command, &pb.Command{}))

			if want := parse(t, tc.result, &pb.Result{}); !proto.Equal(gotResult(r), want) {
				t.Errorf("result = %v, want %v", prototext.Format(gotResult(r)), prototext.Format(want))
			}
			want := fixture(t) // "" means: unchanged
			if tc.after != "" {
				want = state(t, tc.after)
			}
			if !proto.Equal(s, want) {
				t.Errorf("state after = %v, want %v", prototext.Format(s), prototext.Format(want))
			}
		})
	}
}

// A result must not alias the state: changing the result must not change the state.
func TestResultsDoNotAliasState(t *testing.T) {
	s := fixture(t)
	r := Execute(s, parse(t, `read {}`, &pb.Command{}))
	r.Players[0].Score = -1
	r.Players[0].Name = "changed"
	if !proto.Equal(s, fixture(t)) {
		t.Fatalf("mutating a read result changed the state: %v", prototext.Format(s))
	}
}

// Determinism: two copies of the fixture, the same commands in the same order,
// end in equal states with equal results. The commands mix every kind, failures
// included, and read all players so that map iteration order would show.
func TestDeterminism(t *testing.T) {
	commands := []string{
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
	for i := 0; i < 20; i++ { // repeat: Go randomizes map order per range statement
		a, b := fixture(t), fixture(t)
		for _, c := range commands {
			ra := Execute(a, parse(t, c, &pb.Command{}))
			rb := Execute(b, parse(t, c, &pb.Command{}))
			if !proto.Equal(ra, rb) {
				t.Fatalf("run %d, command %q: results differ:\n%v\n%v", i, c, prototext.Format(ra), prototext.Format(rb))
			}
			if !proto.Equal(a, b) {
				t.Fatalf("run %d, command %q: states differ", i, c)
			}
		}
	}
}

// Ties on score are always broken by id ascending, however many there are.
func TestTieBreak(t *testing.T) {
	s := state(t, `
players { key: "d" value { name: "D" score: 7 } }
players { key: "b" value { name: "B" score: 7 } }
players { key: "c" value { name: "C" score: 7 } }
players { key: "a" value { name: "A" score: 7 } }`)
	for i := 0; i < 20; i++ {
		r := Execute(s, parse(t, `read {}`, &pb.Command{}))
		var ids string
		for _, p := range r.Players {
			ids += p.Id
		}
		if ids != "abcd" {
			t.Fatalf("order = %q, want %q", ids, "abcd")
		}
	}
}

// Snapshots: a state restored from a snapshot equals the state it was taken of,
// and the snapshot is a copy, not a view.
func TestSnapshotRoundTrip(t *testing.T) {
	s := fixture(t)
	Execute(s, parse(t, `increment { increments { id: "alice" delta: 5 } }`, &pb.Command{}))

	snap := TakeSnapshot(s, 7)
	if snap.Applied != 7 {
		t.Fatalf("applied = %d, want 7", snap.Applied)
	}
	// Changing the state afterwards must not change the snapshot.
	Execute(s, parse(t, `delete { all: true }`, &pb.Command{}))
	if len(snap.State.Players) != 4 {
		t.Fatalf("snapshot changed with the state: %v", prototext.Format(snap))
	}

	restored, applied := Restore(snap)
	if applied != 7 {
		t.Errorf("restored applied = %d, want 7", applied)
	}
	want := fixture(t)
	want.Players["alice"].Score = 105
	if !proto.Equal(restored, want) {
		t.Errorf("restored = %v, want %v", prototext.Format(restored), prototext.Format(want))
	}
	// The restored state is a copy: running commands on it leaves the snapshot alone.
	Execute(restored, parse(t, `delete { all: true }`, &pb.Command{}))
	if len(snap.State.Players) != 4 {
		t.Errorf("snapshot changed when the restored state changed")
	}
}

// A snapshot written by hand may leave Player.id out and may be empty.
func TestRestoreFromText(t *testing.T) {
	snap := parse(t, `
state { players { key: "x" value { name: "X" score: 3 } } }
applied: 42`, &pb.Snapshot{})
	st, applied := Restore(snap)
	if applied != 42 || st.Players["x"].GetId() != "x" || st.Players["x"].GetScore() != 3 {
		t.Fatalf("restore from text: applied=%d state=%v", applied, prototext.Format(st))
	}

	st, applied = Restore(nil)
	if applied != 0 || st.Players == nil || len(st.Players) != 0 {
		t.Fatalf("restore of nil: applied=%d state=%v", applied, prototext.Format(st))
	}
	if r := Execute(st, parse(t, `create { id: "a" name: "A" }`, &pb.Command{})); r.Code != pb.Code_CODE_OK {
		t.Fatalf("create on a restored empty state: %v", prototext.Format(r))
	}
}
