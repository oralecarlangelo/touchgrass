package store

import (
	"slices"
	"testing"
	"time"
)

func TestDeveloperLifecycle(t *testing.T) {
	t.Parallel()
	s := NewDeveloperStore(openTestDB(t))
	ctx := t.Context()

	g := Grant{ID: "first", Subject: "alice", Services: []string{"widget"}, Expires: time.Now().Unix() + 600}
	if err := s.Save(ctx, g, "hash1"); err != nil {
		t.Fatal(err)
	}

	got, err := s.Lookup(ctx, "hash1")
	if err != nil || !slices.Equal(got.Services, g.Services) {
		t.Fatal("missing grant")
	}

	g.Previous = g.ID

	g.ID = "second"
	if err = s.Save(ctx, g, "hash2"); err != nil {
		t.Fatal(err)
	}

	if _, err = s.Lookup(ctx, "hash1"); err == nil {
		t.Fatal("rotated credential active")
	}

	if err = s.Revoke(ctx, g.ID); err != nil {
		t.Fatal(err)
	}

	if _, err = s.Lookup(ctx, "hash2"); err == nil {
		t.Fatal("revoked credential active")
	}

	g.Previous = ""
	g.ID = "expired"

	g.Expires = time.Now().Unix()
	if err = s.Save(ctx, g, "hash3"); err != nil {
		t.Fatal(err)
	}

	if _, err = s.Lookup(ctx, "hash3"); err == nil {
		t.Fatal("accepted expired grant")
	}
}

func TestRetireServiceGrant(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	s := NewDeveloperStore(db)
	ctx := t.Context()

	g := Grant{ID: "fixture", Services: []string{testServiceAPI}, Expires: time.Now().Unix() + 60}
	if err := s.Save(ctx, g, "fixture-key"); err != nil {
		t.Fatal(err)
	}

	if err := NewServiceStore(db).Delete(ctx, testServiceAPI); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Lookup(ctx, "fixture-key"); err == nil {
		t.Fatal("deleted service retained its grant")
	}
}
