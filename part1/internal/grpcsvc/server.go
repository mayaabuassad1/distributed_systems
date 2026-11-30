// Package grpcsvc translates leaderboard RPCs into queued commands.
package grpcsvc

import (
	"context"
	"errors"
	"io"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/mayaabuassad1/distributed_systems/gen/leaderboard/v1"
	"github.com/mayaabuassad1/distributed_systems/internal/executor"
)

// Server implements the gRPC API without accessing the state directly.
type Server struct {
	pb.UnimplementedLeaderboardServiceServer

	nodeID string
	exec   *executor.Executor
}

func New(nodeID string, exec *executor.Executor) *Server {
	return &Server{nodeID: nodeID, exec: exec}
}

func (s *Server) CreatePlayer(ctx context.Context, req *pb.CreatePlayerRequest) (*pb.CreatePlayerResponse, error) {
	result, err := s.run(ctx, createCommand(req))
	if err != nil {
		return nil, err
	}
	return &pb.CreatePlayerResponse{Player: result.GetPlayers()[0]}, nil
}

func (s *Server) GetPlayers(req *pb.GetPlayersRequest, stream pb.LeaderboardService_GetPlayersServer) error {
	result, err := s.run(stream.Context(), readCommand(req))
	if err != nil {
		return err
	}
	players := result.GetPlayers()
	if len(players) == 0 {
		return stream.Send(&pb.GetPlayersResponse{Fin: true})
	}
	for i, player := range players {
		if err := stream.Send(&pb.GetPlayersResponse{Player: player, Fin: i == len(players)-1}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) IncrementScores(stream pb.LeaderboardService_IncrementScoresServer) error {
	reqs, err := recvAll(stream.Recv)
	if err != nil {
		return err
	}
	result, err := s.run(stream.Context(), incrementCommand(reqs))
	if err != nil {
		return err
	}
	return stream.SendAndClose(&pb.IncrementScoresResponse{Players: result.GetPlayers()})
}

func (s *Server) DeletePlayers(stream pb.LeaderboardService_DeletePlayersServer) error {
	reqs, err := recvAll(stream.Recv)
	if err != nil {
		return err
	}
	cmd, err := deleteCommand(reqs)
	if err != nil {
		return err
	}
	result, err := s.run(stream.Context(), cmd)
	if err != nil {
		return err
	}
	return stream.SendAndClose(&pb.DeletePlayersResponse{Deleted: result.GetDeleted(), NodeId: s.nodeID})
}

func (s *Server) run(ctx context.Context, cmd *pb.Command) (*pb.Result, error) {
	result, err := s.exec.Submit(ctx, cmd)
	if errors.Is(err, executor.ErrStopped) {
		return nil, status.Error(codes.Unavailable, err.Error())
	}
	if err != nil {
		return nil, status.FromContextError(err).Err()
	}
	return result, statusFromResult(result)
}

// recvAll reads an entire client stream before any command is submitted.
func recvAll[T any](recv func() (*T, error)) ([]*T, error) {
	var all []*T
	for {
		msg, err := recv()
		if errors.Is(err, io.EOF) {
			return all, nil
		}
		if err != nil {
			return nil, err
		}
		all = append(all, msg)
	}
}
