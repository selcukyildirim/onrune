package postgres

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"onrune/internal/api"
	"onrune/internal/engine"
	"onrune/internal/integration"
)

func TestRecoverLostWriteAcrossServersWithoutReplayingIt(t *testing.T) {
	dsn := os.Getenv("ONRUNE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx := context.Background()
	db, e := Open(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Pool.Close()
	if e = db.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	var mu sync.Mutex
	var operation, fingerprint string
	var writes, lookups int
	expose, wrongProof := false, true
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/write":
			if r.Method != http.MethodPost {
				t.Error("write method mismatch")
			}
			writes++
			operation = r.Header.Get("Onrune-Operation-ID")
			fingerprint = r.Header.Get("Onrune-Invocation-Fingerprint")
			if operation == "" || fingerprint == "" {
				t.Error("missing durable reference")
			}
			// Persist in the fixture, then mimic a response lost after commit.
			c, _, e := w.(http.Hijacker).Hijack()
			if e != nil {
				t.Error(e)
				return
			}
			_ = c.Close()
		case "/read":
			lookups++
			if r.Method != http.MethodGet || r.URL.Query().Get("operation_id") != operation || r.Body == nil || r.ContentLength != 0 {
				t.Error("reconciliation not a matching read")
			}
			if !expose {
				http.NotFound(w, r)
				return
			}
			proof := fingerprint
			if wrongProof {
				proof = "wrong"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "committed", "operation_id": operation, "fingerprint": proof, "outputs": map[string]any{"ref": "external-record"}})
		default:
			t.Error("unexpected verification route")
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	m, e := engine.Load(strings.NewReader(`{"version":1,"product":"Recovery fixture","goals":{"ready":["ref"]},"outputs":{"ref":{"type":"string"}},"capabilities":[{"id":"create","produces":["ref"],"approval":true}]}`))
	if e != nil {
		t.Fatal(e)
	}
	target := integration.Target{Protocol: "rest", URL: provider.URL + "/read"}
	a := integration.Adapter{Origins: []string{provider.URL}, LocalHTTP: true, Bindings: map[string]integration.Binding{"create": {Execute: integration.Target{Protocol: "rest", URL: provider.URL + "/write"}, Verify: integration.Target{Protocol: "rest", URL: provider.URL + "/verify"}, Recover: &target}}}
	if e = a.Validate(); e != nil {
		t.Fatal(e)
	}
	seed := make([]byte, 12)
	_, _ = rand.Read(seed)
	tenant := "recovery-" + hex.EncodeToString(seed)
	owner := api.Identity{Tenant: tenant, User: "owner@example.test"}
	admin := api.Identity{Tenant: tenant, User: "operator", Admin: true}
	rt := engine.Runtime{Manifest: m, Policy: a, Executor: a, Verifier: a, Reconciler: a}
	makeServer := func(s *Store) *httptest.Server {
		return httptest.NewServer((&api.Server{Store: s, Projects: map[string]api.Project{"default": {Runtime: rt, Tenant: tenant, Revision: "fixed"}}, Tokens: map[string]api.Identity{"owner": owner, "admin": admin, "other": {Tenant: "other", User: "operator", Admin: true}}}).Handler())
	}
	call := func(s *httptest.Server, token, method, path, k string, body any, status int) map[string]any {
		t.Helper()
		data, _ := json.Marshal(body)
		req, e := http.NewRequest(method, s.URL+path, bytes.NewReader(data))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Idempotency-Key", k)
		res, e := s.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		var v map[string]any
		if e = json.NewDecoder(res.Body).Decode(&v); e != nil {
			t.Fatal(e)
		}
		if res.StatusCode != status {
			t.Fatalf("%s %s: %d != %d: %v", method, path, res.StatusCode, status, v)
		}
		return v
	}
	s := makeServer(db)
	defer s.Close()
	v := call(s, "owner", "POST", "/v1/sessions", "c", map[string]string{"project": "default", "goal": "ready"}, 200)
	id := v["id"].(string)
	v = call(s, "owner", "POST", "/v1/sessions/"+id+"/approval", "initial", map[string]any{"version": v["version"], "approval": v["approval"], "accept": true}, 200)
	if v["step"].(map[string]any)["kind"] != "review" {
		t.Fatal(v)
	}
	s.Close()
	peer, e := Open(ctx, dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer peer.Pool.Close()
	next := makeServer(peer)
	defer next.Close()
	review := "/v1/studio/sessions/" + id + "/reconciliation"
	path := review + "?actor=owner%40example.test"
	call(next, "owner", "GET", path, "", nil, 403)
	call(next, "other", "GET", path, "", nil, 404)
	v = call(next, "admin", "GET", path, "", nil, 200)
	if v["status"] != "awaiting_verification" {
		t.Fatal(v)
	}
	body := map[string]any{"actor": owner.User, "operation_id": v["operation_id"], "version": v["version"]}
	call(next, "admin", "POST", review, "rec", body, 409) // no receipt yet
	mu.Lock()
	expose = true
	mu.Unlock()
	call(next, "admin", "POST", review, "rec", body, 409) // mismatched fingerprint
	mu.Lock()
	wrongProof = false
	mu.Unlock()
	v = call(next, "admin", "POST", review, "rec", body, 200)
	if v["status"] != "reconciled" {
		t.Fatal(v)
	}
	call(next, "admin", "POST", review, "rec", body, 200) // repeated request, no provider read
	v = call(next, "owner", "GET", "/v1/sessions/"+id, "", nil, 200)
	if v["step"].(map[string]any)["kind"] != "complete" {
		t.Fatal(v)
	}
	state, e := peer.Get(ctx, owner, id)
	if e != nil || state.LastReconciliation == nil || state.LastReconciliation.Operator != admin.User || state.Pending || state.Failed || state.Session.Facts["ref"] != "external-record" {
		t.Fatal(state, e)
	}
	mu.Lock()
	defer mu.Unlock()
	if writes != 1 || lookups != 3 {
		t.Fatalf("writes=%d lookups=%d", writes, lookups)
	}
}
