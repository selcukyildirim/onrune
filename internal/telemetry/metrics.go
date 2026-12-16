// Package telemetry implements opt-in process metrics with fixed cardinality.
package telemetry

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

var groups = [...]string{"projects", "sessions", "stream", "studio", "health", "other"}
var outcomes = [...]string{"2xx", "3xx", "4xx", "5xx", "other"}
var bounds = [...]float64{.01, .05, .1, .25, .5, 1, 3, 10, 30}

type samples struct {
	Active int64
	Count  [len(outcomes)]uint64
	// Store noncumulative bins; rendering produces cumulative Prometheus buckets.
	Bins [len(bounds) + 1]uint64
	Sum  float64
}

type ActionResult int

const (
	Attempted ActionResult = iota
	Verified
	Review
	maxAction
)

var actionLabels = [...]string{"attempted", "verified", "needs_review"}

type Metrics struct {
	digest   [32]byte
	mu       sync.Mutex
	requests [len(groups)]samples
	actions  [maxAction]uint64
}

func New(token string) *Metrics { return &Metrics{digest: sha256.Sum256([]byte(token))} }

func (m *Metrics) Action(result ActionResult) {
	if m == nil || result < 0 || result >= maxAction {
		return
	}
	m.mu.Lock()
	m.actions[result]++
	m.mu.Unlock()
}

func group(path string) int {
	switch {
	case path == "/v1/projects":
		return 0
	case strings.HasPrefix(path, "/v1/sessions/") && strings.HasSuffix(path, "/events"):
		return 2
	case path == "/v1/sessions" || strings.HasPrefix(path, "/v1/sessions/"):
		return 1
	case strings.HasPrefix(path, "/v1/studio/"):
		return 3
	case path == "/healthz" || path == "/readyz":
		return 4
	default:
		return 5
	}
}

func (m *Metrics) Observe(next http.Handler) http.Handler {
	if m == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := group(r.URL.Path)
		start := time.Now()
		m.mu.Lock()
		m.requests[key].Active++
		m.mu.Unlock()
		capture := &response{ResponseWriter: w}
		defer func() {
			n := capture.status/100 - 2
			if n < 0 || n >= len(outcomes)-1 {
				n = len(outcomes) - 1
			}
			elapsed := time.Since(start).Seconds()
			m.mu.Lock()
			x := &m.requests[key]
			x.Active--
			x.Count[n]++
			bin := 0
			for bin < len(bounds) && elapsed > bounds[bin] {
				bin++
			}
			x.Bins[bin]++
			x.Sum += elapsed
			m.mu.Unlock()
		}()
		next.ServeHTTP(capture, r)
		if capture.status == 0 {
			capture.status = http.StatusOK
		}
	})
}

type response struct {
	http.ResponseWriter
	status int
}

func (w *response) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *response) WriteHeader(n int) {
	if w.status == 0 && n >= 200 {
		w.status = n
	}
	w.ResponseWriter.WriteHeader(n)
}
func (w *response) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}
func (w *response) FlushError() error {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}
func (w *response) Flush() { _ = w.FlushError() }

func (m *Metrics) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	value, ok := strings.CutPrefix(values[0], "Bearer ")
	if !ok || len(value) < 64 || len(value) > 128 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	sum := sha256.Sum256([]byte(value))
	if subtle.ConstantTimeCompare(sum[:], m.digest[:]) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	m.mu.Lock()
	data, actions := m.requests, m.actions
	m.mu.Unlock()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintln(w, "# TYPE onrune_http_requests_total counter")
	for i, key := range groups {
		for j, status := range outcomes {
			fmt.Fprintf(w, "onrune_http_requests_total{group=%q,status_class=%q} %d\n", key, status, data[i].Count[j])
		}
	}
	fmt.Fprintln(w, "# TYPE onrune_http_in_flight gauge")
	for i, key := range groups {
		fmt.Fprintf(w, "onrune_http_in_flight{group=%q} %d\n", key, data[i].Active)
	}
	fmt.Fprintln(w, "# TYPE onrune_http_request_duration_seconds histogram")
	for i, key := range groups {
		var cumulative uint64
		for j, bin := range data[i].Bins {
			le := "+Inf"
			if j < len(bounds) {
				le = fmt.Sprint(bounds[j])
			}
			cumulative += bin
			fmt.Fprintf(w, "onrune_http_request_duration_seconds_bucket{group=%q,le=%q} %d\n", key, le, cumulative)
		}
		fmt.Fprintf(w, "onrune_http_request_duration_seconds_sum{group=%q} %g\n", key, data[i].Sum)
		fmt.Fprintf(w, "onrune_http_request_duration_seconds_count{group=%q} %d\n", key, cumulative)
	}
	fmt.Fprintln(w, "# TYPE onrune_action_results_total counter")
	for i, key := range actionLabels {
		fmt.Fprintf(w, "onrune_action_results_total{result=%q} %d\n", key, actions[i])
	}
}
