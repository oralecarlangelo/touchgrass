package profiler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"regexp"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

const (
	socketPath    = "/run/touchgrass-profiler.sock"
	maxResponse   = 2 << 20
	captureBudget = 20 * time.Second
)

var (
	// ErrUnavailable covers absent helpers, denied permissions and stale targets.
	ErrUnavailable = errors.New("local CPU profiler unavailable")
	targetID       = regexp.MustCompile("^(?:[a-f0-9]{64}|host:(?:docker|containerd|touchgrass))$")
	generationID   = regexp.MustCompile("^[a-f0-9]{32}$")
)

// Ready checks helper access, cgroup identity and event permissions without capturing.
func Ready(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	_, err := call(ctx, id, "")

	return err
}

// Capture asks for a fixed 15-second profile of the same target generation.
func Capture(ctx context.Context, id, generation string) ([]model.ProfileStack, error) {
	if !generationID.MatchString(generation) {
		return nil, ErrUnavailable
	}

	ctx, cancel := context.WithTimeout(ctx, captureBudget)
	defer cancel()

	return call(ctx, id, generation)
}

type request struct {
	ID         string
	Generation string
}

func call(ctx context.Context, id, generation string) ([]model.ProfileStack, error) {
	if !targetID.MatchString(id) {
		return nil, ErrUnavailable
	}

	var dialer net.Dialer

	conn, err := dialer.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer closeConn(conn)

	return exchange(ctx, conn, request{ID: id, Generation: generation})
}

// A failed socket close cannot alter a completed response. Cancellation
// may already have closed the socket.
func closeConn(conn net.Conn) { _ = conn.Close() }

func exchange(ctx context.Context, conn net.Conn, req request) ([]model.ProfileStack, error) {
	stop := context.AfterFunc(ctx, func() { closeConn(conn) })
	defer stop()

	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return nil, ErrUnavailable
	}

	data, err := io.ReadAll(io.LimitReader(conn, maxResponse+1))

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	if err != nil || len(data) > maxResponse {
		return nil, ErrUnavailable
	}

	return decode(data)
}

func decode(data []byte) ([]model.ProfileStack, error) {
	var stacks []model.ProfileStack
	if json.Unmarshal(data, &stacks) != nil || stacks == nil || len(stacks) > maxStacks {
		return nil, ErrUnavailable
	}

	for _, stack := range stacks {
		if len(stack.Frames) == 0 || len(stack.Frames) > maxDepth || stack.Count <= 0 {
			return nil, ErrUnavailable
		}

		for _, name := range stack.Frames {
			if safeSymbol(name) != name {
				return nil, ErrUnavailable
			}
		}
	}

	return stacks, nil
}
