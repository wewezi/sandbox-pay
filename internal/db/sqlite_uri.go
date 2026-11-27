package db

import (
	"net/url"
	"path/filepath"
	"strings"
)

func sqliteFileURI(path string) (string, error) {
	if path == ":memory:" {
		return "file::memory:", nil
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	normalized := filepath.ToSlash(absolute)
	if !strings.HasPrefix(normalized, "/") {
		normalized = "/" + normalized
	}
	return (&url.URL{Scheme: "file", Path: normalized}).String(), nil
}
