package api

import (
	"context"
	"onrune/internal/engine"
	"testing"
	"time"
)

type noLookup struct{}

func (noLookup) Reconcile(context.Context, engine.Invocation) (map[string]any, error) {
	panic("status must not call provider")
}
func TestRecoveryInspectionGraceAndLegacyState(t *testing.T) {
	now := time.Now()
	p := Project{Runtime: engine.Runtime{Reconciler: noLookup{}}}
	v := &State{Pending: true, Version: 2}
	if got := reconciliationStatus(v, p, now).Status; got != "not_recoverable" {
		t.Fatal(got)
	}
	v.Operation = &Operation{ID: "fixture", StartedAt: now}
	if got := reconciliationStatus(v, p, now.Add(59*time.Second)).Status; got != "executing" {
		t.Fatal(got)
	}
	if got := reconciliationStatus(v, p, now.Add(time.Minute)).Status; got != "awaiting_verification" {
		t.Fatal(got)
	}
}
