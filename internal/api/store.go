package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"onrune/internal/engine"
	"sync"
	"time"
)

var ErrMissing = errors.New("session not found")
var ErrConflict = errors.New("version conflict")

type Identity struct {
	Tenant string
	User   string
	Admin  bool
}
type Operation struct {
	ID        string
	Action    string
	Bound     string
	StartedAt time.Time
}
type Reconciliation struct {
	OperationID string
	Operator    string
	Key         string
	RequestHash string
	At          time.Time
}
type State struct {
	ID                 string
	Project            string
	Revision           string
	Version            int64
	Session            *engine.Session
	Pending            bool
	Paused             bool
	Failed             bool
	Seen               map[string]string
	Operation          *Operation      `json:",omitempty"`
	LastReconciliation *Reconciliation `json:",omitempty"`
}
type Store interface {
	Create(context.Context, Identity, *State) error
	Get(context.Context, Identity, string) (*State, error)
	Save(context.Context, Identity, *State, int64) error
}
type Memory struct {
	mu   sync.Mutex
	data map[[3]string][]byte
}

func NewMemory() *Memory                  { return &Memory{data: map[[3]string][]byte{}} }
func Key(id Identity, s string) [3]string { return [3]string{id.Tenant, id.User, s} }
func Decode(b []byte) (*State, error) {
	var s State
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	e := d.Decode(&s)
	return &s, e
}
func (s *Memory) Create(_ context.Context, id Identity, v *State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := Key(id, v.ID)
	if s.data[k] != nil {
		return ErrConflict
	}
	b, e := json.Marshal(v)
	if e == nil {
		s.data[k] = b
	}
	return e
}
func (s *Memory) Get(_ context.Context, id Identity, k string) (*State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.data[Key(id, k)]
	if b == nil {
		return nil, ErrMissing
	}
	return Decode(b)
}
func (s *Memory) Save(_ context.Context, id Identity, v *State, version int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := Key(id, v.ID)
	b := s.data[k]
	if b == nil {
		return ErrMissing
	}
	p, e := Decode(b)
	if e != nil {
		return e
	}
	if p.Version != version || v.Version != version+1 {
		return ErrConflict
	}
	b, e = json.Marshal(v)
	if e == nil {
		s.data[k] = b
	}
	return e
}
