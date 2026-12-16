package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDatabaseURLConfiguration(t *testing.T) {
	p := filepath.Join(t.TempDir(), "dsn")
	const value = "postgres://user:fixture@localhost/app"
	if got, err := databaseURL(value, ""); got != value || err != nil {
		t.Fatal("environment configuration no longer works")
	}
	if _, err := databaseURL(value, p); err == nil {
		t.Fatal("ambiguous configuration accepted")
	}
	if _, err := databaseURL("", p); err == nil {
		t.Fatal("missing secret accepted")
	}
	if err := os.WriteFile(p, []byte(value+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := databaseURL("", p); got != value || err != nil {
		t.Fatal("valid mounted secret rejected")
	}
	for _, invalid := range []string{" \n", value + "\nfixture", "hidden\x00value", strings.Repeat("a", 16385)} {
		if err := os.WriteFile(p, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := databaseURL("", p); err == nil {
			t.Fatal("invalid secret accepted")
		}
	}
}
