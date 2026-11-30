// Package executor serializes commands on a single leaderboard state.
package executor

import (
	"context"
	"errors"

	pb "github.com/mayaabuassad1/distributed_systems/gen/leaderboard/v1"
	"github.com/mayaabuassad1/distributed_systems/internal/sm"
)

const queueSize = 1024

// ErrStopped means the executor is no longer running.
var ErrStopped = errors.New("executor stopped")

type request struct {
	cmd   *pb.Command
	reply chan *pb.Result
}

// Executor owns the state and runs its queued commands in order.
type Executor struct {
	state   *pb.State
	queue   chan request
	stopped chan struct{}
}

// New takes ownership of state. Start Run once before serving requests.
func New(state *pb.State) *Executor {
	return &Executor{
		state:   state,
		queue:   make(chan request, queueSize),
		stopped: make(chan struct{}),
	}
}

// Submit queues cmd and waits for its result. A queued command may still run
// after the caller's context ends, so callers must leave cmd immutable.
func (e *Executor) Submit(ctx context.Context, cmd *pb.Command) (*pb.Result, error) {
	// Refuse requests that arrive after cancellation or shutdown, even if
	// there is room in the queue.
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-e.stopped:
		return nil, ErrStopped
	default:
	}

	// Run can send the result even if this caller has stopped waiting.
	r := request{cmd: cmd, reply: make(chan *pb.Result, 1)}
	select {
	case e.queue <- r:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-e.stopped:
		return nil, ErrStopped
	}

	select {
	case result := <-r.reply:
		return result, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-e.stopped:
		// A command can finish just before Run stops.
		select {
		case result := <-r.reply:
			return result, nil
		default:
			return nil, ErrStopped
		}
	}
}

// Run executes commands in queue order until ctx is canceled.
func (e *Executor) Run(ctx context.Context) {
	defer close(e.stopped)
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case r := <-e.queue:
			r.reply <- sm.Execute(e.state, r.cmd)
		}
	}
}
