package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"onrune/internal/engine"
	"onrune/internal/telemetry"
	"os"
	"strings"
	"sync/atomic"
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

func TestStudioRequiresAdmin(t *testing.T) {
	s := demoServer(t)
	defer s.Close()
	call(t, s, "own", "POST", "/v1/studio/validate", "", `{"manifest":"{}"}`, 403)
}

type lostReply struct{ n atomic.Int32 }

func (l *lostReply) Execute(_ context.Context, _ engine.Invocation) (map[string]any, error) {
	l.n.Add(1)
	return nil, errors.New("synthetic lost reply")
}
func (l *lostReply) Verify(_ context.Context, _ engine.Invocation, _ map[string]any) (map[string]any, error) {
	return nil, errors.New("verification cannot proceed")
}
func TestUnknownOutcomeNeverRetried(t *testing.T) {
	m := engine.Manifest{Product: "Synthetic", Goals: map[string][]string{"ready": {"result"}},
		Capabilities: []engine.Capability{{ID: "write", Produces: []string{"result"}, Approval: true}}}
	adapter := &lostReply{}
	metricsToken := strings.Repeat("a", 64)
	metrics := telemetry.New(metricsToken)
	rt := engine.Runtime{Manifest: m, Policy: engine.Allowlist{"write": true}, Executor: adapter, Verifier: adapter}
	s := httptest.NewServer((&Server{Metrics: metrics, Store: NewMemory(), Projects: map[string]Project{"default": {Runtime: rt}}, Tokens: map[string]Identity{"own": {"a", "u", false}}}).Handler())
	defer s.Close()
	v := call(t, s, "own", "POST", "/v1/sessions", "new", `{"project":"default","goal":"ready"}`, 200)
	path := "/v1/sessions/" + v.ID + "/approval"
	body := fmt.Sprintf(`{"version":1,"approval":%q,"accept":true}`, v.Approval)
	v = call(t, s, "own", "POST", path, "try", body, 200)
	if v.Step.Kind != "review" {
		t.Fatal(v)
	}
	v = call(t, s, "own", "POST", path, "try", body, 200)
	if v.Step.Kind != "review" || adapter.n.Load() != 1 {
		t.Fatal(v, adapter.n.Load())
	}
	call(t, s, "own", "POST", path, "another", body, 409)
	req := httptest.NewRequest("GET", "/metrics", nil)
	req.Header.Set("Authorization", "Bearer "+metricsToken)
	out := httptest.NewRecorder()
	metrics.ServeHTTP(out, req)
	samples, err := io.ReadAll(out.Result().Body)
	if err != nil || out.Code != 200 {
		t.Fatal("could not read metrics")
	}
	for _, sample := range []string{`onrune_action_results_total{result="attempted"} 1`, `onrune_action_results_total{result="needs_review"} 1`, `onrune_action_results_total{result="verified"} 0`} {
		if !strings.Contains(string(samples), sample) {
			t.Fatalf("missing %s", sample)
		}
	}
}

func TestReadinessSeparatesLiveProcessFromStore(t *testing.T) {
	s := httptest.NewServer((&Server{Ready: func(context.Context) error { return errors.New("internal database diagnostic") }}).Handler())
	defer s.Close()
	call(t, s, "", "GET", "/healthz", "", "", 200)
	res, e := s.Client().Get(s.URL + "/readyz")
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	var b map[string]string
	if e = json.NewDecoder(res.Body).Decode(&b); e != nil || res.StatusCode != 503 || b["error"] != "state unavailable" {
		t.Fatalf("readiness leaked or accepted unhealthy state: %d %v %v", res.StatusCode, b, e)
	}
}
