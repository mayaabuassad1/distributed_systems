// PART II, STEP 2 — The command logic of the leaderboard.
//
// Package sm is the state machine: a state, and commands that read it or
// update it. It is pure: no I/O, no clocks, no randomness, no goroutines, no
// locks, no globals. Every replica that starts from the same state and runs
// the same commands in the same order ends in the same state, with the same
// results (Part III relies on this).
//
//   - Execute runs one command on the state: it updates the state in place
//     and returns the Result for the client. It is the only code that
//     changes the state.
//   - A command that fails changes nothing: a Write is all or nothing.
//
// Entries in the state are never modified, only replaced, so results may
// share them with the state.
package sm

import (
	"fmt"
	"math"
	"sort"

	"google.golang.org/protobuf/proto"

	pb "github.com/mayaabuassad1/distributed_systems/gen/leaderboard/v1"
)

// NewState returns an empty state, ready for Execute.
func NewState() *pb.State { return &pb.State{Players: map[string]*pb.Player{}} }

// Execute runs c on s, changes s in place, and returns the result for the
// client. Failures are reported in Result.Code, never as a Go error, so that
// every replica computes the same Result.
func Execute(s *pb.State, c *pb.Command) *pb.Result {
	if s.Players == nil {
		s.Players = map[string]*pb.Player{}
	}
	switch k := c.GetKind().(type) {
	case *pb.Command_Read:
		return read(s, k.Read)
	case *pb.Command_Create:
		return create(s, k.Create)
	case *pb.Command_Increment:
		return increment(s, k.Increment)
	case *pb.Command_Delete:
		return remove(s, k.Delete)
	default:
		return fail(pb.Code_CODE_INVALID_ARGUMENT, "empty or unknown command")
	}
}

// Restore loads a state from a snapshot and returns it with the number of
// commands applied to reach it. The snapshot is copied, never shared. The map
// key is the player's id, so a snapshot may leave Player.id out.
func Restore(snap *pb.Snapshot) (*pb.State, int64) {
	st := &pb.State{}
	if snap.GetState() != nil {
		st = proto.Clone(snap.GetState()).(*pb.State)
	}
	if st.Players == nil {
		st.Players = map[string]*pb.Player{}
	}
	for id, p := range st.Players {
		if p == nil {
			delete(st.Players, id)
			continue
		}
		p.Id = id
	}
	return st, snap.GetApplied()
}

// TakeSnapshot copies the whole state, with the number of commands applied.
func TakeSnapshot(s *pb.State, applied int64) *pb.Snapshot {
	return &pb.Snapshot{State: proto.Clone(s).(*pb.State), Applied: applied}
}

// ---------------------------------------------------------------------------
// Commands
// ---------------------------------------------------------------------------

// read selects players, sorts them (score descending, id ascending), then
// applies the limit. Only a single-id read can answer NOT_FOUND.
func read(s *pb.State, r *pb.ReadCmd) *pb.Result {
	if r.GetLimit() < 0 {
		return fail(pb.Code_CODE_INVALID_ARGUMENT, "limit %d must be non-negative", r.GetLimit())
	}
	var out []*pb.Player
	switch sel := r.GetSelect().(type) {
	case *pb.ReadCmd_Id:
		if sel.Id == "" {
			return fail(pb.Code_CODE_INVALID_ARGUMENT, "player ID cannot be empty")
		}
		p, ok := s.Players[sel.Id]
		if !ok {
			return fail(pb.Code_CODE_NOT_FOUND, "player %q not found", sel.Id)
		}
		out = append(out, p)
	case *pb.ReadCmd_Ids:
		seen := make(map[string]bool)
		for _, id := range sel.Ids.GetIds() {
			if id == "" {
				return fail(pb.Code_CODE_INVALID_ARGUMENT, "player ID cannot be empty")
			}
			if seen[id] {
				continue // a repeated id counts once
			}
			seen[id] = true
			if p, ok := s.Players[id]; ok { // unknown ids are skipped
				out = append(out, p)
			}
		}
	default: // no selector: every player
		for _, p := range s.Players {
			out = append(out, p)
		}
	}
	sortPlayers(out) // the total order makes Go's map order irrelevant
	if n := int(r.GetLimit()); n > 0 && n < len(out) {
		out = out[:n]
	}
	return &pb.Result{Players: clonePlayers(out)}
}

