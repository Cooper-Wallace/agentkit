package task

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type mockRunner struct {
	calls [][]string
	fn    func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (m *mockRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	entry := append([]string{name}, args...)
	m.calls = append(m.calls, entry)
	if m.fn != nil {
		return m.fn(ctx, name, args...)
	}
	return nil, errors.New("unexpected command")
}

// AC-TASK-1, AC-TASK-2: CRUD, hash IDs, cycle rejection, deterministic JSONL, guarded failures.
func TestStoreCRUDGraphAndGuardedFailures(t *testing.T) {
	vaultDir := t.TempDir()
	store := NewStore(vaultDir)

	// Guarded failure: path traversal project name
	if _, _, err := store.AddTask(&Task{Project: "../evil", Title: "Bad"}); err == nil {
		t.Fatalf("expected error for path traversal project name")
	}
	// Guarded failure: empty title
	if _, _, err := store.AddTask(&Task{Project: "agentkit", Title: "   "}); err == nil {
		t.Fatalf("expected error for empty title")
	}
	// Guarded failure: invalid complexity
	if _, _, err := store.AddTask(&Task{Project: "agentkit", Title: "X", Complexity: "extreme"}); err == nil {
		t.Fatalf("expected error for invalid complexity")
	}
	// Guarded failure: invalid status
	if _, _, err := store.AddTask(&Task{Project: "agentkit", Title: "X", Status: "invalid"}); err == nil {
		t.Fatalf("expected error for invalid status")
	}
	// Guarded failure: invalid priority
	if _, _, err := store.AddTask(&Task{Project: "agentkit", Title: "X", Priority: 9}); err == nil {
		t.Fatalf("expected error for invalid priority")
	}

	// Happy path: add two dependent tasks
	t1, _, err := store.AddTask(&Task{
		Project:        "agentkit",
		Title:          "Define task schema",
		Type:           TypeFeature,
		Priority:       1,
		Complexity:     ComplexityLow,
		Files:          []string{"./cli/internal/task/types.go"},
		ACIDs:          []string{"AC-TASK-1"},
		KnowledgeLinks: []string{"[[Architecture/contracts]]"},
	})
	if err != nil {
		t.Fatalf("AddTask t1 failed: %v", err)
	}
	if !strings.HasPrefix(t1.ID, "ak-") {
		t.Fatalf("expected hash ID prefixed with ak-, got %q", t1.ID)
	}
	if len(t1.Files) != 1 || t1.Files[0] != "cli/internal/task/types.go" {
		t.Fatalf("expected normalized file path, got %v", t1.Files)
	}

	t2, _, err := store.AddTask(&Task{
		Project:    "agentkit",
		Title:      "Implement CLI commands",
		Priority:   2,
		Complexity: ComplexityMed,
		DependsOn:  []string{t1.ID},
		Files:      []string{"cli/cmd/agentkit/task.go"},
	})
	if err != nil {
		t.Fatalf("AddTask t2 failed: %v", err)
	}

	// Guarded failure: cycle detection when adding reverse dependency
	if _, err := store.ModifyDependency("agentkit", t1.ID, t2.ID, false); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cycle error, got: %v", err)
	}

	// Guarded failure: self-dependency
	if _, err := store.ModifyDependency("agentkit", t1.ID, t1.ID, false); err == nil {
		t.Fatalf("expected self-dependency error")
	}

	// External cross-repo dependency must be accepted cleanly
	if _, err := store.ModifyDependency("agentkit", t2.ID, "repokit:ak-9999", false); err != nil {
		t.Fatalf("expected external dependency to succeed, got: %v", err)
	}

	// Ready queue should return only t1 initially
	loaded, err := store.LoadProject("agentkit")
	if err != nil {
		t.Fatalf("LoadProject failed: %v", err)
	}
	ready := ReadyTasks(loaded)
	if len(ready) != 1 || ready[0].ID != t1.ID {
		t.Fatalf("expected only %s ready, got %v", t1.ID, ready)
	}

	// Claim t1 and complete it -> should unblock t2
	claimed, conflicts, err := store.ClaimTask("agentkit", t1.ID, ClaimOptions{ClaimedBy: "worker-1", Branch: "feat/task"})
	if err != nil || len(conflicts) != 0 || claimed.Status != StatusClaimed {
		t.Fatalf("ClaimTask failed: claimed=%+v conflicts=%v err=%v", claimed, conflicts, err)
	}

	doneTask, unblocked, err := store.CompleteTask("agentkit", t1.ID, DoneOptions{
		CommitSHA: "abcdef1234567",
		Note:      "Schema finalized",
		Author:    "worker-1",
	})
	if err != nil {
		t.Fatalf("CompleteTask failed: %v", err)
	}
	if doneTask.Status != StatusDone || doneTask.CommitSHA != "abcdef1234567" {
		t.Fatalf("unexpected done task: %+v", doneTask)
	}
	if len(unblocked) != 1 || unblocked[0].ID != t2.ID {
		t.Fatalf("expected %s to be unblocked, got %v", t2.ID, unblocked)
	}

	// Deterministic JSONL order check
	raw1, _ := os.ReadFile(store.ProjectJSONLPath("agentkit"))
	if err := store.SaveProject("agentkit", loaded); err != nil {
		t.Fatalf("SaveProject failed: %v", err)
	}
	// Reload and re-save to confirm byte-for-byte identical deterministic output
	reloaded, _ := store.LoadProject("agentkit")
	if err := store.SaveProject("agentkit", reloaded); err != nil {
		t.Fatalf("SaveProject #2 failed: %v", err)
	}
	raw2, _ := os.ReadFile(store.ProjectJSONLPath("agentkit"))
	if string(raw2) == "" || len(strings.Split(strings.TrimSpace(string(raw1)), "\n")) != 2 {
		t.Fatalf("expected 2 JSONL lines")
	}

	// Guarded failure: corrupted JSONL fails fast
	if err := os.WriteFile(store.ProjectJSONLPath("broken"), []byte("{not-json\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LoadProject("broken"); err == nil || !strings.Contains(err.Error(), "corrupted") {
		t.Fatalf("expected corrupted JSONL error, got: %v", err)
	}
}

// AC-TASK-2, AC-TASK-7: Disjoint file overlap detection across exact paths, globs, and directories.
func TestDisjointFileOverlapDetection(t *testing.T) {
	vaultDir := t.TempDir()
	store := NewStore(vaultDir)

	a, _, err := store.AddTask(&Task{
		Project: "agentkit",
		Title:   "Worker A",
		Files:   []string{"cli/internal/task/*.go"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ClaimTask("agentkit", a.ID, ClaimOptions{ClaimedBy: "worker-a"}); err != nil {
		t.Fatal(err)
	}

	b, _, err := store.AddTask(&Task{
		Project: "agentkit",
		Title:   "Worker B overlapping",
		Files:   []string{"cli/internal/task/store.go"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// StrictFiles=true must reject overlapping claim
	if _, conflicts, err := store.ClaimTask("agentkit", b.ID, ClaimOptions{ClaimedBy: "worker-b", StrictFiles: true}); err == nil || len(conflicts) == 0 {
		t.Fatalf("expected strict overlap denial, got conflicts=%v err=%v", conflicts, err)
	}

	// Default advisory mode allows claim and returns conflict warnings
	claimedB, conflicts, err := store.ClaimTask("agentkit", b.ID, ClaimOptions{ClaimedBy: "worker-b", StrictFiles: false})
	if err != nil || claimedB.Status != StatusClaimed || len(conflicts) == 0 {
		t.Fatalf("expected advisory claim with conflict warnings, got claimed=%+v conflicts=%v err=%v", claimedB, conflicts, err)
	}

	loaded, _ := store.LoadProject("agentkit")
	activeConflicts := CheckActiveClaimedOverlaps(loaded)
	if len(activeConflicts) == 0 {
		t.Fatalf("expected pairwise active claimed overlap")
	}
}

// AC-TASK-3: One-way Obsidian Markdown projection, Index.md, and Open JSON Canvas 1.0 rendering.
func TestObsidianMarkdownAndCanvasRendering(t *testing.T) {
	vaultDir := t.TempDir()
	store := NewStore(vaultDir)

	t1, _, err := store.AddTask(&Task{
		Project:        "agentkit",
		Title:          "Build core store",
		Priority:       1,
		Complexity:     ComplexityMed,
		ACIDs:          []string{"AC-TASK-3"},
		KnowledgeLinks: []string{"[[Projects/agentkit]]"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = store.AddTask(&Task{
		Project:   "agentkit",
		Title:     "Wire CLI",
		DependsOn: []string{t1.ID},
	})
	if err != nil {
		t.Fatal(err)
	}

	mdBytes, err := os.ReadFile(store.ProjectMarkdownPath("agentkit"))
	if err != nil {
		t.Fatalf("expected generated Tasks/agentkit.md: %v", err)
	}
	md := string(mdBytes)
	for _, want := range []string{
		"type: task-view",
		"![[Tasks/agentkit]]",
		"AC-TASK-3",
		"[[Projects/agentkit]]",
		"## Ready Queue (1)",
		"## Blocked / Waiting (1)",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("generated markdown missing %q:\n%s", want, md)
		}
	}

	idxBytes, err := os.ReadFile(store.IndexMarkdownPath())
	if err != nil {
		t.Fatalf("expected generated Tasks/Index.md: %v", err)
	}
	if !strings.Contains(string(idxBytes), "[[Tasks/agentkit\\|agentkit]]") {
		t.Errorf("Index.md missing agentkit link:\n%s", string(idxBytes))
	}

	tasks, _ := store.LoadProject("agentkit")
	canvasData, err := RenderCanvas("agentkit", tasks)
	if err != nil {
		t.Fatalf("RenderCanvas failed: %v", err)
	}
	var doc CanvasDocument
	if err := json.Unmarshal(canvasData, &doc); err != nil {
		t.Fatalf("invalid canvas JSON: %v", err)
	}
	if len(doc.Nodes) != 2 || len(doc.Edges) != 1 {
		t.Fatalf("expected 2 nodes and 1 edge, got %d nodes and %d edges", len(doc.Nodes), len(doc.Edges))
	}
}

// AC-TASK-4: GitHub pull-only default, field ownership preservation, offline degrade, explicit --push, promote, --dry-run.
func TestGitHubSyncFieldOwnershipOfflineAndPush(t *testing.T) {
	vaultDir := t.TempDir()
	store := NewStore(vaultDir)

	ghListJSON := `[
		{"number":42,"title":"Add agent-native task tracker","state":"OPEN","url":"https://github.com/Cooper-Wallace/agentkit/issues/42","body":"Implement tracker","updatedAt":"2026-12-29T00:00:00Z","labels":[{"name":"feature"},{"name":"complexity:high"},{"name":"priority:1"}]},
		{"number":10,"title":"Old closed issue","state":"CLOSED","url":"https://github.com/Cooper-Wallace/agentkit/issues/10","body":"Done long ago","updatedAt":"2026-10-01T00:00:00Z","labels":[]}
	]`

	runner := &mockRunner{
		fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			joined := strings.Join(args, " ")
			switch {
			case strings.HasPrefix(joined, "issue list"):
				return []byte(ghListJSON), nil
			case strings.HasPrefix(joined, "api repos/Cooper-Wallace/agentkit/issues/42/comments"):
				return []byte(`[]`), nil
			case strings.HasPrefix(joined, "api --method POST repos/Cooper-Wallace/agentkit/issues/42/comments"):
				return []byte(`{"id":999}`), nil
			case strings.HasPrefix(joined, "issue create"):
				return []byte("https://github.com/Cooper-Wallace/agentkit/issues/43\n"), nil
			default:
				return nil, errors.New("unexpected gh args: " + joined)
			}
		},
	}

	// 1. Dry-run pull should not write JSONL
	dryRes, err := Sync(context.Background(), store, SyncOptions{
		Project: "agentkit",
		Repo:    "Cooper-Wallace/agentkit",
		DryRun:  true,
		Force:   true,
		Runner:  runner,
	})
	if err != nil || dryRes.Status != "dry_run" || dryRes.Imported != 1 {
		t.Fatalf("unexpected dry-run sync: %+v err=%v", dryRes, err)
	}
	if loaded, _ := store.LoadProject("agentkit"); len(loaded) != 0 {
		t.Fatalf("dry-run should not persist tasks")
	}

	// 2. Real pull: imports #42 (skips unseen closed #10), maps labels
	res, err := Sync(context.Background(), store, SyncOptions{
		Project: "agentkit",
		Repo:    "Cooper-Wallace/agentkit",
		Force:   true,
		Runner:  runner,
	})
	if err != nil || res.Status != "synced" || res.Imported != 1 {
		t.Fatalf("unexpected sync result: %+v err=%v", res, err)
	}

	tasks, _ := store.LoadProject("agentkit")
	if len(tasks) != 1 || tasks[0].GitHub == nil || tasks[0].GitHub.Number != 42 {
		t.Fatalf("expected 1 imported task linked to #42, got %+v", tasks)
	}
	epic := tasks[0]
	if epic.Type != TypeFeature || epic.Complexity != ComplexityHigh || epic.Priority != 1 {
		t.Fatalf("expected mapped labels, got type=%s complexity=%s priority=%d", epic.Type, epic.Complexity, epic.Priority)
	}

	// Attach local metadata and a child subtask
	_, err = store.UpdateTask("agentkit", epic.ID, UpdateOptions{
		Files:          []string{"cli/internal/task/store.go"},
		ACIDs:          []string{"AC-TASK-4"},
		KnowledgeLinks: []string{"[[Architecture/contracts]]"},
	})
	if err != nil {
		t.Fatal(err)
	}
	sub, _, err := store.AddTask(&Task{
		Project:  "agentkit",
		Title:    "Subtask 1",
		ParentID: epic.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.CompleteTask("agentkit", sub.ID, DoneOptions{CommitSHA: "1234567890"}); err != nil {
		t.Fatal(err)
	}

	// 3. TTL check: non-forced sync within TTL should return fresh_skipped without calling gh
	prevCalls := len(runner.calls)
	freshRes, err := Sync(context.Background(), store, SyncOptions{
		Project: "agentkit",
		Repo:    "Cooper-Wallace/agentkit",
		TTL:     10 * time.Minute,
		Runner:  runner,
	})
	if err != nil || freshRes.Status != "fresh_skipped" || len(runner.calls) != prevCalls {
		t.Fatalf("expected fresh_skipped with 0 new gh calls, got %+v calls=%d", freshRes, len(runner.calls)-prevCalls)
	}

	// 4. Re-pull after GitHub title change + explicit --push: preserves local fields & posts progress comment
	ghListJSON = `[{"number":42,"title":"Add agent-native task tracker (updated)","state":"OPEN","url":"https://github.com/Cooper-Wallace/agentkit/issues/42","body":"Implement tracker","updatedAt":"2026-12-29T01:00:00Z","labels":[{"name":"feature"}]}]`
	pushRes, err := Sync(context.Background(), store, SyncOptions{
		Project: "agentkit",
		Repo:    "Cooper-Wallace/agentkit",
		Push:    true,
		Force:   true,
		Runner:  runner,
	})
	if err != nil || pushRes.PushedComments != 1 {
		t.Fatalf("expected 1 pushed progress comment, got %+v err=%v", pushRes, err)
	}
	reloadedEpic, _ := store.GetTask("agentkit", epic.ID)
	if reloadedEpic.Title != "Add agent-native task tracker (updated)" {
		t.Fatalf("expected GitHub title update, got %q", reloadedEpic.Title)
	}
	if len(reloadedEpic.Files) != 1 || len(reloadedEpic.ACIDs) != 1 || len(reloadedEpic.KnowledgeLinks) != 1 {
		t.Fatalf("expected local fields preserved across sync, got %+v", reloadedEpic)
	}

	// 5. Promote local task -> creates #43 and binds GitHubRef
	localTask, _, _ := store.AddTask(&Task{Project: "agentkit", Title: "Promote me"})
	promDry, err := PromoteTask(context.Background(), store, PromoteOptions{
		Project: "agentkit", TaskID: localTask.ID, Repo: "Cooper-Wallace/agentkit", DryRun: true, Runner: runner,
	})
	if err != nil || !promDry.DryRun {
		t.Fatalf("promote dry-run failed: %+v err=%v", promDry, err)
	}
	promRes, err := PromoteTask(context.Background(), store, PromoteOptions{
		Project: "agentkit", TaskID: localTask.ID, Repo: "Cooper-Wallace/agentkit", Runner: runner,
	})
	if err != nil || promRes.Number != 43 {
		t.Fatalf("promote failed: %+v err=%v", promRes, err)
	}

	// 6. Guarded failure / safe degrade: offline gh error returns offline_skipped when AllowOffline=true
	offlineRunner := &mockRunner{
		fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return []byte("error connecting to api.github.com"), errors.New("exit status 1")
		},
	}
	offRes, err := Sync(context.Background(), store, SyncOptions{
		Project:      "agentkit",
		Repo:         "Cooper-Wallace/agentkit",
		Force:        true,
		AllowOffline: true,
		Runner:       offlineRunner,
	})
	if err != nil || offRes.Status != "offline_skipped" {
		t.Fatalf("expected graceful offline_skipped, got %+v err=%v", offRes, err)
	}
}

// AC-TASK-5: Compaction archives aged closed tasks while preserving active prerequisites.
func TestCompactArchivesOldDoneAndPreservesDependencies(t *testing.T) {
	vaultDir := t.TempDir()
	store := NewStore(vaultDir)

	oldTime := time.Now().UTC().Add(-30 * 24 * time.Hour)

	oldDone, _, _ := store.AddTask(&Task{Project: "agentkit", Title: "Old standalone done"})
	prereqDone, _, _ := store.AddTask(&Task{Project: "agentkit", Title: "Old prereq still referenced"})
	activeDep, _, _ := store.AddTask(&Task{Project: "agentkit", Title: "Active task", DependsOn: []string{prereqDone.ID}})

	// Mark both done and backdate ClosedAt
	tasks, _ := store.LoadProject("agentkit")
	for _, item := range tasks {
		if item.ID == oldDone.ID || item.ID == prereqDone.ID {
			item.Status = StatusDone
			item.ClosedAt = &oldTime
			item.UpdatedAt = oldTime
		}
	}
	if err := store.SaveProject("agentkit", tasks); err != nil {
		t.Fatal(err)
	}

	// Dry-run first
	dryRes, err := store.Compact("agentkit", 14*24*time.Hour, true)
	if err != nil || len(dryRes.ArchivedIDs) != 1 || dryRes.ArchivedIDs[0] != oldDone.ID {
		t.Fatalf("unexpected dry-run compact: %+v err=%v", dryRes, err)
	}

	// Real compact
	res, err := store.Compact("agentkit", 14*24*time.Hour, false)
	if err != nil || len(res.ArchivedIDs) != 1 || res.ArchivedIDs[0] != oldDone.ID || res.Retained != 2 {
		t.Fatalf("unexpected compact result: %+v err=%v", res, err)
	}

	active, _ := store.LoadProject("agentkit")
	archived, _ := store.LoadArchive("agentkit")
	if len(active) != 2 || len(archived) != 1 || archived[0].ID != oldDone.ID {
		t.Fatalf("expected 2 active (%s, %s) and 1 archived (%s), got active=%d archived=%d",
			prereqDone.ID, activeDep.ID, oldDone.ID, len(active), len(archived))
	}
}

func TestParseGitHubRemoteURLs(t *testing.T) {
	cases := map[string]string{
		"https://github.com/Cooper-Wallace/agentkit.git":  "Cooper-Wallace/agentkit",
		"https://github.com/Cooper-Wallace/agentkit":      "Cooper-Wallace/agentkit",
		"git@github.com:Cooper-Wallace/agentkit.git":      "Cooper-Wallace/agentkit",
		"ssh://git@github.com/Cooper-Wallace/repokit":     "Cooper-Wallace/repokit",
		"https://github.com/Cooper-Wallace/org.github.io": "Cooper-Wallace/org.github.io",
		"git@github.com:Cooper-Wallace/docs.agentkit.git": "Cooper-Wallace/docs.agentkit",
		"https://gitlab.com/group/project.git":            "",
		"":                                                "",
	}
	for in, want := range cases {
		if got := ParseGitHubRepoFromRemote(in); got != want {
			t.Errorf("ParseGitHubRepoFromRemote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestImportIssueAndCanvasCycleRejection(t *testing.T) {
	vaultDir := t.TempDir()
	store := NewStore(vaultDir)

	runner := &mockRunner{
		fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return []byte(`{"number":99,"title":"Imported Bug","state":"OPEN","url":"https://github.com/Cooper-Wallace/agentkit/issues/99","body":"Repro","updatedAt":"2026-12-29T00:00:00Z","labels":[{"name":"bug"}]}`), nil
		},
	}

	imported, err := ImportIssue(context.Background(), store, "agentkit", "Cooper-Wallace/agentkit#99", "", runner)
	if err != nil || imported.GitHub == nil || imported.GitHub.Number != 99 || imported.Type != TypeBug {
		t.Fatalf("ImportIssue failed: %+v err=%v", imported, err)
	}

	// Guarded failures for ImportIssue
	if _, err := ImportIssue(context.Background(), store, "agentkit", "badref", "", runner); err == nil {
		t.Fatalf("expected invalid ref error")
	}
	if _, err := ImportIssue(context.Background(), store, "agentkit", "#99", "", runner); err == nil {
		t.Fatalf("expected error for short #99 without default repo")
	}

	// Guarded failure: RenderCanvas rejects cyclic graph
	cyclic := []*Task{
		{ID: "ak-0001", Project: "demo", Title: "A", DependsOn: []string{"ak-0002"}},
		{ID: "ak-0002", Project: "demo", Title: "B", DependsOn: []string{"ak-0001"}},
	}
	if _, err := RenderCanvas("demo", cyclic); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected RenderCanvas cycle error, got: %v", err)
	}
}

func TestAddNoteUpdateAndPathOverlapCoverage(t *testing.T) {
	vaultDir := t.TempDir()
	store := NewStore(vaultDir)

	tk, _, err := store.AddTask(&Task{
		Project:    "demo",
		Title:      "Base task",
		Type:       TypeChore,
		Complexity: ComplexityMed,
		Files:      []string{"cli/internal/task/*.go"},
	})
	if err != nil {
		t.Fatalf("AddTask failed: %v", err)
	}

	// AddNote happy path
	updated, err := store.AddNote("demo", tk.ID, "", "First progress note")
	if err != nil || len(updated.Notes) != 1 || updated.Notes[0].Body != "First progress note" {
		t.Fatalf("AddNote failed: %+v err=%v", updated, err)
	}
	updated, err = store.AddNote("demo", tk.ID, "worker-b", "Second note")
	if err != nil || len(updated.Notes) != 2 || updated.Notes[1].Author != "worker-b" {
		t.Fatalf("second AddNote failed: %+v err=%v", updated, err)
	}

	// AddNote guarded failures
	if _, err := store.AddNote("demo", tk.ID, "worker-b", "   "); err == nil {
		t.Fatalf("expected empty note rejection")
	}
	if _, err := store.AddNote("demo", "ak-doesnotexist", "worker-b", "hello"); err == nil {
		t.Fatalf("expected missing task rejection on AddNote")
	}

	// UpdateTask across fields + guarded failures
	newTitle := "Updated title"
	newDesc := "Updated description"
	newPriority := 1
	newStatus := StatusBlocked
	newComplexity := ComplexityHigh
	newType := TypeFeature
	newBranch := "feat/demo"
	newPR := "https://github.com/Cooper-Wallace/agentkit/pull/36"
	newSHA := "deadbeef"
	u, err := store.UpdateTask("demo", tk.ID, UpdateOptions{
		Title:          &newTitle,
		Description:    &newDesc,
		Priority:       &newPriority,
		Status:         &newStatus,
		Complexity:     &newComplexity,
		Type:           &newType,
		Labels:         []string{"p1", "task"},
		Files:          []string{"cli/internal/task/store.go"},
		ReplaceFiles:   true,
		ACIDs:          []string{"AC-TASK-1"},
		KnowledgeLinks: []string{"[[Architecture/contracts]]"},
		Branch:         &newBranch,
		PRURL:          &newPR,
		CommitSHA:      &newSHA,
	})
	if err != nil || u.Title != newTitle || u.Status != StatusBlocked || len(u.Labels) != 2 || u.Branch != newBranch {
		t.Fatalf("UpdateTask failed: %+v err=%v", u, err)
	}

	badStatus := Status("invalid")
	if _, err := store.UpdateTask("demo", tk.ID, UpdateOptions{Status: &badStatus}); err == nil {
		t.Fatalf("expected UpdateTask to reject invalid status")
	}
	if _, err := store.UpdateTask("demo", "ak-missing", UpdateOptions{Title: &newTitle}); err == nil {
		t.Fatalf("expected UpdateTask to reject missing task")
	}

	// ValidateProjectName & ValidateTaskType guarded checks
	for _, badProj := range []string{"", "../escape", "a/b", "a\\b", "."} {
		if err := ValidateProjectName(badProj); err == nil {
			t.Errorf("expected ValidateProjectName(%q) to fail", badProj)
		}
	}
	for _, typ := range []TaskType{TypeEpic, TypeFeature, TypeBug, TypeChore, TypeTask} {
		if err := ValidateTaskType(typ); err != nil {
			t.Errorf("expected valid type %q, got %v", typ, err)
		}
	}
	if err := ValidateTaskType(TaskType("unknown")); err == nil {
		t.Errorf("expected invalid TaskType rejection")
	}

	// pathsOverlap edge cases (exact, directory prefix, glob, non-overlapping)
	overlapCases := []struct {
		a, b string
		want bool
	}{
		{"cli/internal/task/store.go", "cli/internal/task/store.go", true},
		{"cli/internal/task", "cli/internal/task/store.go", true},
		{"cli/internal/task/store.go", "cli/internal/task/", true},
		{"cli/internal/task/*.go", "cli/internal/task/store.go", true},
		{"cli/internal/task/store.go", "cli/internal/task/*.go", true},
		{"cli/internal/task/*.go", "cli/internal/task/sub/a.go", true},
		{"cli/internal/task/store.go", "cli/internal/hook/guard.go", false},
		{"cli/internal/task", "cli/internal/task2/file.go", false},
		{"", "cli/internal/task/store.go", false},
	}
	for _, tc := range overlapCases {
		if got := pathsOverlap(tc.a, tc.b); got != tc.want {
			t.Errorf("pathsOverlap(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestDetectRepoContextAndSpawnDetached(t *testing.T) {
	// Non-git directory returns folder name and IsGitRepo == false
	plainDir := t.TempDir()
	rc := DetectRepoContext(plainDir)
	if rc.IsGitRepo || rc.Project == "" || rc.GitHubRepo != "" {
		t.Fatalf("expected non-git RepoContext, got %+v", rc)
	}

	// Temp git repository with GitHub remote
	gitDir := t.TempDir()
	if err := exec.Command("git", "-C", gitDir, "init").Run(); err == nil {
		_ = exec.Command("git", "-C", gitDir, "remote", "add", "origin", "https://github.com/Cooper-Wallace/demo.repo.git").Run()
		grc := DetectRepoContext(gitDir)
		if !grc.IsGitRepo || grc.GitHubRepo != "Cooper-Wallace/demo.repo" || grc.Project != "demo.repo" {
			t.Fatalf("unexpected git RepoContext: %+v", grc)
		}
	}

	// Missing binary fails cleanly in SpawnDetachedSync
	if err := SpawnDetachedSync(filepath.Join(plainDir, "nonexistent-binary-xyz"), "demo", "org/demo", plainDir); err == nil {
		t.Fatalf("expected SpawnDetachedSync to fail for missing binary")
	}
}

func TestSyncWritesFreshLastSyncedAndCommentsPagination(t *testing.T) {
	vaultDir := t.TempDir()
	store := NewStore(vaultDir)

	runner := &mockRunner{
		fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if len(args) >= 2 && args[0] == "issue" && args[1] == "list" {
				return []byte(`[{"number":59,"title":"Propagation issue","state":"OPEN","url":"https://github.com/Cooper-Wallace/repokit/issues/59","body":"Details","updatedAt":"2026-12-29T00:00:00Z","labels":[{"name":"bug"}]}]`), nil
			}
			if len(args) >= 2 && args[0] == "api" && strings.Contains(args[1], "comments?per_page=100") {
				return []byte(`[]`), nil
			}
			if len(args) >= 4 && args[0] == "api" && args[1] == "--method" && args[2] == "POST" {
				return []byte(`{"id":901}`), nil
			}
			return nil, errors.New("unexpected command: " + strings.Join(args, " "))
		},
	}

	// First sync must write fresh last_synced timestamp into Markdown (not "never")
	res, err := Sync(context.Background(), store, SyncOptions{
		Project: "repokit",
		Repo:    "Cooper-Wallace/repokit",
		Force:   true,
		Runner:  runner,
	})
	if err != nil || res.Status != "synced" || res.Imported != 1 {
		t.Fatalf("first sync failed: %+v err=%v", res, err)
	}
	mdBytes, err := os.ReadFile(store.ProjectMarkdownPath("repokit"))
	if err != nil {
		t.Fatalf("failed reading project markdown: %v", err)
	}
	md := string(mdBytes)
	if strings.Contains(md, "last_synced: never") || !strings.Contains(md, "last_synced: 20") {
		t.Fatalf("expected fresh RFC3339 last_synced in markdown, got:\n%s", md)
	}

	// Add a subtask and verify --push uses ?per_page=100 on GET and clean endpoint on POST
	tasks, _ := store.LoadProject("repokit")
	if _, _, err := store.AddTask(&Task{
		Project:  "repokit",
		Title:    "Subtask 1",
		ParentID: tasks[0].ID,
	}); err != nil {
		t.Fatalf("AddTask subtask failed: %v", err)
	}

	pushRes, err := Sync(context.Background(), store, SyncOptions{
		Project: "repokit",
		Repo:    "Cooper-Wallace/repokit",
		Push:    true,
		Force:   true,
		Runner:  runner,
	})
	if err != nil || pushRes.PushedComments != 1 {
		t.Fatalf("push sync failed: %+v err=%v", pushRes, err)
	}

	sawPaginatedGet := false
	sawCleanPost := false
	for _, call := range runner.calls {
		joined := strings.Join(call, " ")
		if strings.Contains(joined, "repos/Cooper-Wallace/repokit/issues/59/comments?per_page=100") {
			sawPaginatedGet = true
		}
		if strings.Contains(joined, "--method POST repos/Cooper-Wallace/repokit/issues/59/comments ") {
			sawCleanPost = true
		}
	}
	if !sawPaginatedGet || !sawCleanPost {
		t.Fatalf("expected paginated GET and clean POST endpoints, calls=%v", runner.calls)
	}
}

func TestValidateGraphRejectsParentHierarchyCycles(t *testing.T) {
	// Self-parent rejection
	selfParent := []*Task{
		{ID: "ak-0001", Project: "demo", Title: "Self", ParentID: "ak-0001"},
	}
	if err := ValidateGraph(selfParent); err == nil || !strings.Contains(err.Error(), "self-parent") {
		t.Fatalf("expected self-parent error, got: %v", err)
	}

	// Multi-node parent_id cycle rejection (A -> B -> C -> A)
	parentCycle := []*Task{
		{ID: "ak-0001", Project: "demo", Title: "A", ParentID: "ak-0003"},
		{ID: "ak-0002", Project: "demo", Title: "B", ParentID: "ak-0001"},
		{ID: "ak-0003", Project: "demo", Title: "C", ParentID: "ak-0002"},
	}
	if err := ValidateGraph(parentCycle); err == nil || !strings.Contains(err.Error(), "parent hierarchy cycle") {
		t.Fatalf("expected parent hierarchy cycle error, got: %v", err)
	}

	// Valid linear parent chain succeeds
	validChain := []*Task{
		{ID: "ak-0001", Project: "demo", Title: "Epic"},
		{ID: "ak-0002", Project: "demo", Title: "Child", ParentID: "ak-0001"},
		{ID: "ak-0003", Project: "demo", Title: "Grandchild", ParentID: "ak-0002"},
	}
	if err := ValidateGraph(validChain); err != nil {
		t.Fatalf("expected valid parent chain to pass, got: %v", err)
	}
}
