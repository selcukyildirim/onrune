package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
)

type Field struct {
	Label string `json:"label"`
	Type  string `json:"type"`
}
type Capability struct {
	ID       string   `json:"id"`
	Requires []string `json:"requires"`
	Produces []string `json:"produces"`
	Approval bool     `json:"approval"`
}
type Manifest struct {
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
	d := json.NewDecoder(r)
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
	if m.Product == "" || len(m.Goals) == 0 {
		return fmt.Errorf("product and goals required")
	}
	ids := map[string]bool{}
	produced := map[string]bool{}
	for k, f := range m.Fields {
		if k == "" || f.Label == "" || (f.Type != "string" && f.Type != "integer" && f.Type != "boolean") {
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
		}
	}
	for _, c := range m.Capabilities {
		for _, r := range c.Requires {
			if _, ok := m.Fields[r]; !ok && !produced[r] {
				return fmt.Errorf("unknown requirement %s", r)
			}
		}
	}
	for g, rs := range m.Goals {
		if g == "" || len(rs) == 0 {
			return fmt.Errorf("empty goal")
		}
		for _, r := range rs {
			if !produced[r] {
				return fmt.Errorf("goal must reference an action output: %s", r)
			}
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
	var need func(string) (Step, error)
	need = func(key string) (Step, error) {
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
		for _, c := range m.Capabilities {
			for _, p := range c.Produces {
				if p != key {
					continue
				}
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
	switch f.Type {
	case "string":
		v, ok := value.(string)
		if !ok || v == "" {
			return fmt.Errorf("nonempty string required")
		}
	case "integer":
		v, ok := value.(float64)
		if !ok || v != float64(int64(v)) {
			return fmt.Errorf("integer required")
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("boolean required")
		}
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
			if outputs[p] == nil {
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
func (m Manifest) GoalNames() []string {
	a := make([]string, 0, len(m.Goals))
	for g := range m.Goals {
		a = append(a, g)
	}
	sort.Strings(a)
	return a
}
