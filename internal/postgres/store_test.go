package postgres

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"onrune/internal/api"
	"onrune/internal/engine"
	"os"
	"testing"
)

func TestPostgresCASAndResume(t *testing.T) {
	dsn := os.Getenv("ONRUNE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx := context.Background()
	s, e := Open(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Pool.Close()
	if e = s.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	if e = s.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	if e = s.Ready(ctx); e != nil {
		t.Fatal(e)
	}
	key := make([]byte, 16)
	_, _ = rand.Read(key)
	id := api.Identity{Tenant: "t", User: "u"}
	v := &api.State{ID: hex.EncodeToString(key), Version: 1, Session: engine.NewSession("goal")}
	if e = s.Create(ctx, id, v); e != nil {
		t.Fatal(e)
	}
	v.Version++
	v.Pending = true
	if e = s.Save(ctx, id, v, 1); e != nil {
		t.Fatal(e)
	}
	if e = s.Save(ctx, id, v, 1); !errors.Is(e, api.ErrConflict) {
		t.Fatal(e)
	}
	peer, e := Open(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer peer.Pool.Close()
	got, e := peer.Get(ctx, id, v.ID)
	if e != nil || !got.Pending || got.Version != 2 {
		t.Fatal(got, e)
	}
	if _, e = peer.Get(ctx, api.Identity{Tenant: "t", User: "other"}, v.ID); !errors.Is(e, api.ErrMissing) {
		t.Fatal(e)
	}
	var count int
	if e = peer.Pool.QueryRow(ctx, "SELECT count(*) FROM onrune_transitions WHERE tenant=$1 AND actor=$2 AND id=$3", id.Tenant, id.User, v.ID).Scan(&count); e != nil || count != 2 {
		t.Fatal(count, e)
	}
}
