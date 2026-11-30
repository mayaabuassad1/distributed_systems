// PART II, STEP 3 — Testing the command logic.
//
// The logic has no I/O, so no server is needed: build a state, run a
// command, compare the Result's code and the state after it with what you
// expect. States and commands are written in protobuf's text format
// (prototext): short and readable.
package sm

import (
	"testing"

	pb "github.com/mayaabuassad1/distributed_systems/gen/leaderboard/v1"
	"github.com/mayaabuassad1/distributed_systems/internal/smtest"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
)

// The tests build a state by hand, run a command and compare the Result and the
// state after it with what is expected. Commands, results and states are written
// in protobuf's text format. Messages are compared with proto.Equal, never with ==.

// gotResult drops the message of a Result: it is free text for people, so it is not compared.
func gotResult(r *pb.Result) *pb.Result {
	c := proto.Clone(r).(*pb.Result)
	c.Message = ""
	return c
}

func TestExecute(t *testing.T) {
	for _, tc := range smtest.ExecuteCases() {
		t.Run(tc.Name, func(t *testing.T) {
			s := smtest.Fixture(t)
			r := Execute(s, smtest.Parse(t, tc.Command, &pb.Command{}))

			if want := smtest.Parse(t, tc.Result, &pb.Result{}); !proto.Equal(gotResult(r), want) {
				t.Errorf("result = %v, want %v", prototext.Format(gotResult(r)), prototext.Format(want))
			}
			want := smtest.Fixture(t) // "" means: unchanged
			if tc.After != "" {
				want = smtest.State(t, tc.After)
			}
			if !proto.Equal(s, want) {
				t.Errorf("state after = %v, want %v", prototext.Format(s), prototext.Format(want))
			}
		})
	}
}

// A result must not alias the state: changing the result must not change the state.
func TestResultsDoNotAliasState(t *testing.T) {
	s := smtest.Fixture(t)
	r := Execute(s, smtest.Parse(t, `read {}`, &pb.Command{}))
	r.Players[0].Score = -1
	r.Players[0].Name = "changed"
	if !proto.Equal(s, smtest.Fixture(t)) {
		t.Fatalf("mutating a read result changed the state: %v", prototext.Format(s))
	}
}

// Determinism: two copies of the fixture, the same commands in the same order,
// end in equal states with equal results. The commands mix every kind, failures
// included, and read all players so that map iteration order would show.
func TestDeterminism(t *testing.T) {
	commands := smtest.ReplayCommands()
	for i := 0; i < 20; i++ { // repeat: Go randomizes map order per range statement
		a, b := smtest.Fixture(t), smtest.Fixture(t)
		for _, c := range commands {
			ra := Execute(a, smtest.Parse(t, c, &pb.Command{}))
			rb := Execute(b, smtest.Parse(t, c, &pb.Command{}))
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
	s := smtest.State(t, `
players { key: "d" value { name: "D" score: 7 } }
players { key: "b" value { name: "B" score: 7 } }
players { key: "c" value { name: "C" score: 7 } }
players { key: "a" value { name: "A" score: 7 } }`)
	for i := 0; i < 20; i++ {
		r := Execute(s, smtest.Parse(t, `read {}`, &pb.Command{}))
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
	s := smtest.Fixture(t)
	Execute(s, smtest.Parse(t, `increment { increments { id: "alice" delta: 5 } }`, &pb.Command{}))

	snap := TakeSnapshot(s, 7)
	if snap.Applied != 7 {
		t.Fatalf("applied = %d, want 7", snap.Applied)
	}
	// Changing the state afterwards must not change the snapshot.
	Execute(s, smtest.Parse(t, `delete { all: true }`, &pb.Command{}))
	if len(snap.State.Players) != 4 {
		t.Fatalf("snapshot changed with the state: %v", prototext.Format(snap))
	}

	restored, applied := Restore(snap)
	if applied != 7 {
		t.Errorf("restored applied = %d, want 7", applied)
	}
	want := smtest.Fixture(t)
	want.Players["alice"].Score = 105
	if !proto.Equal(restored, want) {
		t.Errorf("restored = %v, want %v", prototext.Format(restored), prototext.Format(want))
	}
	// The restored state is a copy: running commands on it leaves the snapshot alone.
	Execute(restored, smtest.Parse(t, `delete { all: true }`, &pb.Command{}))
	if len(snap.State.Players) != 4 {
		t.Errorf("snapshot changed when the restored state changed")
	}
}

// A snapshot written by hand may leave Player.id out and may be empty.
func TestRestoreFromText(t *testing.T) {
	snap := smtest.Parse(t, `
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
	if r := Execute(st, smtest.Parse(t, `create { id: "a" name: "A" }`, &pb.Command{})); r.Code != pb.Code_CODE_OK {
		t.Fatalf("create on a restored empty state: %v", prototext.Format(r))
	}
}
