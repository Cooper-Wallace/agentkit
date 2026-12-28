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
