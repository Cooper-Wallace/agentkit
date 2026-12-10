package ui

import (
	"io/fs"
	"strings"
	"testing"
)

func TestDistFS(t *testing.T) {
	fsys, err := DistFS()
	if err != nil {
		t.Fatalf("DistFS() returned unexpected error: %v", err)
	}

	data, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		t.Fatalf("failed to read index.html from DistFS(): %v", err)
	}
	if !strings.Contains(string(data), "AgentKit Caffeine Dashboard") {
		t.Fatalf("expected index.html to contain AgentKit Caffeine Dashboard title, got: %s", string(data))
	}

	// Guarded failure: nonexistent asset should return fs.ErrNotExist
	if _, err := fs.ReadFile(fsys, "does-not-exist.js"); err == nil {
		t.Fatalf("expected error reading missing file from DistFS(), got nil")
	}
}
