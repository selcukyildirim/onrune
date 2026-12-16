package main

import (
	"errors"
	"io"
	"onrune/internal/telemetry"
	"os"
	"regexp"
	"strings"
)

var metricsSecret = regexp.MustCompile("^[0-9a-fA-F]{64,128}$")

func loadMetrics(path string) (*telemetry.Metrics, error) {
	if path == "" {
		return nil, nil
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, errors.New("cannot open metrics credential file")
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, 257))
	token := strings.TrimSpace(string(data))
	if e != nil || len(data) > 256 || !metricsSecret.MatchString(token) {
		return nil, errors.New("invalid metrics credential file")
	}
	return telemetry.New(token), nil
}
