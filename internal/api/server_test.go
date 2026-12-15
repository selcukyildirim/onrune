package api

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"onrune/internal/engine"
	"os"
	"strings"
	"testing"
)

func demoServer(t *testing.T) *httptest.Server {
	f, e := os.Open("../../examples/crm.json")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	m, e := engine.Load(f)
	if e != nil {
		t.Fatal(e)
	}
	d := engine.Demo{Manifest: m}
	r := engine.Runtime{Manifest: m, Policy: engine.Allowlist{"workspace.create": true, "pipeline.create": true}, Executor: d, Verifier: d}
	return httptest.NewServer((&Server{Store: NewMemory(), Projects: map[string]Project{"default": {Runtime: r, Simulation: true}}, Tokens: map[string]Identity{"own": {"a", "u", false}, "other": {"a", "v", false}, "tenant": {"b", "u", false}}}).Handler())
}
func call(t *testing.T, s *httptest.Server, token, method, path, key, body string, want int) view {
	t.Helper()
	r, e := http.NewRequest(method, s.URL+path, bytes.NewBufferString(body))
	if e != nil {
		t.Fatal(e)
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Idempotency-Key", key)
	res, e := s.Client().Do(r)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	var v view
	if res.StatusCode != want {
		var b any
		_ = json.NewDecoder(res.Body).Decode(&b)
		t.Fatalf("%s %s: %d want %d: %v", method, path, res.StatusCode, want, b)
	}
	if want == 200 {
		if e = json.NewDecoder(res.Body).Decode(&v); e != nil {
			t.Fatal(e)
		}
	}
	return v
}
func TestSessionFlowAndIsolation(t *testing.T) {
	s := demoServer(t)
	defer s.Close()
	v := call(t, s, "own", "POST", "/v1/sessions", "c", `{"project":"default","goal":"sales_ready"}`, 200)
	path := "/v1/sessions/" + v.ID
	for _, other := range []string{"other", "tenant"} {
		call(t, s, other, "GET", path, "", "", 404)
	}
	call(t, s, "", "GET", path, "", "", 401)
	q := `{"version":1,"field":"company","value":"ACME"}`
	call(t, s, "own", "POST", path+"/message", "m", q, 200)
	call(t, s, "own", "POST", path+"/message", "m", q, 200)
	call(t, s, "own", "POST", path+"/message", "m", `{"version":1,"field":"company","value":"Other"}`, 409)
	v = call(t, s, "own", "POST", path+"/advance", "w", `{"version":2}`, 200)
	if v.Step.Field != "team_size" {
		t.Fatal(v)
	}
	v = call(t, s, "own", "POST", path+"/message", "t", `{"version":4,"field":"team_size","value":3}`, 200)
	if v.Approval == "" {
		t.Fatal("missing approval")
	}
	call(t, s, "own", "POST", path+"/advance", "bypass", `{"version":5}`, 409)
	call(t, s, "own", "POST", path+"/approval", "wrong", `{"version":5,"approval":"forged","accept":true}`, 409)
	v = call(t, s, "own", "POST", path+"/approval", "p", fmt.Sprintf(`{"version":5,"approval":%q,"accept":true}`, v.Approval), 200)
	if v.Step.Kind != "complete" {
		t.Fatal(v)
	}
	req, _ := http.NewRequest("GET", s.URL+path+"/events", nil)
	req.Header.Set("Authorization", "Bearer own")
	res, e := s.Client().Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(res.Body)
	for i := 0; i < 3; i++ {
		if !sc.Scan() {
			t.Fatal("missing SSE")
		}
	}
	if !strings.HasPrefix(sc.Text(), "data: ") || !strings.Contains(sc.Text(), "complete") {
		t.Fatal(sc.Text())
	}
}
