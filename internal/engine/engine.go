package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"gopkg.in/yaml.v3"
	"io"
	"math"
	"sort"
	"strings"
)

type Field struct {
	Label   string   `json:"label"`
	Options []string `json:"options,omitempty" yaml:"options,omitempty"`
	Type    string   `json:"type"`
	Assist  bool     `json:"assist,omitempty" yaml:"assist,omitempty"`
}
type Capability struct {
	ID       string   `json:"id"`
	Requires []string `json:"requires"`
	Produces []string `json:"produces"`
	Approval bool     `json:"approval"`
}
type Manifest struct {
	Version      int                 `json:"version" yaml:"version"`
	Outputs      map[string]Field    `json:"outputs,omitempty" yaml:"outputs,omitempty"`
	Product      string              `json:"product"`
	Fields       map[string]Field    `json:"fields"`
	Goals        map[string][]string `json:"goals"`
	Capabilities []Capability        `json:"capabilities"`
}
type Session struct {
	Goal  string          `json:"goal"`
	Facts map[string]any  `json:"facts"`
	Done  map[string]bool `json:"done"`
}
type Step struct {
	Kind      string `json:"kind"`
	Field     string `json:"field,omitempty"`
	Component *Field `json:"component,omitempty"`
	Action    string `json:"action,omitempty"`
	Approval  bool   `json:"approval,omitempty"`
}

func Load(r io.Reader) (Manifest, error) {
	var m Manifest
	raw, err := io.ReadAll(io.LimitReader(r, 1<<20+1))
	if err != nil {
		return m, err
	}
	if len(raw) > 1<<20 {
		return m, fmt.Errorf("manifest too large")
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return m, fmt.Errorf("empty manifest")
	}
	if raw[0] != '{' {
		d := yaml.NewDecoder(bytes.NewReader(raw))
		d.KnownFields(true)
		if err := d.Decode(&m); err != nil {
			return m, err
		}
		if d.Decode(new(any)) != io.EOF {
			return m, fmt.Errorf("expected one manifest")
		}
		return m, m.Validate()
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return m, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return m, fmt.Errorf("expected one manifest")
	}
	return m, m.Validate()
}
func (m Manifest) Validate() error {
	if m.Version != 0 && m.Version != 1 {
		return fmt.Errorf("unsupported manifest version")
	}
	if len(m.Fields)+len(m.Capabilities)+len(m.Goals)+len(m.Outputs) > 1024 {
		return fmt.Errorf("manifest exceeds planning budget")
	}
	if strings.TrimSpace(m.Product) == "" || len(m.Goals) == 0 {
		return fmt.Errorf("product and goals required")
	}
	ids := map[string]bool{}
	produced := map[string]bool{}
	for _, k := range keys(m.Fields) {
		f := m.Fields[k]
		if k == "" || f.Label == "" || !validField(f) {
			return fmt.Errorf("invalid field %s", k)
		}
	}
	for _, c := range m.Capabilities {
		if c.ID == "" || ids[c.ID] || len(c.Produces) == 0 {
			return fmt.Errorf("invalid capability %s", c.ID)
		}
		ids[c.ID] = true
		for _, p := range c.Produces {
			if p == "" || produced[p] {
				return fmt.Errorf("duplicate/empty producer %s", p)
			}
			if _, ok := m.Fields[p]; ok {
				return fmt.Errorf("field overlaps output %s", p)
			}
			produced[p] = true
			if f, ok := m.Outputs[p]; (m.Version == 1 && !ok) || (ok && !validField(f)) {
				return fmt.Errorf("invalid output schema %s", p)
			}
		}
	}
	for _, c := range m.Capabilities {
		for _, r := range c.Requires {
			if _, ok := m.Fields[r]; !ok && !produced[r] {
				return fmt.Errorf("unknown requirement %s", r)
			}
		}
	}
	for _, p := range keys(m.Outputs) {
		if !produced[p] {
			return fmt.Errorf("unproduced output %s", p)
		}
	}
	for _, g := range m.GoalNames() {
		rs := m.Goals[g]
		if g == "" || len(rs) == 0 {
			return fmt.Errorf("empty goal")
		}
		for _, r := range rs {
			if !produced[r] {
				return fmt.Errorf("goal must reference an action output: %s", r)
			}
		}
	}
	state := map[string]uint8{}
	producers := map[string]Capability{}
	for _, c := range m.Capabilities {
		for _, p := range c.Produces {
			producers[p] = c
		}
	}
	var visit func(string, int) error
	visit = func(k string, d int) error {
		if d > 128 {
			return fmt.Errorf("dependency depth exceeded")
		}
		if state[k] == 1 {
			return fmt.Errorf("dependency cycle at %s", k)
		}
		if state[k] == 2 {
			return nil
		}
		state[k] = 1
		for _, r := range producers[k].Requires {
			if err := visit(r, d+1); err != nil {
				return err
			}
		}
		state[k] = 2
		return nil
	}
	for _, k := range keys(producers) {
		if err := visit(k, 0); err != nil {
			return err
		}
	}
	return nil
}
func NewSession(goal string) *Session {
	return &Session{Goal: goal, Facts: map[string]any{}, Done: map[string]bool{}}
}
func (m Manifest) Next(s *Session) (Step, error) {
	goals, ok := m.Goals[s.Goal]
	if !ok {
		return Step{}, fmt.Errorf("unknown goal")
	}
	visiting := map[string]bool{}
	producers := map[string]Capability{}
	for _, c := range m.Capabilities {
		for _, p := range c.Produces {
			producers[p] = c
		}
	}
	budget := 4096
	var need func(string) (Step, error)
	need = func(key string) (Step, error) {
		budget--
		if budget < 0 || len(visiting) > 128 {
			return Step{}, fmt.Errorf("planning budget exhausted")
		}
		if v, ok := s.Facts[key]; ok && v != nil {
			return Step{}, nil
		}
		if visiting[key] {
			return Step{}, fmt.Errorf("dependency cycle at %s", key)
		}
		visiting[key] = true
		defer delete(visiting, key)
		if f, ok := m.Fields[key]; ok {
			return Step{Kind: "ask", Field: key, Component: &f}, nil
		}
		if c, ok := producers[key]; ok {
			if s.Done[c.ID] {
				return Step{}, fmt.Errorf("completed action missing verified output: %s", key)
			}
			for _, r := range c.Requires {
				step, err := need(r)
				if err != nil || step.Kind != "" {
					return step, err
				}
			}
			return Step{Kind: "execute", Action: c.ID, Approval: c.Approval}, nil
		}
		return Step{}, fmt.Errorf("no producer for %s", key)
	}
	for _, g := range goals {
		step, err := need(g)
		if err != nil || step.Kind != "" {
			return step, err
		}
	}
	return Step{Kind: "complete"}, nil
}
func (m Manifest) Answer(s *Session, key string, value any) error {
	step, err := m.Next(s)
	if err != nil {
		return err
	}
	if step.Kind != "ask" || step.Field != key {
		return fmt.Errorf("unexpected field")
	}
	f := m.Fields[key]
	if !validValue(f, value) {
		return fmt.Errorf("invalid %s value", f.Type)
	}
	s.Facts[key] = value
	return nil
}

