package api

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"onrune/internal/assist"
)

type Assistance struct {
	Tenant   string
	Provider assist.Provider
	mu       sync.Mutex
	times    []time.Time
	running  int
}

func (a *Assistance) enabled(id Identity) bool {
	return a != nil && a.Tenant != "" && a.Tenant == id.Tenant && a.Provider != nil
}
func (a *Assistance) acquire(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	cutoff := now.Add(-time.Minute)
	i := 0
	for i < len(a.times) && !a.times[i].After(cutoff) {
		i++
	}
	a.times = a.times[i:]
	if len(a.times) >= 30 || a.running >= 8 {
		return false
	}
	a.times = append(a.times, now)
	a.running++
	return true
}
func (a *Assistance) release() { a.mu.Lock(); defer a.mu.Unlock(); a.running-- }

func (s *Server) suggest(w http.ResponseWriter, r *http.Request, id Identity) {
	a := s.Assistance
	if !a.enabled(id) {
		fail(w, 404, "field assistance is not enabled")
		return
	}
	var q struct {
		Version int64  `json:"version"`
		Field   string `json:"field"`
		Text    string `json:"text"`
		Consent bool   `json:"consent"`
	}
	if !request(w, r, &q) {
		return
	}
	if !q.Consent || strings.TrimSpace(q.Text) == "" || len(q.Text) > assist.InputLimit {
		fail(w, 400, "explicit model consent and a short answer are required")
		return
	}
	v := s.get(w, r, id)
	if v == nil {
		return
	}
	p, err := s.historicalProject(r.Context(), id, v.Project, v.Revision)
	if err != nil || v.Version != q.Version || v.Pending || v.Paused || v.Failed {
		fail(w, 409, "session is no longer accepting this suggestion")
		return
	}
	// Only a manifest ASK can use the model. Never expose a planner action,
	// existing facts, tenant metadata, system tokens, or prior messages.
	step, e := p.Runtime.Manifest.Next(v.Session)
	if e != nil || step.Kind != "ask" || step.Field != q.Field || step.Component == nil || !step.Component.Assist {
		fail(w, 422, "field does not support assistance")
		return
	}
	if !a.acquire(time.Now()) {
		w.Header().Set("Retry-After", "10")
		fail(w, 429, "field assistance is busy")
		return
	}
	defer a.release()
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	value, e := a.Provider.Suggest(ctx, *step.Component, q.Text)
	if e != nil {
		fail(w, 502, "model suggestion unavailable; enter the answer manually")
		return
	}
	current := s.get(w, r, id)
	if current == nil {
		return
	}
	if current.Version != v.Version || current.Revision != v.Revision {
		fail(w, 409, "session is no longer accepting this suggestion")
		return
	}
	if value != nil && !step.Component.Accepts(value) {
		fail(w, 422, "suggestion did not match the field; enter the answer manually")
		return
	}
	// Read-only: the proposal is client-visible, not a fact. The normal
	// version-checked message endpoint is required to accept it explicitly.
	status := "candidate"
	if value == nil {
		status = "no_suggestion"
	}
	reply(w, 200, map[string]any{"status": status, "field": step.Field, "version": v.Version, "value": value})
}
