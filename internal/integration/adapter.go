package integration

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"onrune/internal/engine"
	"regexp"
	"strings"
	"time"
)

type Target struct {
	Protocol   string `json:"protocol"`
	URL        string `json:"url"`
	Tool       string `json:"tool,omitempty"`
	AuthEnv    string `json:"auth_env,omitempty"`
	Idempotent bool   `json:"idempotent,omitempty"`
}
type Binding struct {
	Execute Target  `json:"execute"`
	Verify  Target  `json:"verify"`
	Recover *Target `json:"recover,omitempty"`
}
type Adapter struct {
	Bindings  map[string]Binding
	Origins   []string
	Lookup    func(string) string
	LocalHTTP bool
}

var envPattern = regexp.MustCompile("^[A-Z][A-Z0-9_]{0,95}$")

func (a Adapter) Allow(_ context.Context, i engine.Invocation) bool {
	b, ok := a.Bindings[i.Action]
	return ok && a.validate(b.Execute) == nil && a.validate(b.Verify) == nil
}
func (a Adapter) validate(t Target) error {
	u, e := url.Parse(t.URL)
	if e != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return errors.New("invalid integration URL")
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if !a.LocalHTTP || u.Scheme != "http" || ip == nil || !ip.IsLoopback() {
			return errors.New("HTTPS required")
		}
	}
	ok := false
	for _, o := range a.Origins {
		if o == u.Scheme+"://"+u.Host {
			ok = true
		}
	}
	if !ok {
		return errors.New("target is not allowlisted")
	}
	if t.Protocol != "rest" && t.Protocol != "mcp" {
		return errors.New("unsupported protocol")
	}
	if t.Protocol == "mcp" && (t.Tool == "" || len(t.Tool) > 128) {
		return errors.New("MCP tool required")
	}
	if t.AuthEnv != "" && (!envPattern.MatchString(t.AuthEnv) || a.Lookup == nil || a.Lookup(t.AuthEnv) == "") {
		return errors.New("integration auth missing")
	}
	return nil
}
func (a Adapter) Validate() error {
	if len(a.Bindings) == 0 {
		return errors.New("no bindings")
	}
	for _, b := range a.Bindings {
		if e := a.validate(b.Execute); e != nil {
			return e
		}
		if e := a.validate(b.Verify); e != nil {
			return e
		}
		if b.Recover != nil {
			if b.Execute.Protocol != "rest" || b.Recover.Protocol != "rest" || b.Recover.Tool != "" || b.Recover.Idempotent {
				return errors.New("reconciliation requires a read-only REST target and REST execution")
			}
			if e := a.validate(*b.Recover); e != nil {
				return e
			}
		}
	}
	return nil
}
func (a Adapter) Execute(ctx context.Context, i engine.Invocation) (map[string]any, error) {
	if !a.Allow(ctx, i) {
		return nil, engine.ErrDenied
	}
	return a.call(ctx, a.Bindings[i.Action].Execute, i.ID, engine.Fingerprint(i), i.Args)
}
func (a Adapter) Verify(ctx context.Context, i engine.Invocation, wrote map[string]any) (map[string]any, error) {
	if !a.Allow(ctx, i) {
		return nil, engine.ErrDenied
	}
	actual, e := a.call(ctx, a.Bindings[i.Action].Verify, i.ID+"-verify", "", map[string]any{"args": i.Args, "claimed_outputs": wrote})
	if e != nil {
		return nil, e
	}
	u, _ := json.Marshal(wrote)
	v, _ := json.Marshal(actual)
	if !bytes.Equal(u, v) {
		return nil, errors.New("read-back differs from write receipt")
	}
	return actual, nil
}
func (a Adapter) call(ctx context.Context, t Target, id, proof string, args map[string]any) (map[string]any, error) {
	if e := a.validate(t); e != nil {
		return nil, e
	}
	c := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	rp := func(body any, sid, ver string) ([]byte, http.Header, error) {
		b, e := json.Marshal(body)
		if e != nil {
			return nil, nil, e
		}
		r, e := http.NewRequestWithContext(ctx, "POST", t.URL, bytes.NewReader(b))
		if e != nil {
			return nil, nil, e
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.GetBody = nil
		if t.Protocol == "rest" && proof != "" {
			r.Header.Set("Onrune-Operation-ID", id)
			r.Header.Set("Onrune-Invocation-Fingerprint", proof)
		}
		if t.Protocol == "rest" && t.Idempotent {
			r.Header.Set("Idempotency-Key", id)
		}
		if sid != "" {
			r.Header.Set("Mcp-Session-Id", sid)
		}
		if ver != "" {
			r.Header.Set("MCP-Protocol-Version", ver)
		}
		if t.AuthEnv != "" {
			r.Header.Set("Authorization", "Bearer "+a.Lookup(t.AuthEnv))
		}
		res, e := c.Do(r)
		if e != nil {
			return nil, nil, errors.New("integration response unavailable")
		}
		defer res.Body.Close()
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return nil, nil, fmt.Errorf("integration HTTP status %d", res.StatusCode)
		}
		rd := io.LimitReader(res.Body, 1<<20+1)
		mt, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
		if mt == "text/event-stream" {
			sc := bufio.NewScanner(rd)
			sc.Buffer(make([]byte, 4096), 1<<20)
			var current []string
			for sc.Scan() {
				line := sc.Text()
				if line == "" && len(current) > 0 {
					message := []byte(strings.Join(current, "\n"))
					current = nil
					var envelope struct{ ID any }
					if json.Unmarshal(message, &envelope) == nil && envelope.ID != nil {
						return message, res.Header, nil
					}
				}
				if strings.HasPrefix(line, "data:") {
					current = append(current, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
				}
			}
			return nil, nil, errors.New("missing MCP response")
		}
		raw, e := io.ReadAll(rd)
		if e != nil || len(raw) > 1<<20 {
			return nil, nil, errors.New("invalid integration response size")
		}
		return raw, res.Header, nil
	}
	if t.Protocol == "rest" {
		b, _, e := rp(args, "", "")
		if e != nil {
			return nil, e
		}
		return object(b)
	}
	const version = "2025-06-18"
	init, h, e := rp(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": version, "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "onrune", "version": "1"}}}, "", "")
	if e != nil {
		return nil, e
	}
	b, e := rpcResult(init, 1)
	if e != nil {
		return nil, e
	}
	var negotiated struct{ ProtocolVersion string }
	if json.Unmarshal(b, &negotiated) != nil || negotiated.ProtocolVersion != version {
		return nil, errors.New("unsupported MCP version")
	}
	sid := h.Get("Mcp-Session-Id")
	if len(sid) > 512 {
		return nil, errors.New("invalid MCP session")
	}
	_, _, e = rp(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}, sid, version)
	if e != nil {
		return nil, e
	}
	raw, _, e := rp(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": t.Tool, "arguments": args}}, sid, version)
	if e != nil {
		return nil, e
	}
	out, e := rpcResult(raw, 2)
	if e != nil {
		return nil, e
	}
	var item struct {
		StructuredContent json.RawMessage
		IsError           bool
	}
	if json.Unmarshal(out, &item) != nil || item.IsError || len(item.StructuredContent) == 0 {
		return nil, errors.New("unverified MCP output")
	}
	return object(item.StructuredContent)
}
func object(b []byte) (map[string]any, error) {
	var v map[string]any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if d.Decode(&v) != nil || v == nil || d.Decode(new(any)) != io.EOF {
		return nil, errors.New("integration must return one JSON object")
	}
	return v, nil
}
func rpcResult(b []byte, id int) (json.RawMessage, error) {
	var c struct {
		ID      int
		JSONRPC string
		Error   json.RawMessage
		Result  json.RawMessage
	}
	if json.Unmarshal(b, &c) != nil || c.ID != id || c.JSONRPC != "2.0" || len(c.Error) > 0 || len(c.Result) == 0 {
		return nil, errors.New("MCP request failed")
	}
	return c.Result, nil
}

