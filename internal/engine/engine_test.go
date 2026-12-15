package engine

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func fixture(t *testing.T) Manifest {
	t.Helper()
	f, e := os.Open("../../examples/crm.json")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	m, e := Load(f)
	if e != nil {
		t.Fatal(e)
	}
	return m
}
func TestDynamicGoal(t *testing.T) {
	m := fixture(t)
	s := NewSession("sales_ready")
	step, e := m.Next(s)
	if e != nil || step.Field != "company" {
		t.Fatal(step, e)
	}
	if e = m.Answer(s, "team_size", float64(3)); e == nil {
		t.Fatal("unexpected field accepted")
	}
	if e = m.Answer(s, "company", "Acme"); e != nil {
		t.Fatal(e)
	}
	if e = m.Record(s, "workspace.create", false, map[string]any{"workspace_id": "w1"}); e != nil {
		t.Fatal(e)
	}
	if e = m.Answer(s, "team_size", float64(3)); e != nil {
		t.Fatal(e)
	}
	if e = m.Record(s, "pipeline.create", false, map[string]any{"pipeline_id": "p1"}); e == nil {
		t.Fatal("approval bypass")
	}
	if e = m.Record(s, "pipeline.create", true, map[string]any{}); e == nil {
		t.Fatal("unverified output")
	}
	if e = m.Record(s, "pipeline.create", true, map[string]any{"pipeline_id": "p1"}); e != nil {
		t.Fatal(e)
	}
	step, e = m.Next(s)
	if e != nil || step.Kind != "complete" {
		t.Fatal(step, e)
	}
}
func TestShortGoal(t *testing.T) {
	m := fixture(t)
	s := NewSession("workspace_ready")
	if e := m.Answer(s, "company", "Acme"); e != nil {
		t.Fatal(e)
	}
	if e := m.Record(s, "workspace.create", false, map[string]any{"workspace_id": "w1"}); e != nil {
		t.Fatal(e)
	}
	step, e := m.Next(s)
	if e != nil || step.Kind != "complete" {
		t.Fatal(step, e)
	}
}
func TestCycle(t *testing.T) {
	m := fixture(t)
	m.Capabilities[0].Requires = []string{"pipeline_id"}
	_, e := m.Next(NewSession("sales_ready"))
	if e == nil {
		t.Fatal("cycle undetected")
	}
}

func TestVersionedYAMLAndCycle(t *testing.T) {
	m, err := Load(strings.NewReader("version: 1\nproduct: Sample\ngoals: {ready: [output]}\noutputs: {output: {type: boolean}}\ncapabilities: [{id: prepare, produces: [output]}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	s := NewSession("ready")
	if err := m.Record(s, "prepare", false, map[string]any{"output": "bad"}); err == nil || len(s.Facts) != 0 {
		t.Fatal("invalid output committed")
	}
	m.Capabilities[0].Requires = []string{"output"}
	if m.Validate() == nil {
		t.Fatal("cycle accepted at load")
	}
}
func TestRuntimeGates(t *testing.T) {
	m := fixture(t)
	s := NewSession("workspace_ready")
	_ = m.Answer(s, "company", "Example")
	d := Demo{m}
	r := Runtime{Manifest: m, Executor: d, Verifier: d}
	if !errors.Is(r.Run(context.Background(), s, "one", Approval{}), ErrDenied) {
		t.Fatal("default allow")
	}
	r.Policy = Allowlist{"workspace.create": true}
	r.Verifier = badVerifier{}
	if err := r.Run(context.Background(), s, "one", Approval{}); err == nil || s.Done["workspace.create"] {
		t.Fatal("unverified action committed")
	}
	r.Verifier = d
	if err := r.Run(context.Background(), s, "one", Approval{}); err != nil {
		t.Fatal(err)
	}
}

type badVerifier struct{}

func (badVerifier) Verify(context.Context, Invocation, map[string]any) (map[string]any, error) {
	return nil, errors.New("not found")
}
