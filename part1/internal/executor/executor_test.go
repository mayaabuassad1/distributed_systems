package executor_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	pb "github.com/mayaabuassad1/distributed_systems/gen/leaderboard/v1"
	"github.com/mayaabuassad1/distributed_systems/internal/executor"
	"github.com/mayaabuassad1/distributed_systems/internal/sm"
	"github.com/mayaabuassad1/distributed_systems/internal/smtest"
	"google.golang.org/protobuf/proto"
)

func start(t *testing.T, state *pb.State) *executor.Executor {
	t.Helper()
	e := executor.New(state)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("executor did not stop")
		}
	})
	return e
}

func submit(t *testing.T, e *executor.Executor, command string) *pb.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := e.Submit(ctx, smtest.Parse(t, command, &pb.Command{}))
	if err != nil {
		t.Fatalf("Submit(%s): %v", command, err)
	}
	return result
}

func compareWithExecute(t *testing.T, commands ...string) {
	t.Helper()
	reference := smtest.Fixture(t)
	e := start(t, smtest.Fixture(t))
	// The last read also compares the full observable state.
	for _, command := range append(commands, "read {}") {
		got := submit(t, e, command)
		want := sm.Execute(reference, smtest.Parse(t, command, &pb.Command{}))
		if !proto.Equal(got, want) {
			t.Fatalf("%s: got %v, want %v", command, got, want)
		}
	}
}

func TestSameAsExecute(t *testing.T) {
	for _, tc := range smtest.ExecuteCases() {
		t.Run(tc.Name, func(t *testing.T) {
			compareWithExecute(t, tc.Command)
		})
	}
	t.Run("mixed command sequence", func(t *testing.T) {
		compareWithExecute(t, smtest.ReplayCommands()...)
	})
}

func TestConcurrentIncrements(t *testing.T) {
	const increments = 200
	state := smtest.Fixture(t)
	before := state.GetPlayers()["alice"].GetScore()
	e := start(t, state)
	cmd := smtest.Parse(t, `increment { increments { id: "alice" delta: 1 } }`, &pb.Command{})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	begin := make(chan struct{})
	var writers sync.WaitGroup
	for range increments {
		writers.Go(func() {
			<-begin
			result, err := e.Submit(ctx, cmd)
			if err != nil || result.GetCode() != pb.Code_CODE_OK || len(result.GetPlayers()) != 1 {
				t.Errorf("increment failed: result %v, error %v", result, err)
			}
		})
	}
	close(begin)
	writers.Wait()

	players := submit(t, e, `read { id: "alice" }`).GetPlayers()
	if want := before + increments; len(players) != 1 || players[0].GetScore() != want {
		t.Fatalf("read returned %v, want alice with score %d", players, want)
	}
}

func TestSubmitTimeout(t *testing.T) {
	e := executor.New(sm.NewState())
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := e.Submit(ctx, &pb.Command{Kind: &pb.Command_Read{Read: &pb.ReadCmd{}}})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Submit without Run: %v, want deadline exceeded", err)
	}
}

func TestSubmitAfterShutdown(t *testing.T) {
	e := executor.New(sm.NewState())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e.Run(ctx)

	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := e.Submit(ctx, &pb.Command{})
	if !errors.Is(err, executor.ErrStopped) {
		t.Fatalf("Submit after Run stopped: %v, want %v", err, executor.ErrStopped)
	}
}
