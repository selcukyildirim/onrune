package postgres

import (
	"bytes"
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

func TestStudioReleaseLifecycleAcrossServers(t *testing.T) {
	dsn := os.Getenv("ONRUNE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx := context.Background()
	a, e := Open(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Pool.Close()
	if e = a.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	if e = a.ReleasesReady(ctx); e != nil {
		t.Fatal(e)
	}
	b, e := Open(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Pool.Close()
	tenant := fmt.Sprintf("studio-%d", time.Now().UnixNano())
	mk := func(label string) string {
		return fmt.Sprintf(`{"version":1,"product":%q,"fields":{"answer":{"label":%q,"type":"string"}},"goals":{"ready":["result"]},"outputs":{"result":{"type":"string"}},"capabilities":[{"id":"verify","requires":["answer"],"produces":["result"],"approval":true}]}`, label, label)
	}
	base, err := engine.Load(strings.NewReader(mk("Old field")))
	if err != nil {
		t.Fatal(err)
	}
	baseline := strings.Repeat("f", 64)
	serve := func(st *Store, configuredRevision string, simulation bool) *httptest.Server {
		d := engine.Demo{Manifest: base}
		return httptest.NewServer((&api.Server{Store: st, Releases: &api.Releases{Tenant: tenant, Store: st},
			Projects: map[string]api.Project{"sample": {Simulation: simulation, Revision: configuredRevision, Runtime: engine.Runtime{Manifest: base, Policy: engine.Allowlist{"verify": true}, Executor: d, Verifier: d}}},
			Tokens:   map[string]api.Identity{"admin": {Tenant: tenant, User: "operator", Admin: true}, "member": {Tenant: tenant, User: "member"}, "foreign": {Tenant: tenant + "-foreign", User: "operator", Admin: true}},
		}).Handler())
	}
	s1, s2 := serve(a, baseline, true), serve(b, baseline, true)
	defer s1.Close()
	defer s2.Close()
	release := "/v1/studio/releases/sample"
	raw := func(s *httptest.Server, actor, method, path, key string, body any) (int, map[string]any, error) {
		j, e := json.Marshal(body)
		if e != nil {
			return 0, nil, e
		}
		r, e := http.NewRequest(method, s.URL+path, bytes.NewReader(j))
		if e != nil {
			return 0, nil, e
		}
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("Idempotency-Key", key)
		res, e := s.Client().Do(r)
		if e != nil {
			return 0, nil, e
		}
		defer res.Body.Close()
		var v map[string]any
		e = json.NewDecoder(res.Body).Decode(&v)
		return res.StatusCode, v, e
	}
	call := func(s *httptest.Server, actor, method, path, key string, body any, want int) map[string]any {
		t.Helper()
		status, v, e := raw(s, actor, method, path, key, body)
		if e != nil || status != want {
			t.Fatalf("%s %s: got %d want %d, %v %v", method, path, status, want, v, e)
		}
		return v
	}
	create := func(s *httptest.Server, key, rev string, want int) map[string]any {
		return call(s, "member", "POST", "/v1/sessions", key, map[string]any{"project": "sample", "goal": "ready", "revision": rev}, want)
	}
	label := func(v map[string]any) string { return v["ui"].([]any)[0].(map[string]any)["label"].(string) }
	old := create(s1, "old", baseline, 200)
	if label(old) != "Old field" {
		t.Fatal(old)
	}
	live := serve(b, baseline, false)
	defer live.Close()
	call(live, "admin", "GET", release, "", nil, 404)
	call(s1, "member", "POST", release, "", map[string]any{}, 403)
	call(s1, "foreign", "GET", release, "", nil, 404)
	call(s1, "admin", "POST", release, "", map[string]any{"operation": "publish", "manifest": "not a manifest", "generation": 0}, 422)
	results := make(chan int, 2)
	for i, s := range []*httptest.Server{s1, s2} {
		go func(i int, s *httptest.Server) {
			code, _, e := raw(s, "admin", "POST", release, "", map[string]any{"operation": "publish", "manifest": mk(fmt.Sprintf("New field %d", i)), "generation": 0})
			if e != nil {
				results <- 0
				return
			}
			results <- code
		}(i, s)
	}
	x, y := <-results, <-results
	if !(x == 200 && y == 409 || x == 409 && y == 200) {
		t.Fatalf("concurrent publishers: %d %d", x, y)
	}
	first := call(s2, "admin", "GET", release, "", nil, 200)
	rev := first["revision"].(string)
	if rev == baseline || first["generation"] != float64(1) || len(first["history"].([]any)) != 1 {
		t.Fatal(first)
	}
	call(s2, "member", "POST", "/v1/sessions", "stale", map[string]any{"project": "sample", "goal": "ready", "revision": baseline}, 409)
	replay := create(s2, "old", baseline, 200)
	if replay["id"] != old["id"] || label(replay) != "Old field" {
		t.Fatal(replay)
	}
	current := create(s2, "new", rev, 200)
	activeLabel := label(current)
	if !strings.HasPrefix(activeLabel, "New field") {
		t.Fatal(current)
	}
	call(s2, "admin", "POST", release, "", map[string]any{"operation": "rollback", "revision": strings.Repeat("e", 64), "generation": 1}, 404)
	roll := call(s2, "admin", "POST", release, "", map[string]any{"operation": "rollback", "revision": baseline, "generation": 1}, 200)
	if roll["generation"] != float64(2) {
		t.Fatal(roll)
	}
	call(s1, "admin", "POST", release, "", map[string]any{"operation": "publish", "manifest": mk("Stale publisher"), "generation": 0}, 409)
	s1.Close()
	third, e := Open(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer third.Pool.Close()
	s3 := serve(third, strings.Repeat("d", 64), true)
	defer s3.Close()
	after := create(s3, "after", baseline, 200)
	if label(after) != "Old field" {
		t.Fatal(after)
	}
	path := "/v1/sessions/" + current["id"].(string)
	resumed := call(s3, "member", "GET", path, "", nil, 200)
	if label(resumed) != activeLabel || resumed["revision"] != rev {
		t.Fatal(resumed)
	}
	call(s3, "foreign", "GET", path, "", nil, 404)
	step := call(s3, "member", "POST", path+"/message", "answer", map[string]any{"version": resumed["version"], "field": "answer", "value": "fixture"}, 200)
	if step["approval"] == nil {
		t.Fatal(step)
	}
	complete := call(s3, "member", "POST", path+"/approval", "approve", map[string]any{"version": step["version"], "accept": true, "approval": step["approval"]}, 200)
	if complete["step"].(map[string]any)["kind"] != "complete" {
		t.Fatal(complete)
	}
	audit := call(s3, "admin", "GET", release, "", nil, 200)["history"].([]any)
	if len(audit) != 2 || audit[0].(map[string]any)["operation"] != "rollback" || audit[1].(map[string]any)["actor"] != "operator" {
		t.Fatal(audit)
	}
}
