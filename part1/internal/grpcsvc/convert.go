// PART II, STEP 1 — Converters between the API messages (leaderboard.proto) and the
// state machine's commands and results (sm.proto). Written by hand, one per
// RPC: the state machine never sees a gRPC request, and the API never sees a
// Command.
package grpcsvc

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/mayaabuassad1/distributed_systems/gen/leaderboard/v1"
)

const maxIncrementReplyBytes = 4 << 20 // gRPC's default client receive limit

// readCommand: GetPlayers -> a ReadCmd. No selector means every player.
func readCommand(req *pb.GetPlayersRequest) *pb.Command {
	r := &pb.ReadCmd{Limit: req.GetLimit()}
	switch sel := req.GetSelect().(type) {
	case *pb.GetPlayersRequest_Id:
		r.Select = &pb.ReadCmd_Id{Id: sel.Id}
	case *pb.GetPlayersRequest_Ids:
		r.Select = &pb.ReadCmd_Ids{Ids: sel.Ids}
	}
	return &pb.Command{Kind: &pb.Command_Read{Read: r}}
}

// createCommand: CreatePlayer -> a CreateCmd.
func createCommand(req *pb.CreatePlayerRequest) *pb.Command {
	return &pb.Command{Kind: &pb.Command_Create{Create: &pb.CreateCmd{
		Id:   req.GetId(),
		Name: req.GetName(),
	}}}
}

// incrementCommand: the whole IncrementScores stream -> ONE IncrementCmd, so
// that the batch stays all or nothing.
func incrementCommand(reqs []*pb.IncrementScoresRequest) *pb.Command {
	items := make([]*pb.Increment, 0, len(reqs))
	for _, r := range reqs {
		items = append(items, &pb.Increment{Id: r.GetId(), Delta: r.GetDelta()})
	}
	return &pb.Command{Kind: &pb.Command_Increment{Increment: &pb.IncrementCmd{
		Increments:     items,
		MaxResultBytes: maxIncrementReplyBytes,
	}}}
}

// deleteCommand: the whole DeletePlayers stream -> ONE DeleteCmd. Each request
// names one player or asks for all of them; "all" must be true when present.
func deleteCommand(reqs []*pb.DeletePlayersRequest) (*pb.Command, error) {
	d := &pb.DeleteCmd{}
	for _, r := range reqs {
		switch target := r.GetTarget().(type) {
		case *pb.DeletePlayersRequest_Id:
			if target.Id == "" {
				return nil, status.Error(codes.InvalidArgument, "player ID cannot be empty")
			}
			d.Ids = append(d.Ids, target.Id)
		case *pb.DeletePlayersRequest_All:
			if !target.All {
				return nil, status.Error(codes.InvalidArgument, "delete all must be true to delete all players")
			}
			d.All = true
		default:
			return nil, status.Error(codes.InvalidArgument, "invalid delete target")
		}
	}
	return &pb.Command{Kind: &pb.Command_Delete{Delete: d}}, nil
}

// statusFromResult turns the outcome code of a command into a gRPC status
// (nil for CODE_OK). Part I maps these statuses to HTTP in one place.
func statusFromResult(r *pb.Result) error {
	switch r.GetCode() {
	case pb.Code_CODE_OK:
		return nil
	case pb.Code_CODE_NOT_FOUND:
		return status.Error(codes.NotFound, r.GetMessage())
	case pb.Code_CODE_ALREADY_EXISTS:
		return status.Error(codes.AlreadyExists, r.GetMessage())
	case pb.Code_CODE_INVALID_ARGUMENT:
		return status.Error(codes.InvalidArgument, r.GetMessage())
	default:
		return status.Errorf(codes.Internal, "unknown result code %v: %s", r.GetCode(), r.GetMessage())
	}
}
