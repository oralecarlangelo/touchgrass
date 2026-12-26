package profiler

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
)

func TestInvalidTarget(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"host:sshd", "host:docker/../../", strings.Repeat("f", 63), "234", ""} {
		if targetID.MatchString(id) {
			t.Errorf("accepted %q", id)
		}
	}

	if _, err := Capture(t.Context(), "host:docker", ""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("empty generation: %v", err)
	}
}

func TestExchange(t *testing.T) {
	t.Parallel()

	for name, reply := range map[string]string{
		"valid":     "[{\"frames\":[\"work\",\"[unknown]\"],\"count\":2}]",
		"path":      "[{\"frames\":[\"/tmp/secrets\"],\"count\":2}]",
		"excessive": strings.Repeat("x", maxResponse+1),
		"missing":   "null",
		"malformed": "[{}]",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			client, server := net.Pipe()
			defer closeConn(client)

			done := make(chan struct{})
			go func() {
				defer close(done)
				defer closeConn(server)

				if _, err := server.Read(make([]byte, 512)); err == nil {
					if _, err := io.WriteString(server, reply); err != nil {
						t.Error(err)
					}
				}
			}()

			_, err := exchange(t.Context(), client, request{ID: "host:docker"})

			<-done

			if (err == nil) != (name == "valid") {
				t.Fatalf("unexpected exchange: %v", err)
			}
		})
	}
}

func TestDisconnectOnCancel(t *testing.T) {
	t.Parallel()

	client, server := net.Pipe()
	defer closeConn(server)
	defer closeConn(client)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	go func() {
		if _, err := server.Read(make([]byte, 512)); err != nil {
			t.Error(err)
		}

		cancel()
	}()

	if _, err := exchange(ctx, client, request{ID: "host:docker"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}
