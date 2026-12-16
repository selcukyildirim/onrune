package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"onrune/internal/engine"
	"regexp"
	"strings"
	"time"
)

type ReleaseRevision struct {
	ID       string
	Document []byte
}
type ReleaseHead struct {
	Revision   string `json:"revision"`
	Generation int64  `json:"generation"`
}
type ReleaseEvent struct {
	ReleaseHead
	Actor     string    `json:"actor"`
	Operation string    `json:"operation"`
	At        time.Time `json:"at"`
}
type ReleaseStore interface {
	ReleaseHead(context.Context, string, string) (ReleaseHead, error)
	ReleaseRevision(context.Context, string, string, string) (ReleaseRevision, error)
	ReleaseHistory(context.Context, string, string) ([]ReleaseEvent, error)
	ActivateRelease(context.Context, Identity, string, ReleaseRevision, int64, ReleaseRevision, string) (ReleaseHead, error)
}
type Releases struct {
	Tenant string
	Store  ReleaseStore
}

var revisionPattern = regexp.MustCompile("^[a-f0-9]{64}$")

func (s *Server) releaseEnabled(project string, id Identity) bool {
	p, ok := s.Projects[project]
	return ok && p.Simulation && (p.Tenant == "" || p.Tenant == id.Tenant) &&
		s.Releases != nil && s.Releases.Store != nil && s.Releases.Tenant != "" && s.Releases.Tenant == id.Tenant &&
		revisionPattern.MatchString(p.Revision)
}

func (s *Server) historicalProject(ctx context.Context, id Identity, key, revision string) (Project, error) {
	p, ok := s.Projects[key]
	if !ok || (p.Tenant != "" && p.Tenant != id.Tenant) {
		return Project{}, ErrMissing
	}
	if p.Revision == revision {
		return p, nil
	}
	if !s.releaseEnabled(key, id) || !revisionPattern.MatchString(revision) {
		return Project{}, ErrMissing
	}
	record, err := s.Releases.Store.ReleaseRevision(ctx, id.Tenant, key, revision)
	if err != nil {
		return Project{}, err
	}
	m, err := engine.Load(bytes.NewReader(record.Document))
	if err != nil {
		return Project{}, err
	}
	// Never carry a provisioned adapter into a Studio-controlled release.
	policy := engine.Allowlist{}
	for _, c := range m.Capabilities {
		policy[c.ID] = true
	}
	mock := engine.Demo{Manifest: m}
	p.Runtime = engine.Runtime{Manifest: m, Policy: policy, Executor: mock, Verifier: mock}
	p.Revision = record.ID
	return p, nil
}
func (s *Server) activeProject(ctx context.Context, id Identity, key string) (Project, ReleaseHead, error) {
	p, ok := s.Projects[key]
	if !ok || (p.Tenant != "" && p.Tenant != id.Tenant) {
		return Project{}, ReleaseHead{}, ErrMissing
	}
	h := ReleaseHead{Revision: p.Revision}
	if !s.releaseEnabled(key, id) {
		return p, h, nil
	}
	active, err := s.Releases.Store.ReleaseHead(ctx, id.Tenant, key)
	if errors.Is(err, ErrMissing) {
		return p, h, nil
	}
	if err != nil {
		return Project{}, ReleaseHead{}, err
	}
	resolved, err := s.historicalProject(ctx, id, key, active.Revision)
	if errors.Is(err, ErrMissing) {
		return Project{}, ReleaseHead{}, errors.New("active revision missing")
	}
	return resolved, active, err
}

func (s *Server) releases(w http.ResponseWriter, r *http.Request, id Identity) {
	if !id.Admin {
		fail(w, 403, "studio requires admin access")
		return
	}
	key := r.PathValue("project")
	if !s.releaseEnabled(key, id) {
		fail(w, 404, "studio releases are not enabled")
		return
	}
	base := s.Projects[key]
	if r.Method == http.MethodGet {
		_, h, err := s.activeProject(r.Context(), id, key)
		if err != nil {
			fail(w, 503, "release state unavailable")
			return
		}
		history, err := s.Releases.Store.ReleaseHistory(r.Context(), id.Tenant, key)
		if err != nil {
			fail(w, 503, "release history unavailable")
			return
		}
		bounded := history[:0]
		for _, event := range history {
			if event.Generation <= h.Generation {
				bounded = append(bounded, event)
			}
		}
		reply(w, 200, struct {
			ReleaseHead
			Baseline string         `json:"baseline"`
			History  []ReleaseEvent `json:"history"`
		}{h, base.Revision, bounded})
		return
	}
	var q struct {
		Operation  string `json:"operation"`
		Generation *int64 `json:"generation"`
		Manifest   string `json:"manifest"`
		Revision   string `json:"revision"`
	}
	if !request(w, r, &q) {
		return
	}
	if q.Generation == nil || *q.Generation < 0 {
		fail(w, 400, "current release generation required")
		return
	}
	var target ReleaseRevision
	switch q.Operation {
	case "publish":
		if q.Revision != "" || q.Manifest == "" {
			fail(w, 400, "publish requires a manifest")
			return
		}
		m, err := engine.Load(strings.NewReader(q.Manifest))
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		doc, err := json.Marshal(m)
		if err != nil || len(doc) > 1<<20 {
			fail(w, 422, "normalized manifest too large")
			return
		}
		target = ReleaseRevision{ID: digest([]any{"studio-simulation-v1", m}), Document: doc}
	case "rollback":
		if q.Manifest != "" || !revisionPattern.MatchString(q.Revision) {
			fail(w, 400, "rollback requires a revision")
			return
		}
		target = ReleaseRevision{ID: q.Revision}
	default:
		fail(w, 400, "unknown release operation")
		return
	}
	doc, err := json.Marshal(base.Runtime.Manifest)
	if err != nil || len(doc) > 1<<20 {
		fail(w, 503, "baseline manifest unavailable")
		return
	}
	h, err := s.Releases.Store.ActivateRelease(r.Context(), id, key, ReleaseRevision{ID: base.Revision, Document: doc}, *q.Generation, target, q.Operation)
	switch {
	case errors.Is(err, ErrConflict):
		fail(w, 409, "release changed; reload before confirming again")
	case errors.Is(err, ErrMissing):
		fail(w, 404, "release revision not found")
	case err != nil:
		fail(w, 503, "release could not be saved")
	default:
		reply(w, 200, h)
	}
}
