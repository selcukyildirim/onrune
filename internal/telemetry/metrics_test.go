package telemetry

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrivateLowCardinalityMetricsAndStreaming(t *testing.T) {
	token := strings.Repeat("a", 64)
	m := New(token)
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", m)
	wait := make(chan struct{})
	done := make(chan struct{})
	mux.Handle("/v1/", m.Observe(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/events") {
			defer close(done)
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			_, _ = io.WriteString(w, "event: session\n\n")
			if e := http.NewResponseController(w).Flush(); e != nil {
				t.Error(e)
				return
			}
			select {
			case <-wait:
			case <-r.Context().Done():
			}
			return
		}
		http.Error(w, "unavailable", 503)
	})))
	s := httptest.NewServer(mux)
	defer s.Close()
	scrape := func(want int, c string, duplicate bool) string {
		t.Helper()
		req, e := http.NewRequest("GET", s.URL+"/metrics", nil)
		if e != nil {
			t.Fatal(e)
		}
		if c != "" {
			req.Header.Add("Authorization", "Bearer "+c)
		}
		if duplicate {
			req.Header.Add("Authorization", "Bearer "+token)
		}
		res, e := s.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		b, e := io.ReadAll(res.Body)
		if e != nil || res.StatusCode != want {
			t.Fatalf("scrape status %d, error %v", res.StatusCode, e)
		}
		return string(b)
	}
	scrape(401, "", false)
	scrape(401, strings.Repeat("b", 64), false)
	scrape(401, token, true)
	res, e := s.Client().Get(s.URL + "/v1/sessions/private-customer/events?secret=private-query")
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	reader := bufio.NewReader(res.Body)
	if line, e := reader.ReadString('\n'); e != nil || line != "event: session\n" {
		t.Fatalf("SSE lost: %q %v", line, e)
	}
	if body := scrape(200, token, false); !strings.Contains(body, `onrune_http_in_flight{group="stream"} 1`) {
		t.Fatal("stream gauge not active")
	}
	close(wait)
	<-done
	_, _ = io.ReadAll(reader)
	failed, e := s.Client().Post(s.URL+"/v1/sessions/private-customer", "application/json", strings.NewReader(`{"secret":"private-body"}`))
	if e != nil {
		t.Fatal(e)
	}
	_, _ = io.Copy(io.Discard, failed.Body)
	failed.Body.Close()
	m.Action(Attempted)
	m.Action(Review)
	body := scrape(200, token, false)
	for _, s := range []string{
		`onrune_http_in_flight{group="stream"} 0`,
		`onrune_http_requests_total{group="sessions",status_class="5xx"} 1`,
		`onrune_http_request_duration_seconds_bucket{group="stream",le="+Inf"} 1`,
		`onrune_http_request_duration_seconds_count{group="stream"} 1`,
		`onrune_action_results_total{result="needs_review"} 1`,
	} {
		if !strings.Contains(body, s) {
			t.Errorf("missing %s", s)
		}
	}
	for _, s := range []string{"private-customer", "private-query", "private-body", token} {
		if strings.Contains(body, s) {
			t.Error("private material in metrics")
		}
	}
}
