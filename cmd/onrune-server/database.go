package main

import (
	"errors"
	"io"
	"os"
	"strings"
)

func databaseURL(value, path string) (string, error) {
	if path == "" {
		return value, nil
	}
	if value != "" {
		return "", errors.New("set only one of ONRUNE_DATABASE_URL and ONRUNE_DATABASE_URL_FILE")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("cannot open PostgreSQL connection file")
	}
	defer f.Close()
	const limit = 16 << 10
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	dsn := strings.TrimSpace(string(b))
	if err != nil || len(b) > limit || dsn == "" || strings.ContainsAny(dsn, "\x00\r\n") {
		return "", errors.New("invalid PostgreSQL connection file")
	}
	return dsn, nil
}
