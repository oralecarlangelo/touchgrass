package mcp

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/oralecarlangelo/touchgrass/internal/model"
)

func TestProfileRouting(t *testing.T) {
	home, err := os.MkdirTemp("/tmp", "tg-") //nolint:usetesting // Darwin socket paths cannot fit the long test temp prefix.
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(home) }()

	t.Setenv("HOME", home)

	for _, args := range [][]string{{profileFlag, ""}, {profileFlag, "../other"}, {profileFlag, "UP"}, {profileFlag, "one", profileFlag, "two"}, {profileFlag, "one", listFlag}, {checkFlag, "extra"}, {profileFlag, "missing", checkFlag}, {pairFlag}} {
		if Execute(t.Context(), args) == nil {
			t.Fatalf("accepted %q", args)
		}
	}

	if err = Execute(t.Context(), []string{profileFlag, "one-dev", initFlag}); err != nil {
		t.Fatal(err)
	}

	base := filepath.Join(home, ".config", "touchgrass", "profiles")
	if err = os.Symlink(filepath.Join(base, "one-dev"), filepath.Join(base, "two")); err != nil {
		t.Fatal(err)
	}

	if Execute(t.Context(), []string{profileFlag, "two", initFlag}) == nil {
		t.Fatal("accepted profile symlink")
	}

	if err = Execute(t.Context(), []string{listFlag}); err != nil {
		t.Fatal(err)
	}
}

func TestProfileIsolation(t *testing.T) {
	home, err := os.MkdirTemp("/tmp", "tg-") //nolint:usetesting // Darwin limits Unix socket paths to 103 bytes.
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(home) }()

	t.Setenv("HOME", home)
	a := testInstance(t, home, "east")
	b := testInstance(t, home, "west")

	ctx := t.Context()
	for _, instance := range []*fixture{a, b} {
		if err = instance.p.activate(ctx, instance.installation, instance.grant.ID, instance.token); err != nil {
			t.Fatal(err)
		}

		if err = instance.p.load(); err != nil {
			t.Fatal(err)
		}
	}

	var group sync.WaitGroup
	for _, instance := range []*fixture{a, b} {
		group.Go(func() {
			out, callErr := instance.p.call(ctx, "search_logs", nil)

			var got string
			if callErr != nil || json.Unmarshal(out, &got) != nil || got != instance.p.name {
				t.Error("mixed profile logs", callErr)
			}
		})
	}

	group.Wait()

	if err = Execute(ctx, []string{profileFlag, "east", checkFlag}); err != nil {
		t.Fatal(err)
	}

	assertRePair(t, a)
	assertProfileFailures(t, a, b)
}

func assertProfileFailures(t *testing.T, a, b *fixture) {
	t.Helper()
	ctx := t.Context()

	var err error

	a.wrong.Store(true)

	count := a.auth.Load()
	if _, err = a.p.call(ctx, "search_logs", nil); !errors.Is(err, errInstance) || count != a.auth.Load() {
		t.Fatal("sent credentials to wrong server")
	}

	a.wrong.Store(false)
	a.disconnect.Store(true)

	if _, err = a.p.call(ctx, "search_logs", nil); !errors.Is(err, errTunnel) || count != a.auth.Load() {
		t.Fatal("retried on unverified connection")
	}

	a.disconnect.Store(false)
	a.wider.Store(true)

	reads := a.reads.Load()
	if _, err = a.p.call(ctx, "search_logs", nil); err == nil || reads != a.reads.Load() {
		t.Fatal("accepted changed scope")
	}

	a.wider.Store(false)

	if err = a.p.activate(ctx, a.installation, b.grant.ID, a.token); err == nil {
		t.Fatal("accepted wrong account")
	}

	if _, err = a.p.call(ctx, "search_logs", nil); err != nil {
		t.Fatal("failed replacement lost existing profile")
	}

	path := filepath.Join(a.p.dir, a.grant.ID, "grant")
	if err = os.WriteFile(path, []byte(b.token), 0o600); err != nil {
		t.Fatal(err)
	}

	count = a.auth.Load()
	if _, err = a.p.call(ctx, "search_logs", nil); err == nil || count != a.auth.Load() {
		t.Fatal("sent swapped credential")
	}

	if _, err = b.p.call(ctx, "list_services", nil); err != nil {
		t.Fatal(err)
	}
}

type fixture struct {
	p                        profile
	installation, token      string
	grant                    model.DeveloperIdentity
	wrong, disconnect, wider atomic.Bool
	auth, reads              atomic.Int32
}

func testInstance(t *testing.T, home, name string) *fixture {
	t.Helper()

	f := &fixture{p: profile{name: name, dir: filepath.Join(home, ".config", "touchgrass", "profiles", name)}, installation: fmt.Sprintf("%x", rand.Text()[:16]), token: "tgd_" + rand.Text() + rand.Text(), grant: model.DeveloperIdentity{ID: rand.Text(), Environment: "test", Services: []string{"shared"}, Expires: time.Now().Unix() + 600, Logs: true}}
	if err := f.p.prepare(true); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(f.p.dir, socketName)

	var config net.ListenConfig

	ln, err := config.Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}

	if err = os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}

	server := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(f.reply)}

	t.Cleanup(func() { _ = server.Close() })

	go func() { _ = server.Serve(ln) }()

	return f
}

func (f *fixture) reply(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "" {
		f.auth.Add(1)
	}

	var out any

	switch r.URL.Path {
	case "/installation":
		id := f.installation
		if f.wrong.Load() {
			id = "wrong"
		}

		if f.disconnect.Load() {
			w.Header().Set("Connection", "close")
		}

		out = map[string]string{"installation": id}
	case "/tools/identity":
		g := f.grant
		g.Metadata = f.wider.Load()
		out = g
	case "/tools/list_services":
		out = []map[string]string{{"id": "shared"}}
	default:
		f.reads.Add(1)
		out = f.p.name
	}

	_ = json.NewEncoder(w).Encode(out)
}

func assertRePair(t *testing.T, f *fixture) {
	t.Helper()
	ctx := t.Context()

	f.wider.Store(true)

	if err := f.p.activate(ctx, f.installation, f.grant.ID, f.token); err != nil {
		t.Fatal(err)
	}

	if err := f.p.load(); err != nil || !f.p.pin.Identity.Metadata {
		t.Fatal("explicit re-pairing did not persist scope")
	}

	f.wider.Store(false)
	old := filepath.Join(f.p.dir, f.grant.ID)

	f.grant.ID = rand.Text()
	if err := os.Mkdir(filepath.Join(f.p.dir, f.grant.ID), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := f.p.activate(ctx, f.installation, f.grant.ID, f.token); err != nil {
		t.Fatal("could not retry interrupted pairing", err)
	}

	if _, err := os.Lstat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("retired credential left behind")
	}

	if err := f.p.load(); err != nil {
		t.Fatal(err)
	}
}
