package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"onrune/internal/engine"
	"strings"
	"testing"
)

func TestRESTWritesAndVerifies(t *testing.T) {
	n := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/write":
			n++
			if r.Header.Get("Idempotency-Key") != "example" {
				t.Error("missing key")
			}
		case "/verify":
			if n != 1 {
				t.Error("read before write")
			}
		default:
			t.Error("unexpected path")
		}
		_, _ = w.Write([]byte(`{"created":true}`))
	}))
	defer s.Close()
	b := Binding{Execute: Target{Protocol: "rest", URL: s.URL + "/write", Idempotent: true}, Verify: Target{Protocol: "rest", URL: s.URL + "/verify"}}
	a := Adapter{Origins: []string{s.URL}, LocalHTTP: true, Bindings: map[string]Binding{"make": b}}
	i := engine.Invocation{Action: "make", ID: "example", Args: map[string]any{"title": "sample"}}
	ctx := context.Background()
	out, e := a.Execute(ctx, i)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.Verify(ctx, i, out); e != nil {
		t.Fatal(e)
	}
	if _, e = a.Verify(ctx, i, map[string]any{"created": false}); e == nil {
		t.Fatal("wrong receipt verified")
	}
	i.Action = "other"
	if _, e = a.Execute(ctx, i); e == nil || n != 1 {
		t.Fatal("allowlist bypass")
	}
}
func TestMCPAllowlistedTool(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Method string
			Params struct{ Name string }
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		switch q.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "s1")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18"}}`))
		case "notifications/initialized":
			w.WriteHeader(202)
		case "tools/call":
			if r.Header.Get("Mcp-Session-Id") != "s1" || q.Params.Name != "approved" {
				t.Error("MCP binding mismatch")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{\"structuredContent\":{\"ok\":true}}}\n\n"))
		default:
			t.Error("unexpected method")
		}
	}))
	defer s.Close()
	x := Target{Protocol: "mcp", URL: s.URL, Tool: "approved"}
	a := Adapter{Origins: []string{s.URL}, LocalHTTP: true, Bindings: map[string]Binding{"make": {Execute: x, Verify: x}}}
	i := engine.Invocation{Action: "make", ID: "example", Args: map[string]any{}}
	out, e := a.Execute(context.Background(), i)
	if e != nil || out["ok"] != true {
		t.Fatal(out, e)
	}
}
func TestImportDoesNotFollowRefs(t *testing.T) {
	raw := "openapi: 3.1.0\npaths:\n  /b:\n    post: {operationId: beta}\n  /a:\n    get: {operationId: alpha}\n  /ref:\n    get: {'$ref': 'https://invalid.example/remote'}\n"
	c, e := Import(strings.NewReader(raw))
	if e != nil || len(c) != 2 || c[0].ID != "alpha" {
		t.Fatal(c, e)
	}
}
