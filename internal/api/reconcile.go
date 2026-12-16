package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

const recoveryGrace = time.Minute

type reconciliationView struct {
	ID        string `json:"id"`
	Version   int64  `json:"version"`
	Status    string `json:"status"`
	Action    string `json:"action,omitempty"`
	Operation string `json:"operation_id,omitempty"`
}

func (s *Server) recoveryTarget(w http.ResponseWriter, r *http.Request, admin Identity, actor string) (Identity, *State, Project) {
	if !admin.Admin {
		fail(w, 403, "studio requires admin access")
		return Identity{}, nil, Project{}
	}
	if len(actor) == 0 || len(actor) > 128 || actor != strings.TrimSpace(actor) {
		fail(w, 400, "session actor required")
		return Identity{}, nil, Project{}
	}
	who := Identity{Tenant: admin.Tenant, User: actor}
	v := s.get(w, r, who)
	if v == nil {
		return Identity{}, nil, Project{}
	}
	p, err := s.historicalProject(r.Context(), who, v.Project, v.Revision)
	if err != nil {
		fail(w, 409, "project revision unavailable")
		return Identity{}, nil, Project{}
	}
	return who, v, p
}
func reconciliationStatus(v *State, p Project, now time.Time) reconciliationView {
	x := reconciliationView{ID: v.ID, Version: v.Version, Status: "not_pending"}
	if !v.Pending && !v.Failed {
		return x
	}
	x.Status = "not_recoverable"
	if v.Operation == nil || p.Runtime.Reconciler == nil || p.Simulation {
		return x
	}
	x.Action = v.Operation.Action
	x.Operation = v.Operation.ID
	if v.Pending && now.Before(v.Operation.StartedAt.Add(recoveryGrace)) {
		x.Status = "executing"
		return x
	}
	x.Status = "awaiting_verification"
	return x
}
func (s *Server) reconciliationStatus(w http.ResponseWriter, r *http.Request, admin Identity) {
	_, v, p := s.recoveryTarget(w, r, admin, r.URL.Query().Get("actor"))
	if v == nil {
		return
	}
	reply(w, 200, reconciliationStatus(v, p, time.Now()))
}
func (s *Server) reconcile(w http.ResponseWriter, r *http.Request, admin Identity) {
	if !admin.Admin {
		fail(w, 403, "studio requires admin access")
		return
	}
	var q struct {
		Actor       string `json:"actor"`
		Version     int64  `json:"version"`
		OperationID string `json:"operation_id"`
	}
	if !request(w, r, &q) {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if !safeID.MatchString(key) {
		fail(w, 400, "idempotency key required")
		return
	}
	who, v, p := s.recoveryTarget(w, r, admin, q.Actor)
	if v == nil {
		return
	}
	now := time.Now().UTC()
	hash := digest([]any{admin.User, q})
	if last := v.LastReconciliation; last != nil && last.Operator == admin.User && last.Key == key {
		if last.RequestHash != hash {
			fail(w, 409, "key already used")
			return
		}
		reply(w, 200, reconciliationView{ID: v.ID, Version: v.Version, Status: "reconciled", Operation: last.OperationID})
		return
	}
	state := reconciliationStatus(v, p, now)
	if state.Status != "awaiting_verification" || v.Version != q.Version || q.OperationID != state.Operation {
		fail(w, 409, "stale operation or reconciliation unavailable")
		return
	}
	// Run only a read-only verifier. Optimistic concurrency prevents a second
	// update if an original finalizer or another operator commits first.
	act := v.Operation
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if e := p.Runtime.Recover(ctx, v.Session, act.ID, act.Bound); e != nil {
		fail(w, 409, "prior operation is not confirmed; no write retried")
		return
	}
	old := v.Version
	v.Version++
	v.LastReconciliation = &Reconciliation{OperationID: act.ID, Operator: admin.User, Key: key, RequestHash: hash, At: now}
	v.Operation = nil
	v.Failed = false
	v.Pending = false
	if e := s.Store.Save(r.Context(), who, v, old); e != nil {
		if errors.Is(e, ErrConflict) {
			fail(w, 409, "session changed during reconciliation")
		} else {
			fail(w, 503, "state unavailable")
		}
		return
	}
	reply(w, 200, reconciliationView{ID: v.ID, Version: v.Version, Status: "reconciled", Operation: act.ID})
}
