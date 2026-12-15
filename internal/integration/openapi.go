package integration

import (
	"bytes"
	"encoding/json"
	"errors"
	"gopkg.in/yaml.v3"
	"io"
	"sort"
	"strings"
)

type Candidate struct {
	ID      string `json:"id" yaml:"operationId"`
	Method  string `json:"method" yaml:"-"`
	Path    string `json:"path" yaml:"-"`
	Summary string `json:"summary" yaml:"summary"`
}

// Import is discovery only: it never dereferences references, creates bindings,
// imports credentials or infers which operations are safe to run.
func Import(r io.Reader) ([]Candidate, error) {
	b, e := io.ReadAll(io.LimitReader(r, (1<<20)+1))
	if e != nil || len(b) > 1<<20 {
		return nil, errors.New("OpenAPI size limit")
	}
	var d struct {
		OpenAPI string
		Paths   map[string]map[string]any
	}
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return nil, errors.New("empty OpenAPI document")
	}
	if b[0] == '{' {
		e = json.Unmarshal(b, &d)
	} else {
		e = yaml.Unmarshal(b, &d)
	}
	if e != nil || !strings.HasPrefix(d.OpenAPI, "3.") || len(d.Paths) > 2048 {
		return nil, errors.New("invalid OpenAPI 3 document")
	}
	out := []Candidate{}
	seen := map[string]bool{}
	for path, items := range d.Paths {
		if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
			continue
		}
		for method, v := range items {
			switch method {
			case "get", "post", "patch", "put", "delete", "head", "options", "trace":
			default:
				continue
			}
			a, ok := v.(map[string]any)
			if !ok || a["$ref"] != nil {
				continue
			}
			id, _ := a["operationId"].(string)
			summary, _ := a["summary"].(string)
			if id == "" {
				continue
			}
			if seen[id] {
				return nil, errors.New("duplicate operationId")
			}
			seen[id] = true
			out = append(out, Candidate{id, strings.ToUpper(method), path, summary})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
