package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pb "github.com/mayaabuassad1/distributed_systems/gen/leaderboard/v1"
	"github.com/mayaabuassad1/distributed_systems/internal/executor"
	"github.com/mayaabuassad1/distributed_systems/internal/grpcsvc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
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

func TestIncrementBatchReplySize(t *testing.T) {
	const replyLimit = 4 << 20 // gRPC's default receive limit
	name := strings.Repeat("x", 3*replyLimit/4)
	alice := &pb.Player{Id: "alice", Name: name, Score: 127}
	bob := &pb.Player{Id: "bob", Name: name[:replyLimit/4], Score: 1}
	reply := &pb.IncrementScoresResponse{Players: []*pb.Player{alice, bob}}
	bob.Name = bob.Name[:len(bob.Name)-(proto.Size(reply)-replyLimit)]
	if size := proto.Size(reply); size != replyLimit {
		t.Fatalf("fixture reply size = %d, want %d", size, replyLimit)
	}
	alice.Score, bob.Score = 126, 0
	exec := executor.New(&pb.State{Players: map[string]*pb.Player{"alice": alice, "bob": bob}})
	go exec.Run(t.Context())

	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	pb.RegisterLeaderboardServiceServer(server, grpcsvc.New("test", exec))
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///test", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	handler := NewHTTPHandler(pb.NewLeaderboardServiceClient(conn), http.NewServeMux())

	patch := func() *httptest.ResponseRecorder {
		const batch = `{"updates":[{"id":"alice","increment":1},{"id":"bob","increment":1}]}`
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPatch, "/v1/players", strings.NewReader(batch))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}
	if response := patch(); response.Code != http.StatusOK {
		t.Fatalf("batch at reply limit: HTTP %d, want 200", response.Code)
	}
	// Alice's next score, 128, takes one more protobuf byte. Reject the
	// entire batch, including Bob's update, even if the client retries it.
	for range 2 {
		response := patch()
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "result exceeds") {
			t.Fatalf("batch above reply limit: HTTP %d, want 400 with a size error", response.Code)
		}
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v1/players", nil))
	var board struct {
		Players []struct {
			ID    string `json:"id"`
			Score int64  `json:"score"`
		} `json:"players"`
	}
	if response.Code != http.StatusOK {
		t.Fatalf("read after rejected batches: HTTP %d, want 200", response.Code)
	}
	if err := json.NewDecoder(response.Body).Decode(&board); err != nil {
		t.Fatal(err)
	}
	if len(board.Players) != 2 || board.Players[0].ID != "alice" || board.Players[0].Score != 127 ||
		board.Players[1].ID != "bob" || board.Players[1].Score != 1 {
		t.Fatalf("scores after rejected batches = %+v, want alice 127 and bob 1", board.Players)
	}
}
