package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"onrune/internal/engine"
	"onrune/internal/integration"
	"onrune/internal/telemetry"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type Project struct {
	Tenant     string
	Runtime    engine.Runtime
	Simulation bool
	Revision   string
}
type Server struct {
	Assistance       *Assistance
	Ready            func(context.Context) error
	Store            Store
	Releases         *Releases
	Retention        RetentionStore
	retentionWorkers atomic.Int32
	Metrics          *telemetry.Metrics
	Projects         map[string]Project
	Tokens           map[string]Identity // Demo credentials only.
	Access           *AccessTokens
	streams          atomic.Int32
}
type view struct {
	ID         string      `json:"id"`
	Version    int64       `json:"version"`
	Revision   string      `json:"revision"`
	Goals      []string    `json:"goals"`
	Project    string      `json:"project"`
	Goal       string      `json:"goal"`
	Step       engine.Step `json:"step"`
	Simulation bool        `json:"simulation"`
	Approval   string      `json:"approval,omitempty"`
	UI         []Component `json:"ui"`
}
type command struct {
	Version  int64  `json:"version"`
	Field    string `json:"field"`
	Value    any    `json:"value"`
	Approval string `json:"approval"`
	Accept   *bool  `json:"accept"`
	Goal     string `json:"goal"`
}
type Component struct {
	Assist  bool           `json:"assist,omitempty"`
	Summary map[string]any `json:"summary,omitempty"`
	Type    string         `json:"type"`
	Label   string         `json:"label,omitempty"`
	Field   string         `json:"field,omitempty"`
	Options []string       `json:"options,omitempty"`
}

var safeID = regexp.MustCompile("^[A-Za-z0-9_-]{1,96}$")