// Record accepts outputs from a trusted server-side executor only, not the client.
func (m Manifest) Record(s *Session, action string, approved bool, outputs map[string]any) error {
	step, err := m.Next(s)
	if err != nil {
		return err
	}
	if step.Kind != "execute" || step.Action != action {
		return fmt.Errorf("action not allowed by current plan")
	}
	if step.Approval && !approved {
		return fmt.Errorf("approval required")
	}
	for _, c := range m.Capabilities {
		if c.ID != action {
			continue
		}
		for _, p := range c.Produces {
			if f, ok := m.Outputs[p]; outputs[p] == nil || (ok && !validValue(f, outputs[p])) {
				return fmt.Errorf("missing output %s", p)
			}
		}
		if len(outputs) != len(c.Produces) {
			return fmt.Errorf("unexpected output")
		}
		for _, p := range c.Produces {
			s.Facts[p] = outputs[p]
		}
		s.Done[action] = true
		return nil
	}
	return fmt.Errorf("unknown action")
}

// HasVerifiedGoal is a conservative check for operator reports. A fact alone
// is not proof: the manifest's producer and recorded output must also agree.
func (m Manifest) HasVerifiedGoal(s *Session) bool {
	if s == nil || len(m.Goals[s.Goal]) == 0 {
		return false
	}
	verified := make(map[string]bool)
	for _, c := range m.Capabilities {
		if !s.Done[c.ID] {
			continue
		}
		for _, out := range c.Produces {
			value, ok := s.Facts[out]
			if !ok || value == nil {
				continue
			}
			if f, typed := m.Outputs[out]; typed && !validValue(f, value) {
				continue
			}
			verified[out] = true
		}
	}
	for _, out := range m.Goals[s.Goal] {
		if !verified[out] {
			return false
		}
	}
	return true
}

func (m Manifest) GoalNames() []string {
	a := make([]string, 0, len(m.Goals))
	for g := range m.Goals {
		a = append(a, g)
	}
	sort.Strings(a)
	return a
}

func keys[T any](m map[string]T) []string {
	a := make([]string, 0, len(m))
	for k := range m {
		a = append(a, k)
	}
	sort.Strings(a)
	return a
}
func validField(f Field) bool {
	switch f.Type {
	case "string", "integer", "boolean":
		return len(f.Options) == 0
	case "select", "multi-select":
		if len(f.Options) == 0 || len(f.Options) > 100 {
			return false
		}
		seen := map[string]bool{}
		for _, v := range f.Options {
			if strings.TrimSpace(v) == "" || seen[v] {
				return false
			}
			seen[v] = true
		}
		return true
	}
	return false
}
func validValue(f Field, v any) bool {
	match := func(s string) bool {
		for _, o := range f.Options {
			if s == o {
				return true
			}
		}
		return false
	}
	switch f.Type {
	case "string":
		s, ok := v.(string)
		return ok && strings.TrimSpace(s) != "" && len(s) <= 16384
	case "integer":
		switch n := v.(type) {
		case json.Number:
			i, e := n.Int64()
			return e == nil && i >= -9007199254740991 && i <= 9007199254740991
		case float64:
			return math.Trunc(n) == n && math.Abs(n) <= 9007199254740991
		case int:
			return n >= -9007199254740991 && n <= 9007199254740991
		}
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "select":
		s, ok := v.(string)
		return ok && match(s)
	case "multi-select":
		a, ok := v.([]any)
		if !ok || len(a) == 0 || len(a) > len(f.Options) {
			return false
		}
		seen := map[string]bool{}
		for _, q := range a {
			s, ok := q.(string)
			if !ok || !match(s) || seen[s] {
				return false
			}
			seen[s] = true
		}
		return true
	}
	return false
}

// Accepts reports which values the deterministic engine will accept for this field.
func (f Field) Accepts(v any) bool { return validValue(f, v) }
