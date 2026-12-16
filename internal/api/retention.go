package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	MinRetentionDays   = 30
	MaxRetentionDays   = 3650
	RetentionScanLimit = 100
)

// RetentionSample contains an internal session snapshot, never returned to callers.
type RetentionSample struct {
	Version  int64
	Document []byte // nil for protected, unknown, or oversize rows
}

type RetentionStore interface {
	RetentionSample(context.Context, string, time.Time, int) ([]RetentionSample, bool, error)
}

type retentionReport struct {
	Before     time.Time `json:"before"`
	Scanned    int       `json:"scanned"`
	Candidates int       `json:"candidates"`
	Protected  int       `json:"protected"`
	Truncated  bool      `json:"truncated"`
}

func (s *Server) retentionReport(w http.ResponseWriter, r *http.Request, id Identity) {
	if !id.Admin || id.Tenant == "" {
		fail(w, 403, "studio requires admin access")
		return
	}
	if s.Retention == nil {
		fail(w, 404, "retention preview is disabled")
		return
	}
	params, parseErr := url.ParseQuery(r.URL.RawQuery)
	if parseErr != nil {
		fail(w, 400, "invalid retention query")
		return
	}
	days := 90
	if values, exists := params["days"]; exists {
		if len(values) != 1 {
			fail(w, 400, "expected one days value")
			return
		}
		var err error
		days, err = strconv.Atoi(values[0])
		if err != nil || days < MinRetentionDays || days > MaxRetentionDays {
			fail(w, 400, "days must be between 30 and 3650")
			return
		}
		delete(params, "days")
	}
	if len(params) != 0 {
		fail(w, 400, "unknown retention report parameter")
		return
	}
	if s.retentionWorkers.Add(1) > 2 {
		s.retentionWorkers.Add(-1)
		fail(w, 429, "retention preview busy")
		return
	}
	defer s.retentionWorkers.Add(-1)
	before := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	rows, more, err := s.Retention.RetentionSample(ctx, id.Tenant, before, RetentionScanLimit)
	if err != nil {
		fail(w, 503, "retention preview unavailable")
		return
	}
	out := retentionReport{Before: before, Scanned: len(rows), Truncated: more}
	for _, row := range rows {
		if ctx.Err() != nil {
			fail(w, 503, "retention preview unavailable")
			return
		}
		complete, err := s.retentionComplete(ctx, id, row)
		if err != nil {
			fail(w, 503, "retention preview unavailable")
			return
		}
		if complete {
			out.Candidates++
		} else {
			out.Protected++
		}
	}
	reply(w, 200, out)
}

func (s *Server) retentionComplete(ctx context.Context, id Identity, row RetentionSample) (bool, error) {
	if len(row.Document) == 0 {
		return false, nil
	}
	state, err := Decode(row.Document)
	if err != nil || state == nil || state.Session == nil || state.Version != row.Version ||
		state.Pending || state.Failed || state.Paused || state.Operation != nil {
		return false, nil
	}
	p, err := s.historicalProject(ctx, id, state.Project, state.Revision)
	if errors.Is(err, ErrMissing) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return p.Runtime.Manifest.HasVerifiedGoal(state.Session), nil
}