func (s *Server) Handler() http.Handler {
	r := http.NewServeMux()
	r.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { reply(w, 200, map[string]string{"status": "ok"}) })
	r.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if s.Ready != nil && s.Ready(ctx) != nil {
			fail(w, 503, "state unavailable")
			return
		}
		reply(w, 200, map[string]string{"status": "ready"})
	})
	r.HandleFunc("GET /v1/studio/retention", s.secure(s.retentionReport))
	r.HandleFunc("GET /v1/projects", s.secure(s.projects))
	r.HandleFunc("GET /v1/studio/releases/{project}", s.secure(s.releases))
	r.HandleFunc("POST /v1/studio/releases/{project}", s.secure(s.releases))
	r.HandleFunc("POST /v1/studio/validate", s.secure(s.validateDraft))
	r.HandleFunc("POST /v1/studio/openapi", s.secure(s.importDraft))
	r.HandleFunc("GET /v1/studio/sessions/{id}/reconciliation", s.secure(s.reconciliationStatus))
	r.HandleFunc("POST /v1/studio/sessions/{id}/reconciliation", s.secure(s.reconcile))
	r.HandleFunc("POST /v1/sessions", s.secure(s.create))
	r.HandleFunc("GET /v1/sessions/{id}", s.secure(s.status))
	r.HandleFunc("GET /v1/sessions/{id}/events", s.secure(s.events))
	r.HandleFunc("POST /v1/sessions/{id}/suggest", s.secure(s.suggest))
	for _, op := range []string{"message", "advance", "approval", "goal", "resume", "pause"} {
		r.HandleFunc("POST /v1/sessions/{id}/"+op, s.secure(func(w http.ResponseWriter, r *http.Request, id Identity) { s.change(w, r, id, op) }))
	}
	return r
}
func (s *Server) secure(f func(http.ResponseWriter, *http.Request, Identity)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		headers := r.Header.Values("Authorization")
		if len(headers) != 1 {
			fail(w, 401, "unauthorized")
			return
		}
		token, ok := strings.CutPrefix(headers[0], "Bearer ")
		if !ok || token == "" || len(token) > maxBearerSize {
			fail(w, 401, "unauthorized")
			return
		}
		var who Identity
		var expiry time.Time
		if s.Access != nil {
			who, expiry = s.Access.verify(token)
		} else if len(token) <= 512 {
			a := sha256.Sum256([]byte(token))
			for k, v := range s.Tokens {
				b := sha256.Sum256([]byte(k))
				if subtle.ConstantTimeCompare(a[:], b[:]) == 1 {
					who = v
				}
			}
		}
		if who.Tenant == "" || who.User == "" || (!expiry.IsZero() && !time.Now().Before(expiry)) {
			fail(w, 401, "unauthorized")
			return
		}
		if !expiry.IsZero() && r.Pattern == "GET /v1/sessions/{id}/events" {
			ctx, cancel := context.WithDeadline(r.Context(), expiry)
			defer cancel()
			r = r.WithContext(ctx)
		}
		f(w, r, who)
	}
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}
func request(w http.ResponseWriter, r *http.Request, out any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	d.UseNumber()
	d.DisallowUnknownFields()
	if e := d.Decode(out); e != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, "invalid JSON request")
		return false
	}
	return true
}
func digest(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (s *Server) projects(w http.ResponseWriter, r *http.Request, id Identity) {
	type info struct {
		Product    string   `json:"product"`
		Goals      []string `json:"goals"`
		Simulation bool     `json:"simulation"`
		Revision   string   `json:"revision"`
		CanRelease bool     `json:"can_release,omitempty"`
	}
	a := map[string]info{}
	for k := range s.Projects {
		p, _, err := s.activeProject(r.Context(), id, k)
		if errors.Is(err, ErrMissing) {
			continue
		}
		if err != nil {
			fail(w, 503, "release state unavailable")
			return
		}
		a[k] = info{Product: p.Runtime.Manifest.Product, Goals: p.Runtime.Manifest.GoalNames(), Simulation: p.Simulation, Revision: p.Revision, CanRelease: id.Admin && s.releaseEnabled(k, id)}
	}
	reply(w, 200, a)
}
func (s *Server) create(w http.ResponseWriter, r *http.Request, id Identity) {
	var q struct {
		Project  string `json:"project"`
		Goal     string `json:"goal"`
		Revision string `json:"revision,omitempty"`
	}
	if !request(w, r, &q) {
		return
	}
	k := r.Header.Get("Idempotency-Key")
	if !safeID.MatchString(k) {
		fail(w, 400, "idempotency key required")
		return
	}
	sid := digest([]string{id.Tenant, id.User, k})
	existing, err := s.Store.Get(r.Context(), id, sid)
	if err == nil {
		if existing.Seen["_create"] != digest(q) {
			fail(w, 409, "creation key already used")
			return
		}
		s.write(w, r, id, existing)
		return
	}
	if !errors.Is(err, ErrMissing) {
		fail(w, 503, "state unavailable")
		return
	}
	p, _, err := s.activeProject(r.Context(), id, q.Project)
	if errors.Is(err, ErrMissing) {
		fail(w, 400, "unknown project or goal")
		return
	}
	if err != nil {
		fail(w, 503, "release state unavailable")
		return
	}
	if (q.Revision != "" || s.releaseEnabled(q.Project, id)) && q.Revision != p.Revision {
		fail(w, 409, "project release changed; reload projects")
		return
	}
	if len(p.Runtime.Manifest.Goals[q.Goal]) == 0 {
		fail(w, 400, "unknown project or goal")
		return
	}
	v := &State{ID: sid, Project: q.Project, Revision: p.Revision, Version: 1, Session: engine.NewSession(q.Goal), Seen: map[string]string{"_create": digest(q)}}
	e := s.Store.Create(r.Context(), id, v)
	if errors.Is(e, ErrConflict) {
		v, e = s.Store.Get(r.Context(), id, sid)
		if e == nil && v.Seen["_create"] != digest(q) {
			fail(w, 409, "creation key already used")
			return
		}
	}
	if e != nil {
		fail(w, 503, "state unavailable")
		return
	}
	s.write(w, r, id, v)
}
func (s *Server) get(w http.ResponseWriter, r *http.Request, id Identity) *State {
	v, e := s.Store.Get(r.Context(), id, r.PathValue("id"))
	if errors.Is(e, ErrMissing) {
		fail(w, 404, "session not found")
		return nil
	}
	if e != nil {
		fail(w, 503, "state unavailable")
		return nil
	}
	if p := s.Projects[v.Project]; p.Tenant != "" && p.Tenant != id.Tenant {
		fail(w, 404, "session not found")
		return nil
	}
	return v
}
func (s *Server) status(w http.ResponseWriter, r *http.Request, id Identity) {
	if v := s.get(w, r, id); v != nil {
		s.write(w, r, id, v)
	}
}
func runID(v *State) string { return v.ID + "-" + strconv.FormatInt(v.Version, 10) }
func (s *Server) snapshot(ctx context.Context, v *State, id Identity) (view, error) {
	p, err := s.historicalProject(ctx, id, v.Project, v.Revision)
	if err != nil {
		return view{}, err
	}
	x := view{ID: v.ID, Version: v.Version, Revision: p.Revision, Goals: p.Runtime.Manifest.GoalNames(), Project: v.Project, Goal: v.Session.Goal, Simulation: p.Simulation}
	var e error
	var args map[string]any
	switch {
	case v.Pending:
		x.Step.Kind = "pending"
	case v.Failed:
		x.Step.Kind = "review"
	case v.Paused:
		x.Step.Kind = "paused"
	default:
		x.Step, e = p.Runtime.Next(v.Session)
	}
	if x.Step.Kind == "execute" {
		a, requires, err := p.Runtime.Prepare(ctx, v.Session, runID(v))
		if err != nil {
			x.Step.Kind = "denied"
		} else if requires {
			x.Approval = engine.Fingerprint(a)
			args = a.Args
		}
	}
	x.UI = components(x)
	if x.Step.Kind == "ask" && x.Step.Component != nil && x.Step.Component.Assist && s.Assistance.enabled(id) && len(x.UI) > 0 {
		x.UI[0].Assist = true
	}
	if x.Approval != "" && len(x.UI) > 0 {
		x.UI[0].Summary = args
	}
	return x, e
}
func components(x view) []Component {
	switch x.Step.Kind {
	case "ask":
		f := x.Step.Component
		if f != nil {
			return []Component{{Type: f.Type, Label: f.Label, Field: x.Step.Field, Options: f.Options}}
		}
	case "execute":
		if x.Approval != "" {
			return []Component{{Type: "approval", Label: x.Step.Action}}
		}
		return []Component{{Type: "action", Label: x.Step.Action}}
	case "complete":
		return []Component{{Type: "preview", Label: "Goal complete"}}
	case "review", "denied":
		return []Component{{Type: "error", Label: "Action blocked or outcome unverified. Contact your operator."}}
	case "paused":
		return []Component{{Type: "resume", Label: "Onboarding paused."}}
	case "pending":
		return []Component{{Type: "progress", Label: "Saving or verifying the action."}}
	}
	return []Component{}
}
func (s *Server) write(w http.ResponseWriter, r *http.Request, id Identity, v *State) {
	x, e := s.snapshot(r.Context(), v, id)
	if e != nil {
		fail(w, 409, "project configuration changed or plan unavailable")
		return
	}
	reply(w, 200, x)
}
func (s *Server) change(w http.ResponseWriter, r *http.Request, id Identity, op string) {
	var q command
	if !request(w, r, &q) {
		return
	}
	k := r.Header.Get("Idempotency-Key")
	if !safeID.MatchString(k) || k == "_create" {
		fail(w, 400, "idempotency key required")
		return
	}
	v := s.get(w, r, id)
	if v == nil {
		return
	}
	hash := digest([]any{op, q})
	if saved, ok := v.Seen[k]; ok {
		if saved != hash {
			fail(w, 409, "key already used")
			return
		}
		s.write(w, r, id, v)
		return
	}
	if v.Version != q.Version || v.Pending || v.Failed {
		fail(w, 409, "stale session or action pending review")
		return
	}
	if len(v.Seen) >= 512 {
		fail(w, 409, "session command limit reached")
		return
	}
	if v.Paused && op != "resume" {
		fail(w, 409, "session paused")
		return
	}
	p, err := s.historicalProject(r.Context(), id, v.Project, v.Revision)
	if err != nil {
		if errors.Is(err, ErrMissing) {
			fail(w, 409, "project revision unavailable")
		} else {
			fail(w, 503, "project state unavailable")
		}
		return
	}
	old := v.Version
	inv := runID(v)
	switch op {
	case "pause":
		v.Paused = true
	case "resume":
		if !v.Paused {
			fail(w, 409, "session is not paused")
			return
		}
		v.Paused = false
	case "message":
		if e := p.Runtime.Manifest.Answer(v.Session, q.Field, q.Value); e != nil {
			fail(w, 422, "answer does not match required field")
			return
		}
	case "goal":
		if len(p.Runtime.Manifest.Goals[q.Goal]) == 0 {
			fail(w, 422, "unknown goal")
			return
		}
		v.Session.Goal = q.Goal
	default:
		a, required, e := p.Runtime.Prepare(r.Context(), v.Session, inv)
		if e != nil {
			fail(w, 403, "action denied")
			return
		}
		bound := engine.Fingerprint(a)
		if required && (op != "approval" || q.Approval != bound || q.Accept == nil) {
			fail(w, 409, "approval does not match current action")
			return
		}
		if !required && op != "advance" {
			fail(w, 409, "unexpected approval")
			return
		}
		if !required || *q.Accept {
			v.Pending = true
			v.Operation = &Operation{ID: inv, Action: a.Action, Bound: bound, StartedAt: time.Now().UTC()}
		} else {
			v.Paused = true
		}
	}
	v.Version++
	v.Seen[k] = hash
	if e := s.Store.Save(r.Context(), id, v, old); e != nil {
		if errors.Is(e, ErrConflict) {
			fail(w, 409, "version conflict")
		} else {
			fail(w, 503, "state unavailable")
		}
		return
	}
	if v.Pending {
		s.Metrics.Action(telemetry.Attempted)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 25*time.Second)
		e := p.Runtime.Run(ctx, v.Session, inv, engine.Approval{Bound: q.Approval})
		cancel()
		v.Pending = false
		v.Failed = e != nil
		if !v.Failed {
			v.Operation = nil
		}
		v.Version++
		finalize, stop := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
		defer stop()
		if e := s.Store.Save(finalize, id, v, old+1); e != nil {
			s.Metrics.Action(telemetry.Review)
			fail(w, 503, "outcome pending operator review")
			return
		}
		if v.Failed {
			s.Metrics.Action(telemetry.Review)
		} else {
			s.Metrics.Action(telemetry.Verified)
		}
	}
	s.write(w, r, id, v)
}
func (s *Server) events(w http.ResponseWriter, r *http.Request, id Identity) {
	if s.streams.Add(1) > 128 {
		s.streams.Add(-1)
		fail(w, 429, "too many streams")
		return
	}
	defer s.streams.Add(-1)
	v := s.get(w, r, id)
	if v == nil {
		return
	}
	_, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, "stream unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	last := int64(0)
	emit := func(v *State) bool {
		if r.Context().Err() != nil {
			return false
		}
		x, e := s.snapshot(r.Context(), v, id)
		if e != nil {
			return false
		}
		b, e := json.Marshal(x)
		if e != nil {
			return false
		}
		deadline := time.Now().Add(5 * time.Second)
		if cutoff, ok := r.Context().Deadline(); ok && cutoff.Before(deadline) {
			deadline = cutoff
		}
		controller := http.NewResponseController(w)
		_ = controller.SetWriteDeadline(deadline)
		_, e = fmt.Fprintf(w, "id: %d\nevent: session\ndata: %s\n\n", v.Version, b)
		if e != nil {
			return false
		}
		if controller.Flush() != nil {
			return false
		}
		// Leave time for net/http to finish the response at token expiry.
		_ = controller.SetWriteDeadline(time.Time{})
		last = v.Version
		return true
	}
	if !emit(v) {
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	until := time.NewTimer(55 * time.Second)
	defer until.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-until.C:
			return
		case <-ticker.C:
			v, e := s.Store.Get(r.Context(), id, v.ID)
			if e != nil {
				return
			}
			if v.Version != last && !emit(v) {
				return
			}
		}
	}
}

func (s *Server) validateDraft(w http.ResponseWriter, r *http.Request, id Identity) {
	if !id.Admin {
		fail(w, 403, "studio requires admin access")
		return
	}
	var req struct{ Manifest string }
	if !request(w, r, &req) {
		return
	}
	m, e := engine.Load(strings.NewReader(req.Manifest))
	if e != nil {
		fail(w, 422, e.Error())
		return
	}
	reply(w, 200, map[string]any{"product": m.Product, "goals": m.GoalNames(), "manifest": m})
}
func (s *Server) importDraft(w http.ResponseWriter, r *http.Request, id Identity) {
	if !id.Admin {
		fail(w, 403, "studio requires admin access")
		return
	}
	var req struct{ Document string }
	if !request(w, r, &req) {
		return
	}
	c, e := integration.Import(strings.NewReader(req.Document))
	if e != nil {
		fail(w, 422, e.Error())
		return
	}
	reply(w, 200, map[string]any{"candidates": c})
}
