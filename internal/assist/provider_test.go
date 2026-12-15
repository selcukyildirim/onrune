package assist

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"onrune/internal/engine"
)

func TestCompatibleProviderSendsOnlyScopedInput(t *testing.T) {
	calls := 0
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1/chat/completions" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer server-only-test-value" {
			t.Error("request contract")
		}
		if strings.Contains(string(b), "server-only-test-value") || strings.Contains(string(b), `"tools"`) {
			t.Error("request leaked auth or offered tools")
		}
		var req struct {
			Messages []struct{ Role, Content string }
		}
		if e := json.Unmarshal(b, &req); e != nil || len(req.Messages) != 2 {
			t.Error("missing isolation envelope")
			return
		}
		var input map[string]any
		if e := json.Unmarshal([]byte(req.Messages[1].Content), &input); e != nil || len(input) != 4 || input["user_text"] != "Use CSV" {
			t.Error("unexpected provider input")
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"{\"value\":\"CSV\"}"}}]}`))
	}))
	defer h.Close()
	c := Compatible{Endpoint: h.URL + "/v1/chat/completions", Model: "fixture", Token: "server-only-test-value", AllowLoopbackHTTP: true}
	f := engine.Field{Label: "Source", Type: "select", Options: []string{"CSV", "Events"}, Assist: true}
	v, e := c.Suggest(context.Background(), f, "Use CSV")
	if e != nil || v != "CSV" || calls != 1 {
		t.Fatal(v, e, calls)
	}
	f.Assist = false
	if _, e = c.Suggest(context.Background(), f, "Use CSV"); e == nil || calls != 1 {
		t.Fatal("non-opt-in field was sent")
	}
}
func TestRejectsUnknownDuplicateAndNonJSONOutput(t *testing.T) {
	for _, s := range []string{`{"value":"CSV","action":"write"}`, `{"value":"CSV","value":"Events"}`, `{"other":null}`, `{"value":true} {}`, "not JSON"} {
		if _, e := parseValue(s); e == nil {
			t.Errorf("accepted %q", s)
		}
	}
	v, e := parseValue(`{"value":null}`)
	if e != nil || v != nil {
		t.Fatal(v, e)
	}
}
func TestRedirectDoesNotSendCredentials(t *testing.T) {
	followed := false
	dest := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { followed = true }))
	defer dest.Close()
	base := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest.URL, http.StatusTemporaryRedirect)
	}))
	defer base.Close()
	c := Compatible{Endpoint: base.URL + "/v1/chat/completions", Model: "fixture", Token: "test", AllowLoopbackHTTP: true}
	if _, e := c.Suggest(context.Background(), engine.Field{Label: "Example", Type: "string", Assist: true}, "Example"); e == nil || followed {
		t.Fatal("redirect followed", e)
	}
}
