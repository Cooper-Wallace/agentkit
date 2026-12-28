package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cooper-Wallace/agentkit/cli/internal/task"
)

func TestTaskCLIEndToEndAndDagRemoved(t *testing.T) {
	vaultDir := t.TempDir()
	var stdout, stderr bytes.Buffer

	// Guarded check: legacy `dag` subcommand is completely removed
	code := run([]string{"dag", "status"}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "Unknown command: dag") {
		t.Fatalf("expected dag command to be removed, got code=%d stderr=%s", code, stderr.String())
	}

	// Help text
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Usage: agentkit task") {
		t.Fatalf("task help failed: code=%d out=%s", code, stdout.String())
	}

	// Add task 1
	stdout.Reset()
	stderr.Reset()
	code = runTask([]string{
		"add", "--project", "demo", "--title", "First task",
		"--complexity", "low", "--priority", "1",
		"--files", "src/a.go", "--ac", "AC-TASK-1",
		"--vault", vaultDir, "--json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("task add failed: code=%d stderr=%s", code, stderr.String())
	}
	var addResp struct {
		Task task.Task `json:"task"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &addResp); err != nil {
		t.Fatalf("failed to parse add JSON: %v", err)
	}
	id1 := addResp.Task.ID

	// Add task 2 depending on task 1
	stdout.Reset()
	stderr.Reset()
	code = runTask([]string{
		"add", "--project", "demo", "--title", "Second task",
		"--depends-on", id1, "--files", "src/b.go",
		"--vault", vaultDir, "--json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("task add #2 failed: code=%d stderr=%s", code, stderr.String())
	}
	var addResp2 struct {
		Task task.Task `json:"task"`
	}
	_ = json.Unmarshal(stdout.Bytes(), &addResp2)
	id2 := addResp2.Task.ID

	// Ready queue returns only id1
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"ready", "--project", "demo", "--vault", vaultDir, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("task ready failed: %s", stderr.String())
	}
	if !strings.Contains(stdout.String(), id1) || strings.Contains(stdout.String(), id2) {
		t.Fatalf("expected only %s in ready output, got: %s", id1, stdout.String())
	}

	// Claim & Note & Show
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"claim", id1, "--project", "demo", "--by", "worker-a", "--vault", vaultDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("task claim failed: %s", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"note", id1, "Started implementation", "--project", "demo", "--vault", vaultDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("task note failed: %s", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"show", id1, "--project", "demo", "--vault", vaultDir}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Started implementation") {
		t.Fatalf("task show failed: code=%d out=%s err=%s", code, stdout.String(), stderr.String())
	}

	// Done unblocks id2
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"done", id1, "--project", "demo", "--commit", "deadbeef", "--vault", vaultDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("task done failed: %s", stderr.String())
	}
	if !strings.Contains(stdout.String(), "Unblocked tasks: "+id2) {
		t.Fatalf("expected unblocked %s, got: %s", id2, stdout.String())
	}

	// Graph & Canvas
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"graph", "--project", "demo", "--vault", vaultDir}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Stage 2") {
		t.Fatalf("task graph failed: code=%d out=%s err=%s", code, stdout.String(), stderr.String())
	}

	canvasOut := filepath.Join(vaultDir, "Architecture", "demo-tasks.canvas")
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"canvas", "--project", "demo", "--vault", vaultDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("task canvas failed: %s", stderr.String())
	}
	if _, err := os.Stat(canvasOut); err != nil {
		t.Fatalf("expected canvas file at %s: %v", canvasOut, err)
	}

	// List, Update, Dep add/remove
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"list", "--project", "demo", "--vault", vaultDir}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), id1) {
		t.Fatalf("task list failed: code=%d out=%s err=%s", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"update", id2, "--project", "demo", "--priority", "0", "--complexity", "high", "--vault", vaultDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("task update failed: %s", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"dep", "remove", id2, id1, "--project", "demo", "--vault", vaultDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("task dep remove failed: %s", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"dep", "add", id2, id1, "--project", "demo", "--vault", vaultDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("task dep add failed: %s", stderr.String())
	}

	// Compact with --older-than 0 --dry-run and guarded negative duration rejection
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"compact", "--project", "demo", "--older-than", "-24h", "--vault", vaultDir}, &stdout, &stderr); code != 1 {
		t.Fatalf("expected negative --older-than to fail, got code=%d", code)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"compact", "--project", "demo", "--older-than", "0", "--dry-run", "--vault", vaultDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("task compact dry-run failed: %s", stderr.String())
	}

	// Guarded failure: unknown subcommand
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"bogus"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "Unknown task subcommand") {
		t.Fatalf("expected unknown subcommand error, got code=%d err=%s", code, stderr.String())
	}
}

func TestTaskCLIJSONSyncImportPromoteAndErrors(t *testing.T) {
	vaultDir := t.TempDir()
	var stdout, stderr bytes.Buffer

	// Add a task to exercise JSON/human outputs and promote/sync/import paths
	code := runTask([]string{
		"add", "--project", "demo", "--title", "Promote candidate",
		"--type", "feature", "--priority", "1", "--complexity", "med",
		"--files", "cli/cmd/agentkit/task.go", "--vault", vaultDir, "--json",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("add failed: %s", stderr.String())
	}
	var addResp struct {
		Task task.Task `json:"task"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &addResp); err != nil {
		t.Fatalf("parse add json: %v", err)
	}
	id := addResp.Task.ID

	// List with filters and --json
	for _, args := range [][]string{
		{"list", "--project", "demo", "--status", "open", "--type", "feature", "--vault", vaultDir, "--json"},
		{"list", "--project", "demo", "--status", "done", "--vault", vaultDir},
		{"ready", "--project", "demo", "--vault", vaultDir},
		{"show", id, "--project", "demo", "--vault", vaultDir, "--json"},
		{"graph", "--project", "demo", "--vault", vaultDir, "--json"},
		{"canvas", "--project", "demo", "--vault", vaultDir, "--json"},
		{"compact", "--project", "demo", "--older-than", "14d", "--dry-run", "--vault", vaultDir, "--json"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := runTask(args, &stdout, &stderr); code != 0 {
			t.Fatalf("runTask(%v) failed: code=%d stderr=%s", args, code, stderr.String())
		}
	}

	// Sync without repo (safe offline/no-repo degrade) in both human and JSON modes
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"sync", "--project", "demo", "--dry-run", "--vault", vaultDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("task sync dry-run failed: code=%d err=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"sync", "--project", "demo", "--background", "--vault", vaultDir, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("task sync background json failed: code=%d err=%s", code, stderr.String())
	}

	// Guarded failures for sync flags
	for _, args := range [][]string{
		{"sync", "--project", "demo", "--ttl", "-5m", "--vault", vaultDir},
		{"sync", "--project", "demo", "--timeout", "notaduration", "--vault", vaultDir},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := runTask(args, &stdout, &stderr); code != 1 {
			t.Fatalf("expected error for %v, got code=%d", args, code)
		}
	}

	// Promote dry-run (human and JSON) + missing ID guarded failure
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"promote", id, "--project", "demo", "--repo", "Cooper-Wallace/demo", "--dry-run", "--vault", vaultDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("promote dry-run failed: code=%d err=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"promote", id, "--project", "demo", "--repo", "Cooper-Wallace/demo", "--dry-run", "--vault", vaultDir, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("promote dry-run json failed: code=%d err=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"promote", "--project", "demo", "--vault", vaultDir}, &stdout, &stderr); code != 1 {
		t.Fatalf("expected promote missing ID error, got code=%d", code)
	}

	// Import guarded failure (invalid reference)
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"import", "--github", "invalid-ref", "--project", "demo", "--vault", vaultDir}, &stdout, &stderr); code != 1 {
		t.Fatalf("expected import invalid ref error, got code=%d", code)
	}

	// Claim, Note, Done, Update, Dep --json and guarded missing-arg failures
	for _, args := range [][]string{
		{"claim", id, "--project", "demo", "--by", "worker-1", "--vault", vaultDir, "--json"},
		{"note", id, "JSON note", "--project", "demo", "--vault", vaultDir, "--json"},
		{"update", id, "--project", "demo", "--title", "Renamed", "--vault", vaultDir, "--json"},
		{"done", id, "--project", "demo", "--vault", vaultDir, "--json"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := runTask(args, &stdout, &stderr); code != 0 {
			t.Fatalf("runTask(%v) failed: code=%d stderr=%s", args, code, stderr.String())
		}
	}

	// Empty ready queue human output
	stdout.Reset()
	stderr.Reset()
	if code := runTask([]string{"ready", "--project", "demo", "--vault", vaultDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("empty ready failed: %s", stderr.String())
	}

	// Guarded missing-arg errors
	for _, args := range [][]string{
		{"add", "--project", "demo", "--vault", vaultDir},
		{"show", "--project", "demo", "--vault", vaultDir},
		{"claim", "--project", "demo", "--vault", vaultDir},
		{"done", "--project", "demo", "--vault", vaultDir},
		{"update", "--project", "demo", "--vault", vaultDir},
		{"dep", "--project", "demo", "--vault", vaultDir},
		{"note", "--project", "demo", "--vault", vaultDir},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := runTask(args, &stdout, &stderr); code != 1 {
			t.Fatalf("expected error for missing args %v, got code=%d", args, code)
		}
	}
}
