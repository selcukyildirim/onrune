package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMetricsFailsClosed(t *testing.T) {
	if m, e := loadMetrics(""); m != nil || e != nil {
		t.Fatal("metrics should default to disabled")
	}
	p := filepath.Join(t.TempDir(), "token")
	if _, e := loadMetrics(p); e == nil {
		t.Fatal("missing metrics credential accepted")
	}
	for _, value := range []string{"too-short", strings.Repeat("g", 64), strings.Repeat("a", 64) + "\n" + strings.Repeat("b", 64), strings.Repeat(" ", 257)} {
		if e := os.WriteFile(p, []byte(value), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := loadMetrics(p); e == nil {
			t.Fatal("invalid metrics credential accepted")
		}
	}
	if e := os.WriteFile(p, []byte(strings.Repeat("a", 64)+"\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if m, e := loadMetrics(p); m == nil || e != nil {
		t.Fatal("valid metrics credential rejected")
	}
}
