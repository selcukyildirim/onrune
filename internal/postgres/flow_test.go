package postgres

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"onrune/internal/api"
	"onrune/internal/engine"
	"onrune/internal/integration"
)

// Exercises the public HTTP entry point with PostgreSQL and an isolated
// downstream REST fixture. No external or customer endpoint is contacted.
func TestExternalActionIsVerifiedAndResumable(t *testing.T) {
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
	var mu sync.Mutex
	var writeCount, readCount int
	var saved string
	dispatched, release := make(chan struct{}), make(chan struct{})
	var first sync.Once
	downstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/create":
			first.Do(func() {
				close(dispatched)
				select {
				case <-release:
				case <-r.Context().Done():
				}
			})
			writeCount++
			var body struct{ Name string }
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Name != "Synthetic Tenant" {
				http.Error(w, "invalid fixture", 400)
				return
			}
			saved = "fixture-oid"
			_ = json.NewEncoder(w).Encode(map[string]string{"oid": saved})
		case "/verify":
			readCount++
			// Read from the fixture's state, not from claimed_outputs.
			_ = json.NewEncoder(w).Encode(map[string]string{"oid": saved})
		default:
			http.NotFound(w, r)
		}
	}))
	defer downstream.Close()
	m, e := engine.Load(strings.NewReader(`{"version":1,"product":"Synthetic connector","fields":{"name":{"label":"Name","type":"string"}},"goals":{"ready":["oid"]},"outputs":{"oid":{"type":"string"}},"capabilities":[{"id":"resource.create","requires":["name"],"produces":["oid"],"approval":true}]}`))
	if e != nil {
		t.Fatal(e)
	}
	a := integration.Adapter{Origins: []string{downstream.URL}, LocalHTTP: true, Bindings: map[string]integration.Binding{"resource.create": {
		Execute: integration.Target{Protocol: "rest", URL: downstream.URL + "/create", Idempotent: true},
		Verify:  integration.Target{Protocol: "rest", URL: downstream.URL + "/verify"},
	}}}
	seed := make([]byte, 12)
	if _, e = rand.Read(seed); e != nil {
		t.Fatal(e)
	}
	who := api.Identity{Tenant: "rest-e2e-" + hex.EncodeToString(seed), User: "actor"}
	rt := engine.Runtime{Manifest: m, Policy: a, Executor: a, Verifier: a}
	serve := func(store *Store) *httptest.Server {
		return httptest.NewServer((&api.Server{Store: store, Ready: store.Ready, Tokens: map[string]api.Identity{"fixture": who}, Projects: map[string]api.Project{"example": {Runtime: rt, Tenant: who.Tenant, Revision: "test-v1"}}}).Handler())
	}
	type view struct {
		ID       string
		Version  int64
		Approval string
		Step     engine.Step
	}
	request := func(server *httptest.Server, method, path, key string, body any, want int) view {
		t.Helper()
		b, _ := json.Marshal(body)
		req, e := http.NewRequest(method, server.URL+path, bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Authorization", "Bearer fixture")
		req.Header.Set("Idempotency-Key", key)
		res, e := server.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s %s: got %d, want %d", method, path, res.StatusCode, want)
		}
		var v view
		if e = json.NewDecoder(res.Body).Decode(&v); e != nil {
			t.Fatal(e)
		}
		return v
	}
	http1 := serve(s)
	defer http1.Close()
	v := request(http1, "POST", "/v1/sessions", "create", map[string]string{"project": "example", "goal": "ready"}, 200)
	key := "/v1/sessions/" + v.ID
	v = request(http1, "POST", key+"/message", "message", map[string]any{"version": v.Version, "field": "name", "value": "Synthetic Tenant"}, 200)
	if v.Approval == "" {
		t.Fatal("approval view absent")
	}
	request(http1, "POST", key+"/advance", "advance", map[string]any{"version": v.Version}, 409)
	approval := map[string]any{"version": v.Version, "approval": v.Approval, "accept": true}
	peer, e := Open(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer peer.Pool.Close()
	http2 := serve(peer)
	defer http2.Close()
	contender := make(chan error, 1)
	go func() {
		defer close(release)
		select {
		case <-dispatched:
		case <-time.After(5 * time.Second):
			contender <- fmt.Errorf("initial write never reached the provider")
			return
		}
		body, err := json.Marshal(approval)
		if err != nil {
			contender <- err
			return
		}
		raceCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(raceCtx, "POST", http2.URL+key+"/approval", bytes.NewReader(body))
		if err != nil {
			contender <- err
			return
		}
		req.Header.Set("Authorization", "Bearer fixture")
		req.Header.Set("Idempotency-Key", "competing-approval")
		res, err := http2.Client().Do(req)
		if err != nil {
			contender <- err
			return
		}
		res.Body.Close()
		if res.StatusCode != 409 {
			contender <- fmt.Errorf("competing approval: got %d, want 409", res.StatusCode)
			return
		}
		contender <- nil
	}()
	v = request(http1, "POST", key+"/approval", "approval", approval, 200)
	if err := <-contender; err != nil {
		t.Fatal(err)
	}
	if v.Step.Kind != "complete" {
		t.Fatal(v)
	}
	http1.Close()
	v = request(http2, "POST", key+"/approval", "approval", approval, 200)
	if v.Step.Kind != "complete" {
		t.Fatal(v)
	}
	mu.Lock()
	defer mu.Unlock()
	if writeCount != 1 || readCount != 1 {
		t.Fatalf("write=%d read=%d", writeCount, readCount)
	}
}