// create adds a player with score 0.
func create(s *pb.State, c *pb.CreateCmd) *pb.Result {
	if c.GetId() == "" || c.GetName() == "" {
		return fail(pb.Code_CODE_INVALID_ARGUMENT, "player ID and name are required")
	}
	if _, exists := s.Players[c.GetId()]; exists {
		return fail(pb.Code_CODE_ALREADY_EXISTS, "player %q already exists", c.GetId())
	}
	p := &pb.Player{Id: c.GetId(), Name: c.GetName(), Score: 0}
	s.Players[p.Id] = p
	return &pb.Result{Players: clonePlayers([]*pb.Player{p})}
}

// increment adds a positive delta to the score of each listed player. The
// whole batch is checked first and the new players are built on the side;
// only when every item is valid are they put into the state.
//
// Checks per item, in this order: empty id, non-positive delta, unknown
// player, int64 overflow, repeated id. Players in the state are never
// modified, only replaced, so results never alias state that later changes.
func increment(s *pb.State, c *pb.IncrementCmd) *pb.Result {
	items := c.GetIncrements()
	if len(items) == 0 {
		return fail(pb.Code_CODE_INVALID_ARGUMENT, "no score increments received")
	}
	next := make([]*pb.Player, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		id, delta := it.GetId(), it.GetDelta()
		if id == "" {
			return fail(pb.Code_CODE_INVALID_ARGUMENT, "player ID cannot be empty")
		}
		if delta <= 0 {
			return fail(pb.Code_CODE_INVALID_ARGUMENT, "delta %d must be positive for player %q", delta, id)
		}
		cur, ok := s.Players[id]
		if !ok {
			return fail(pb.Code_CODE_NOT_FOUND, "player %q not found", id)
		}
		if cur.GetScore() > math.MaxInt64-delta {
			return fail(pb.Code_CODE_INVALID_ARGUMENT, "score overflow for player %q", id)
		}
		if seen[id] {
			return fail(pb.Code_CODE_INVALID_ARGUMENT, "duplicate player ID %q in request", id)
		}
		seen[id] = true
		next = append(next, &pb.Player{Id: id, Name: cur.GetName(), Score: cur.GetScore() + delta})
	}
	result := &pb.Result{Players: next}
	// A successful increment Result and its RPC reply both encode only
	// repeated Players with one-byte field tags, so their byte sizes match.
	if limit := c.GetMaxResultBytes(); limit != 0 && uint64(proto.Size(result)) > uint64(limit) {
		return fail(pb.Code_CODE_INVALID_ARGUMENT, "increment result exceeds %d bytes", limit)
	}
	for _, p := range next { // commit: nothing above can fail any more
		s.Players[p.Id] = p
	}
	result.Players = clonePlayers(next) // request order
	return result
}

// remove deletes the listed players, or all of them. Unknown ids are not an
// error, so a delete is idempotent. Deleted counts the players really removed.
func remove(s *pb.State, d *pb.DeleteCmd) *pb.Result {
	if d.GetAll() {
		n := len(s.Players)
		clear(s.Players)
		return &pb.Result{Deleted: int32(n)}
	}
	if len(d.GetIds()) == 0 {
		return fail(pb.Code_CODE_INVALID_ARGUMENT, "no delete targets received")
	}
	for _, id := range d.GetIds() { // validate everything before deleting anything
		if id == "" {
			return fail(pb.Code_CODE_INVALID_ARGUMENT, "player ID cannot be empty")
		}
	}
	var n int32
	for _, id := range d.GetIds() {
		if _, ok := s.Players[id]; ok {
			delete(s.Players, id)
			n++
		}
	}
	return &pb.Result{Deleted: n}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func fail(code pb.Code, format string, args ...any) *pb.Result {
	return &pb.Result{Code: code, Message: fmt.Sprintf(format, args...)}
}

// sortPlayers orders by score descending, then id ascending. Ids are unique,
// so this is a total order and the result never depends on the input order.
func sortPlayers(ps []*pb.Player) {
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].GetScore() != ps[j].GetScore() {
			return ps[i].GetScore() > ps[j].GetScore()
		}
		return ps[i].GetId() < ps[j].GetId()
	})
}

func clonePlayers(ps []*pb.Player) []*pb.Player {
	out := make([]*pb.Player, len(ps))
	for i, p := range ps {
		out[i] = proto.Clone(p).(*pb.Player)
	}
	return out
}
