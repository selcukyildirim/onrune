package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"onrune/internal/api"
	"onrune/internal/engine"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRetentionPreviewProtectsUncertainAndOtherTenantSessions(t *testing.T) {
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
	if e = s.RetentionReady(ctx); e != nil {
		t.Fatal(e)
	}
	m, e := engine.Load(strings.NewReader(`{"version":1,"product":"Fixture","fields":{},"goals":{"ready":["result"]},"outputs":{"result":{"type":"string"}},"capabilities":[{"id":"verify","requires":[],"produces":["result"],"approval":false}]}`))
	if e != nil {
		t.Fatal(e)
	}
	tenant := fmt.Sprintf("retention-%d", time.Now().UnixNano())
	person := api.Identity{Tenant: tenant, User: "fixture"}
	foreign := api.Identity{Tenant: tenant + "-foreign", User: person.User}
	many := api.Identity{Tenant: tenant + "-many", User: person.User}
	seed := func(id api.Identity, key string, complete, old bool, mutate func(*api.State)) {
		t.Helper()
		session := engine.NewSession("ready")
		if complete {
			if e = m.Record(session, "verify", true, map[string]any{"result": "private fixture value"}); e != nil {
				t.Fatal(e)
			}
		}
		v := &api.State{ID: key, Version: 1, Project: "default", Revision: "expected", Session: session}
		if mutate != nil {
			mutate(v)
		}
		if e = s.Create(ctx, id, v); e != nil {
			t.Fatal(e)
		}
		if old {
			_, e = s.Pool.Exec(ctx, `UPDATE onrune_sessions SET updated_at=now()-interval '100 days' WHERE tenant=$1 AND actor=$2 AND id=$3`, id.Tenant, id.User, key)
			if e != nil {
				t.Fatal(e)
			}
		}
	}
	seed(person, "case-complete", true, true, nil)
	seed(person, "case-fresh", true, false, nil)
	seed(person, "case-unfinished", false, true, nil)
	seed(person, "case-pending", true, true, func(v *api.State) { v.Pending = true })
	seed(person, "case-review", true, true, func(v *api.State) { v.Failed = true })
	seed(person, "case-paused", true, true, func(v *api.State) { v.Paused = true })
	seed(person, "case-uncertain", true, true, func(v *api.State) { v.Operation = &api.Operation{ID: "pending-effect"} })
	seed(person, "case-revision", true, true, func(v *api.State) { v.Revision = "unavailable" })
	seed(person, "case-wrong-type", true, true, func(v *api.State) { v.Session.Facts["result"] = 12 })
	seed(person, "case-no-producer", true, true, func(v *api.State) { v.Session.Done = map[string]bool{} })
	seed(person, "case-shifted-audit", true, true, nil)
	seed(person, "case-large", true, true, func(v *api.State) { v.Session.Facts["large"] = strings.Repeat("x", 263000) })
	seed(foreign, "case-complete", true, true, nil)
	_, e = s.Pool.Exec(ctx, `INSERT INTO onrune_transitions(tenant,actor,id,version,state) VALUES($1,$2,'case-shifted-audit',2,'pending')`, person.Tenant, person.User)
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < api.RetentionScanLimit+2; i++ {
		seed(many, fmt.Sprintf("row-%d", i), true, true, nil)
	}

	admin := person
	admin.Admin = true
	outside := foreign
	outside.Admin = true
	batch := many
	batch.Admin = true
	server := &api.Server{Store: s, Retention: s, Projects: map[string]api.Project{"default": {Revision: "expected", Runtime: engine.Runtime{Manifest: m}}},
		Tokens: map[string]api.Identity{"admin": admin, "user": person, "outside": outside, "batch": batch}}
	path := "/v1/studio/retention"
	call := func(method, url, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, url, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		server.Handler().ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d: %s", url, w.Code, want, w.Body.String())
		}
		return w
	}
	call("GET", path, "bad", 401)
	call("GET", path, "user", 403)
	call("GET", path+"?tenant="+foreign.Tenant, "admin", 400)
	call("GET", path+"?days=29", "admin", 400)
	call("GET", path+"?days=90&days=92", "admin", 400)
	call("POST", path, "admin", 405)
	type counts struct {
		Scanned, Candidates, Protected int
		Truncated                      bool
	}
	check := func(token string, want counts) {
		t.Helper()
		w := call(http.MethodGet, path, token, 200)
		body := w.Body.String()
		if strings.Contains(body, "case-") || strings.Contains(body, "private fixture value") || strings.Contains(body, person.User) {
			t.Fatal("session details leaked")
		}
		var got counts
		if e = json.Unmarshal(w.Body.Bytes(), &got); e != nil || got != want {
			t.Fatalf("preview: got %+v want %+v: %v", got, want, e)
		}
	}
	check("admin", counts{11, 1, 10, false})
	check("outside", counts{1, 1, 0, false})
	check("batch", counts{100, 100, 0, true})
	check("admin", counts{11, 1, 10, false})
	server.Retention = nil
	call("GET", path, "admin", 404)
}
