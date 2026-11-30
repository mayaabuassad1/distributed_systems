package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pb "github.com/mayaabuassad1/distributed_systems/gen/leaderboard/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type readClient struct {
	pb.LeaderboardServiceClient
	stream *readStream
}

func (c readClient) GetPlayers(context.Context, *pb.GetPlayersRequest, ...grpc.CallOption) (pb.LeaderboardService_GetPlayersClient, error) {
	return c.stream, nil
}

type readStream struct {
	grpc.ClientStream
	frames []*pb.GetPlayersResponse
	end    error
}

func (s *readStream) Recv() (*pb.GetPlayersResponse, error) {
	if len(s.frames) == 0 {
		return nil, s.end
	}
	frame := s.frames[0]
	s.frames = s.frames[1:]
	return frame, nil
}

func TestGetPlayersStreamCompletion(t *testing.T) {
	cases := []struct {
		name   string
		frames []*pb.GetPlayersResponse
		end    error
		status int
		body   string
	}{
		{"empty with fin", []*pb.GetPlayersResponse{{Fin: true}}, io.EOF, http.StatusOK, `"players":[]`},
		{"missing fin", []*pb.GetPlayersResponse{{Player: &pb.Player{Id: "alice"}}}, io.EOF, http.StatusInternalServerError, "ended without fin"},
		{"frame after fin", []*pb.GetPlayersResponse{{Fin: true}, {Fin: true}}, io.EOF, http.StatusInternalServerError, "message after fin"},
		{"error after fin", []*pb.GetPlayersResponse{{Fin: true}}, status.Error(codes.Unavailable, "upstream stopped"), http.StatusServiceUnavailable, "upstream stopped"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := readClient{stream: &readStream{frames: tc.frames, end: tc.end}}
			handler := NewHTTPHandler(client, http.NewServeMux())
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/players", nil))
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.body) {
				t.Fatalf("response = %d %s, want %d and %q", response.Code, response.Body, tc.status, tc.body)
			}
		})
	}
}
