package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

var ErrDenied = errors.New("action denied")
var ErrApproval = errors.New("approval does not match action")

type Planner interface{ Next(*Session) (Step, error) }
type Invocation struct {
	ID     string
	Action string
	Args   map[string]any
}
type Policy interface {
	Allow(context.Context, Invocation) bool
}
type Executor interface {
	Execute(context.Context, Invocation) (map[string]any, error)
}
type Verifier interface {
	Verify(context.Context, Invocation, map[string]any) (map[string]any, error)
}

// Reconciler is read-only: it independently observes the exact prior
// invocation. It must never submit, retry, or repair the external write.
type Reconciler interface {
	Reconcile(context.Context, Invocation) (map[string]any, error)
}
type Approval struct{ Bound string }
type Runtime struct {
	Manifest   Manifest
	Planner    Planner
	Policy     Policy
	Executor   Executor
	Verifier   Verifier
	Reconciler Reconciler
}

func (r Runtime) Next(s *Session) (Step, error) {
	if r.Planner != nil {
		return r.Planner.Next(s)
	}
	return r.Manifest.Next(s)
}
func (r Runtime) Prepare(ctx context.Context, s *Session, id string) (Invocation, bool, error) {
	st, e := r.Manifest.Next(s)
	if e != nil || st.Kind != "execute" || id == "" {
		return Invocation{}, false, fmt.Errorf("no actionable step")
	}
	if r.Planner != nil {
		p, e := r.Planner.Next(s)
		if e != nil || p.Kind != "execute" || p.Action != st.Action {
			return Invocation{}, false, ErrDenied
		}
	}
	a := Invocation{ID: id, Action: st.Action, Args: map[string]any{}}
	for _, c := range r.Manifest.Capabilities {
		if c.ID == st.Action {
			for _, k := range c.Requires {
				a.Args[k] = s.Facts[k]
			}
		}
	}
	if r.Policy == nil || !r.Policy.Allow(ctx, a) {
		return Invocation{}, false, ErrDenied
	}
	return a, st.Approval, nil
}
func Fingerprint(a Invocation) string {
	b, e := json.Marshal(a)
	if e != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (r Runtime) Run(ctx context.Context, s *Session, id string, approval Approval) error {
	a, required, e := r.Prepare(ctx, s, id)
	if e != nil {
		return e
	}
	if required && (approval.Bound == "" || approval.Bound != Fingerprint(a)) {
		return ErrApproval
	}
	if r.Executor == nil || r.Verifier == nil {
		return ErrDenied
	}
	raw, e := r.Executor.Execute(ctx, a)
	if e != nil {
		return fmt.Errorf("execution outcome not verified: %w", e)
	}
	out, e := r.Verifier.Verify(ctx, a, raw)
	if e != nil {
		return fmt.Errorf("verification failed: %w", e)
	}
	return r.Manifest.Record(s, a.Action, required, out)
}

type Allowlist map[string]bool

func (a Allowlist) Allow(_ context.Context, i Invocation) bool { return a[i.Action] }

// Demo is a deterministic simulation, never a product adapter.
type Demo struct{ Manifest Manifest }

func (d Demo) Execute(_ context.Context, i Invocation) (map[string]any, error) {
	for _, c := range d.Manifest.Capabilities {
		if c.ID == i.Action {
			out := map[string]any{}
			for _, k := range c.Produces {
				f := d.Manifest.Outputs[k]
				switch f.Type {
				case "boolean":
					out[k] = true
				case "integer":
					out[k] = 1
				case "select":
					out[k] = f.Options[0]
				case "multi-select":
					out[k] = []any{f.Options[0]}
				default:
					out[k] = "demo-" + i.ID + "-" + k
				}
			}
			return out, nil
		}
	}
	return nil, ErrDenied
}
func (d Demo) Verify(ctx context.Context, i Invocation, provided map[string]any) (map[string]any, error) {
	expected, e := d.Execute(ctx, i)
	if e != nil {
		return nil, e
	}
	a, _ := json.Marshal(provided)
	b, _ := json.Marshal(expected)
	if string(a) != string(b) {
		return nil, errors.New("simulation mismatch")
	}
	return expected, nil
}

// Recover verifies a previously authorized invocation without calling Executor.
// The caller binds operation ID and fingerprint to durable pending state.
func (r Runtime) Recover(ctx context.Context, s *Session, id, bound string) error {
	if r.Reconciler == nil {
		return ErrDenied
	}
	invocation, approved, e := r.Prepare(ctx, s, id)
	if e != nil {
		return e
	}
	if !approved || bound == "" || Fingerprint(invocation) != bound {
		return ErrApproval
	}
	out, e := r.Reconciler.Reconcile(ctx, invocation)
	if e != nil {
		return e
	}
	return r.Manifest.Record(s, invocation.Action, approved, out)
}
