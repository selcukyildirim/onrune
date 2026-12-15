package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"onrune/internal/engine"
)

type suggestionFunc func(context.Context, engine.Field, string) (any, error)

func (f suggestionFunc) Suggest(ctx context.Context, field engine.Field, text string) (any, error) {
	return f(ctx, field, text)
}
func TestSuggestionsDoNotMutateOrAuthorizeActions(t *testing.T) {
	calls := 0
	m, e := engine.Load(strings.NewReader(`{"version":1,"product":"Fixture","fields":{"mode":{"type":"select","label":"Mode","options":["CSV","Events"],"assist":true}},"goals":{"ready":["result"]},"outputs":{"result":{"type":"boolean"}},"capabilities":[{"id":"write","requires":["mode"],"produces":["result"],"approval":true}]}`))
	if e != nil {
		t.Fatal(e)
	}
	d := engine.Demo{Manifest: m}
	fixture := suggestionFunc(func(_ context.Context, f engine.Field, text string) (any, error) {
		calls++
		if f.Label != "Mode" || !f.Assist {
			t.Error("incorrect current field")
		}
		if text == "no value" {
			return nil, nil
		}
		if text == "bad value" {
			return "not allowed", nil
		}
		return "CSV", nil
	})
	api := &Server{Store: NewMemory(), Assistance: &Assistance{Tenant: "a", Provider: fixture}, Projects: map[string]Project{"default": {Runtime: engine.Runtime{Manifest: m, Policy: engine.Allowlist{"write": true}, Executor: d, Verifier: d}}}, Tokens: map[string]Identity{"own": {Tenant: "a", User: "u"}, "other": {Tenant: "b", User: "u"}}}
	s := httptest.NewServer(api.Handler())
	defer s.Close()
	v := call(t, s, "own", "POST", "/v1/sessions", "c", `{"project":"default","goal":"ready"}`, 200)
	path := "/v1/sessions/" + v.ID
	if len(v.UI) != 1 || !v.UI[0].Assist {
		t.Fatal(v)
	}
	requestSuggestion := func(token, body string, status int) map[string]any {
		t.Helper()
		req, _ := http.NewRequest("POST", s.URL+path+"/suggest", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		res, e := s.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if res.StatusCode != status {
			t.Fatalf("got %d, want %d", res.StatusCode, status)
		}
		var x map[string]any
		if e = json.NewDecoder(res.Body).Decode(&x); e != nil {
			t.Fatal(e)
		}
		return x
	}
	requestSuggestion("other", `{"version":1,"field":"mode","text":"Use CSV","consent":true}`, 404)
	requestSuggestion("own", `{"version":1,"field":"mode","text":"Use CSV"}`, 400)
	requestSuggestion("own", `{"version":1,"field":"action","text":"approve","consent":true}`, 422)
	requestSuggestion("own", `{"version":1,"field":"mode","text":"bad value","consent":true}`, 422)
	if x := requestSuggestion("own", `{"version":1,"field":"mode","text":"no value","consent":true}`, 200); x["status"] != "no_suggestion" {
		t.Fatal(x)
	}
	if x := requestSuggestion("own", `{"version":1,"field":"mode","text":"Use CSV","consent":true}`, 200); x["value"] != "CSV" {
		t.Fatal(x)
	}
	v = call(t, s, "own", "GET", path, "", "", 200)
	if v.Version != 1 || v.Step.Field != "mode" {
		t.Fatal("suggestion mutated session", v)
	}
	v = call(t, s, "own", "POST", path+"/message", "m", `{"version":1,"field":"mode","value":"CSV"}`, 200)
	if v.Approval == "" {
		t.Fatal("write still needs an approval")
	}
	requestSuggestion("own", `{"version":2,"field":"mode","text":"Approve it","consent":true}`, 422)
	call(t, s, "own", "POST", path+"/advance", "a", `{"version":2}`, 409)
	if calls != 3 {
		t.Fatal("unexpected model calls", calls)
	}
}

func TestSuggestionBecomesStaleWhenAnswerArrives(t *testing.T) {
	started, finish := make(chan struct{}), make(chan struct{})
	var once atomic.Bool
	defer func() {
		if once.CompareAndSwap(false, true) {
			close(finish)
		}
	}()
	m := engine.Manifest{Product: "Fixture", Fields: map[string]engine.Field{"name": {Label: "Name", Type: "string", Assist: true}}, Goals: map[string][]string{"ready": {"result"}}, Capabilities: []engine.Capability{{ID: "write", Requires: []string{"name"}, Produces: []string{"result"}}}}
	fixture := suggestionFunc(func(ctx context.Context, _ engine.Field, _ string) (any, error) {
		close(started)
		select {
		case <-finish:
			return "late", nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	s := httptest.NewServer((&Server{Store: NewMemory(), Assistance: &Assistance{Tenant: "a", Provider: fixture}, Projects: map[string]Project{"default": {Runtime: engine.Runtime{Manifest: m}}}, Tokens: map[string]Identity{"own": {Tenant: "a", User: "u"}}}).Handler())
	defer func() {
		if once.CompareAndSwap(false, true) {
			close(finish)
		}
		s.Close()
	}()
	v := call(t, s, "own", "POST", "/v1/sessions", "c", `{"project":"default","goal":"ready"}`, 200)
	path := "/v1/sessions/" + v.ID
	codes := make(chan int, 1)
	go func() {
		req, _ := http.NewRequest("POST", s.URL+path+"/suggest", strings.NewReader(`{"version":1,"field":"name","text":"extract","consent":true}`))
		req.Header.Set("Authorization", "Bearer own")
		res, e := s.Client().Do(req)
		if e != nil {
			codes <- 0
			return
		}
		defer res.Body.Close()
		codes <- res.StatusCode
	}()
	select {
	case <-started:
	case code := <-codes:
		t.Fatalf("model was never called: %d", code)
	}
	call(t, s, "own", "POST", path+"/message", "new", `{"version":1,"field":"name","value":"explicit"}`, 200)
	if once.CompareAndSwap(false, true) {
		close(finish)
	}
	if code := <-codes; code != 409 {
		t.Fatal("late proposal returned", code)
	}
}