// Reconcile reads a provider receipt for the exact prior invocation. Not found,
// pending, mismatched, malformed or unverified results cannot advance the goal.
func (a Adapter) Reconcile(ctx context.Context, i engine.Invocation) (map[string]any, error) {
	b, ok := a.Bindings[i.Action]
	if !ok || b.Recover == nil || b.Execute.Protocol != "rest" || b.Recover.Protocol != "rest" || b.Recover.Tool != "" || b.Recover.Idempotent {
		return nil, engine.ErrDenied
	}
	t := *b.Recover
	if e := a.validate(t); e != nil {
		return nil, e
	}
	u, e := url.Parse(t.URL)
	if e != nil {
		return nil, e
	}
	q := u.Query()
	q.Set("operation_id", i.ID)
	u.RawQuery = q.Encode()
	r, e := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if e != nil {
		return nil, e
	}
	r.Header.Set("Accept", "application/json")
	if t.AuthEnv != "" {
		r.Header.Set("Authorization", "Bearer "+a.Lookup(t.AuthEnv))
	}
	c := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := c.Do(r)
	if e != nil {
		return nil, errors.New("reconciliation result unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("prior operation is not confirmed")
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 1<<20+1))
	if e != nil || len(raw) > 1<<20 {
		return nil, errors.New("invalid reconciliation response size")
	}
	msg, e := object(raw)
	if e != nil {
		return nil, e
	}
	out, ok := msg["outputs"].(map[string]any)
	if !ok || msg["status"] != "committed" || msg["operation_id"] != i.ID || msg["fingerprint"] != engine.Fingerprint(i) {
		return nil, errors.New("prior operation is not confirmed")
	}
	return out, nil
}
