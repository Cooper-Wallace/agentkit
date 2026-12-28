package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Cooper-Wallace/agentkit/cli/internal/task"
)

// RunTask is the exported CLI entry point for 'agentkit task' commands.
func RunTask(args []string) int {
	return runTask(args, os.Stdout, os.Stderr)
}

func printTaskHelp(w io.Writer) {
	fmt.Fprintln(w, `Usage: agentkit task <subcommand> [options]

Subcommands:
  add       Create a new hash-ID task in AgentVault/Tasks/<project>.jsonl.
            Options: --project, --title, --desc, --type, --priority, --complexity, --parent, --depends-on, --files, --ac, --link, --label, --vault, --json

  list      List tasks for a project (or across all projects with --all).
            Options: --project, --all, --status, --type, --complexity, --vault, --json

  show      Display detailed metadata, dependencies, files, and notes for a task.
            Usage: agentkit task show <id> [--project <p>] [--vault <dir>] [--json]

  ready     Show unblocked open tasks ready for dispatch.
            Options: --project, --all, --vault, --json

  claim     Atomically claim a task for a worker and check disjoint --files overlap.
            Usage: agentkit task claim <id> [--project <p>] [--by <worker>] [--branch <name>] [--files <csv>] [--force] [--vault <dir>] [--json]

  done      Mark a task completed with commit/PR metadata and report newly unblocked tasks.
            Usage: agentkit task done <id> [--project <p>] [--commit <sha>] [--pr <url>] [--note <text>] [--vault <dir>] [--json]

  update    Update fields on an existing task.
            Usage: agentkit task update <id> [--project <p>] [--title <t>] [--status <s>] [--priority <0-3>] [--complexity <low|med|high>] [--files <csv>] [--ac <csv>] [--link <csv>] [--branch <b>] [--pr <url>] [--vault <dir>] [--json]

  dep       Add or remove a dependency edge (with cycle validation).
            Usage: agentkit task dep <add|remove> <id> <depends-on-id> [--project <p>] [--vault <dir>] [--json]

  note      Append a timestamped note to a task.
            Usage: agentkit task note <id> <text> [--project <p>] [--author <name>] [--vault <dir>] [--json]

  graph     Validate the task DAG and print parallel execution layers.
            Options: --project, --vault, --json

  sync      Pull GitHub issues into AgentVault/Tasks/<project>.jsonl (pull-only by default; --push updates progress comments).
            Options: --project, --repo, --push, --force, --dry-run, --quiet, --background, --ttl, --timeout, --vault, --json

  import    Import a single GitHub issue (#42 or owner/repo#42) into the task store.
            Options: --github <ref>, --project, --repo, --vault, --json

  promote   Create a GitHub issue from a local task and link them.
            Usage: agentkit task promote <id> [--project <p>] [--repo <owner/repo>] [--dry-run] [--vault <dir>] [--json]

  compact   Archive closed/done tasks older than --older-than into Tasks/archive/<project>.jsonl.
            Options: --project, --older-than <duration, e.g. 336h or 14d>, --dry-run, --vault, --json

  canvas    Render the project task DAG to an Open JSON Canvas (.canvas) file.
            Options: --project, --output <path>, --vault, --json`)
}

func runTask(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		printTaskHelp(stdout)
		return 1
	}

	subcmd := args[0]
	subArgs := args[1:]

	switch subcmd {
	case "help", "-h", "--help":
		printTaskHelp(stdout)
		return 0
	case "add":
		return runTaskAdd(subArgs, stdout, stderr)
	case "list":
		return runTaskList(subArgs, stdout, stderr)
	case "show":
		return runTaskShow(subArgs, stdout, stderr)
	case "ready":
		return runTaskReady(subArgs, stdout, stderr)
	case "claim":
		return runTaskClaim(subArgs, stdout, stderr)
	case "done":
		return runTaskDone(subArgs, stdout, stderr)
	case "update":
		return runTaskUpdate(subArgs, stdout, stderr)
	case "dep":
		return runTaskDep(subArgs, stdout, stderr)
	case "note":
		return runTaskNote(subArgs, stdout, stderr)
	case "graph":
		return runTaskGraph(subArgs, stdout, stderr)
	case "sync":
		return runTaskSync(subArgs, stdout, stderr)
	case "import":
		return runTaskImport(subArgs, stdout, stderr)
	case "promote":
		return runTaskPromote(subArgs, stdout, stderr)
	case "compact":
		return runTaskCompact(subArgs, stdout, stderr)
	case "canvas":
		return runTaskCanvas(subArgs, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "Unknown task subcommand: %s\n", subcmd)
		printTaskHelp(stderr)
		return 1
	}
}

func resolveTaskProject(explicitProject, explicitRepo string) (string, string) {
	if explicitProject != "" && explicitRepo != "" {
		return explicitProject, explicitRepo
	}
	ctx := task.DetectRepoContext("")
	project := explicitProject
	repo := explicitRepo
	if project == "" {
		project = ctx.Project
	}
	if repo == "" {
		repo = ctx.GitHubRepo
	}
	return project, repo
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	var out []string
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseFlexibleDuration(raw string) (time.Duration, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" || s == "0" {
		return 0, nil
	}
	if strings.HasSuffix(s, "d") {
		days, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil || days < 0 {
			return 0, fmt.Errorf("invalid duration %q", raw)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, err
	}
	if d < 0 {
		return 0, fmt.Errorf("duration %q cannot be negative", raw)
	}
	return d, nil
}

func splitPositionalAndFlags(args []string, valueFlags map[string]bool) ([]string, []string) {
	var positionals []string
	var flagArgs []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			flagArgs = append(flagArgs, a)
			if !strings.Contains(a, "=") && valueFlags[a] && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
		} else {
			positionals = append(positionals, a)
		}
	}
	return positionals, flagArgs
}

func runTaskAdd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("task add", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, title, desc, taskType, complexity, parentID string
	var dependsOn, files, acIDs, links, labels, vaultPath string
	var priority int
	var asJSON bool

	fs.StringVar(&project, "project", "", "Project name (auto-detected from Git repo if omitted)")
	fs.StringVar(&title, "title", "", "Task title (required)")
	fs.StringVar(&desc, "desc", "", "Optional task description")
	fs.StringVar(&taskType, "type", string(task.TypeTask), "Task type (epic|feature|bug|task|chore)")
	fs.IntVar(&priority, "priority", 2, "Priority (0=critical .. 3=low)")
	fs.StringVar(&complexity, "complexity", string(task.ComplexityMed), "Complexity tier (low|med|high)")
	fs.StringVar(&parentID, "parent", "", "Optional parent epic/task ID")
	fs.StringVar(&dependsOn, "depends-on", "", "Comma-separated prerequisite task IDs")
	fs.StringVar(&files, "files", "", "Comma-separated disjoint file paths/globs")
	fs.StringVar(&acIDs, "ac", "", "Comma-separated Acceptance Criteria IDs (e.g. AC-TASK-1)")
	fs.StringVar(&links, "link", "", "Comma-separated AgentVault knowledge wikilinks")
	fs.StringVar(&labels, "label", "", "Comma-separated labels")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(args); err != nil {
		return 1
	}
	if title == "" && fs.NArg() > 0 {
		title = strings.Join(fs.Args(), " ")
	}
	project, _ = resolveTaskProject(project, "")

	store := task.NewStore(vaultPath)
	created, conflicts, err := store.AddTask(&task.Task{
		Project:        project,
		Title:          title,
		Description:    desc,
		Type:           task.TaskType(taskType),
		Priority:       priority,
		Complexity:     task.Complexity(complexity),
		ParentID:       parentID,
		DependsOn:      splitCSV(dependsOn),
		Files:          splitCSV(files),
		ACIDs:          splitCSV(acIDs),
		KnowledgeLinks: splitCSV(links),
		Labels:         splitCSV(labels),
	})
	if err != nil {
		fmt.Fprintf(stderr, "Error adding task: %v\n", err)
		return 1
	}

	if asJSON {
		resp := map[string]any{
			"task":           created,
			"file_conflicts": conflicts,
		}
		data, _ := json.MarshalIndent(resp, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}

	fmt.Fprintf(stdout, "Created task %s [%s] (P%d, %s): %s\n", created.ID, created.Complexity, created.Priority, created.Project, created.Title)
	if len(conflicts) > 0 {
		fmt.Fprintf(stderr, "Warning: %d overlapping file slice(s) detected with currently claimed tasks.\n", len(conflicts))
	}
	return 0
}

func runTaskList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("task list", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, statusFilter, typeFilter, complexityFilter, vaultPath string
	var allProjects, asJSON bool

	fs.StringVar(&project, "project", "", "Project name")
	fs.BoolVar(&allProjects, "all", false, "List tasks across all projects in AgentVault")
	fs.StringVar(&statusFilter, "status", "", "Filter by status")
	fs.StringVar(&typeFilter, "type", "", "Filter by type")
	fs.StringVar(&complexityFilter, "complexity", "", "Filter by complexity")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(args); err != nil {
		return 1
	}

	store := task.NewStore(vaultPath)
	var projects []string
	if allProjects {
		var err error
		projects, err = store.ListProjects()
		if err != nil {
			fmt.Fprintf(stderr, "Error listing projects: %v\n", err)
			return 1
		}
	} else {
		project, _ = resolveTaskProject(project, "")
		projects = []string{project}
	}

	var matched []*task.Task
	for _, p := range projects {
		list, err := store.LoadProject(p)
		if err != nil {
			fmt.Fprintf(stderr, "Error loading tasks for %s: %v\n", p, err)
			return 1
		}
		for _, t := range list {
			if statusFilter != "" && string(t.Status) != statusFilter {
				continue
			}
			if typeFilter != "" && string(t.Type) != typeFilter {
				continue
			}
			if complexityFilter != "" && string(t.Complexity) != complexityFilter {
				continue
			}
			matched = append(matched, t)
		}
	}

	if asJSON {
		if matched == nil {
			matched = []*task.Task{}
		}
		data, _ := json.MarshalIndent(matched, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}

	if len(matched) == 0 {
		fmt.Fprintln(stdout, "No tasks found.")
		return 0
	}

	for _, t := range matched {
		gh := ""
		if t.GitHub != nil && t.GitHub.Number > 0 {
			gh = fmt.Sprintf(" (#%d)", t.GitHub.Number)
		}
		fmt.Fprintf(stdout, "%-10s %-10s P%d [%-4s] %-14s %s%s\n",
			t.ID, t.Status, t.Priority, t.Complexity, t.Project, t.Title, gh)
	}
	return 0
}

func runTaskShow(args []string, stdout, stderr io.Writer) int {
	pos, flagArgs := splitPositionalAndFlags(args, map[string]bool{
		"--project": true, "--vault": true,
	})
	fs := flag.NewFlagSet("task show", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, vaultPath string
	var asJSON bool
	fs.StringVar(&project, "project", "", "Project name")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(flagArgs); err != nil {
		return 1
	}
	if len(pos) < 1 {
		fmt.Fprintln(stderr, "Usage: agentkit task show <id> [--project <p>] [--json]")
		return 1
	}
	id := pos[0]
	project, _ = resolveTaskProject(project, "")

	store := task.NewStore(vaultPath)
	t, err := store.GetTask(project, id)
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}

	if asJSON {
		data, _ := json.MarshalIndent(t, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}

	fmt.Fprintf(stdout, "Task %s (%s)\n", t.ID, t.Project)
	fmt.Fprintf(stdout, "  Title:       %s\n", t.Title)
	fmt.Fprintf(stdout, "  Status:      %s | Type: %s | Priority: P%d | Complexity: %s\n", t.Status, t.Type, t.Priority, t.Complexity)
	if t.ParentID != "" {
		fmt.Fprintf(stdout, "  Parent:      %s\n", t.ParentID)
	}
	if len(t.DependsOn) > 0 {
		fmt.Fprintf(stdout, "  Depends On:  %s\n", strings.Join(t.DependsOn, ", "))
	}
	if len(t.Files) > 0 {
		fmt.Fprintf(stdout, "  Files:       %s\n", strings.Join(t.Files, ", "))
	}
	if len(t.ACIDs) > 0 {
		fmt.Fprintf(stdout, "  AC IDs:      %s\n", strings.Join(t.ACIDs, ", "))
	}
	if len(t.KnowledgeLinks) > 0 {
		fmt.Fprintf(stdout, "  Knowledge:   %s\n", strings.Join(t.KnowledgeLinks, ", "))
	}
	if t.GitHub != nil && t.GitHub.Number > 0 {
		fmt.Fprintf(stdout, "  GitHub:      %s#%d (%s) %s\n", t.GitHub.Repo, t.GitHub.Number, t.GitHub.State, t.GitHub.URL)
	}
	if t.ClaimedBy != "" {
		fmt.Fprintf(stdout, "  Claimed By:  %s\n", t.ClaimedBy)
	}
	if t.CommitSHA != "" {
		fmt.Fprintf(stdout, "  Commit:      %s\n", t.CommitSHA)
	}
	if t.PRURL != "" {
		fmt.Fprintf(stdout, "  PR:          %s\n", t.PRURL)
	}
	if t.Description != "" {
		fmt.Fprintf(stdout, "\nDescription:\n  %s\n", t.Description)
	}
	if len(t.Notes) > 0 {
		fmt.Fprintln(stdout, "\nNotes:")
		for _, n := range t.Notes {
			author := n.Author
			if author == "" {
				author = "agent"
			}
			fmt.Fprintf(stdout, "  [%s] %s: %s\n", n.CreatedAt.Format(time.RFC3339), author, n.Body)
		}
	}
	return 0
}

func runTaskReady(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("task ready", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, vaultPath string
	var allProjects, asJSON bool
	fs.StringVar(&project, "project", "", "Project name")
	fs.BoolVar(&allProjects, "all", false, "Query ready tasks across all projects")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(args); err != nil {
		return 1
	}

	store := task.NewStore(vaultPath)
	var projects []string
	if allProjects {
		var err error
		projects, err = store.ListProjects()
		if err != nil {
			fmt.Fprintf(stderr, "Error listing projects: %v\n", err)
			return 1
		}
	} else {
		project, _ = resolveTaskProject(project, "")
		projects = []string{project}
	}

	var readyAll []*task.Task
	for _, p := range projects {
		list, err := store.LoadProject(p)
		if err != nil {
			fmt.Fprintf(stderr, "Error loading tasks for %s: %v\n", p, err)
			return 1
		}
		readyAll = append(readyAll, task.ReadyTasks(list)...)
	}
	sort.Slice(readyAll, func(i, j int) bool {
		if readyAll[i].Priority != readyAll[j].Priority {
			return readyAll[i].Priority < readyAll[j].Priority
		}
		if !readyAll[i].CreatedAt.Equal(readyAll[j].CreatedAt) {
			return readyAll[i].CreatedAt.Before(readyAll[j].CreatedAt)
		}
		return readyAll[i].ID < readyAll[j].ID
	})

	if asJSON {
		if readyAll == nil {
			readyAll = []*task.Task{}
		}
		data, _ := json.MarshalIndent(readyAll, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}

	if len(readyAll) == 0 {
		fmt.Fprintln(stdout, "No ready tasks.")
		return 0
	}
	for _, t := range readyAll {
		gh := ""
		if t.GitHub != nil && t.GitHub.Number > 0 {
			gh = fmt.Sprintf(" (#%d)", t.GitHub.Number)
		}
		fmt.Fprintf(stdout, "%-10s P%d [%-4s] %-14s %s%s\n", t.ID, t.Priority, t.Complexity, t.Project, t.Title, gh)
	}
	return 0
}

func runTaskClaim(args []string, stdout, stderr io.Writer) int {
	pos, flagArgs := splitPositionalAndFlags(args, map[string]bool{
		"--project": true, "--by": true, "--branch": true, "--files": true, "--vault": true,
	})
	fs := flag.NewFlagSet("task claim", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, claimedBy, branch, files, vaultPath string
	var force, asJSON bool
	fs.StringVar(&project, "project", "", "Project name")
	fs.StringVar(&claimedBy, "by", "", "Worker identifier claiming the task")
	fs.StringVar(&branch, "branch", "", "Feature branch name")
	fs.StringVar(&files, "files", "", "Additional comma-separated file globs to attach")
	fs.BoolVar(&force, "force", false, "Force claim even if already claimed or overlapping")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(flagArgs); err != nil {
		return 1
	}
	if len(pos) < 1 {
		fmt.Fprintln(stderr, "Usage: agentkit task claim <id> [--project <p>] [--by <worker>]")
		return 1
	}
	id := pos[0]
	project, _ = resolveTaskProject(project, "")
	strict := strings.TrimSpace(os.Getenv("AGENTKIT_TASK_STRICT_FILES")) == "1"

	store := task.NewStore(vaultPath)
	claimed, conflicts, err := store.ClaimTask(project, id, task.ClaimOptions{
		ClaimedBy:   claimedBy,
		Branch:      branch,
		Files:       splitCSV(files),
		Force:       force,
		StrictFiles: strict,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Error claiming task: %v\n", err)
		return 1
	}

	if asJSON {
		data, _ := json.MarshalIndent(map[string]any{
			"task":           claimed,
			"file_conflicts": conflicts,
		}, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}

	fmt.Fprintf(stdout, "Claimed task %s (%s) as %s\n", claimed.ID, claimed.Project, claimed.ClaimedBy)
	if len(conflicts) > 0 {
		fmt.Fprintf(stderr, "Warning: %d overlapping file slice(s) detected with other claimed tasks.\n", len(conflicts))
	}
	return 0
}

func runTaskDone(args []string, stdout, stderr io.Writer) int {
	pos, flagArgs := splitPositionalAndFlags(args, map[string]bool{
		"--project": true, "--commit": true, "--pr": true, "--note": true, "--author": true, "--vault": true,
	})
	fs := flag.NewFlagSet("task done", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, commitSHA, prURL, note, author, vaultPath string
	var asJSON bool
	fs.StringVar(&project, "project", "", "Project name")
	fs.StringVar(&commitSHA, "commit", "", "Atomic commit SHA closing this task")
	fs.StringVar(&prURL, "pr", "", "Pull Request URL")
	fs.StringVar(&note, "note", "", "Completion note")
	fs.StringVar(&author, "author", "", "Note author")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(flagArgs); err != nil {
		return 1
	}
	if len(pos) < 1 {
		fmt.Fprintln(stderr, "Usage: agentkit task done <id> [--project <p>] [--commit <sha>]")
		return 1
	}
	id := pos[0]
	project, _ = resolveTaskProject(project, "")

	store := task.NewStore(vaultPath)
	completed, unblocked, err := store.CompleteTask(project, id, task.DoneOptions{
		CommitSHA: commitSHA,
		PRURL:     prURL,
		Note:      note,
		Author:    author,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Error completing task: %v\n", err)
		return 1
	}

	if asJSON {
		if unblocked == nil {
			unblocked = []*task.Task{}
		}
		data, _ := json.MarshalIndent(map[string]any{
			"task":      completed,
			"unblocked": unblocked,
		}, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}

	fmt.Fprintf(stdout, "Completed task %s (%s): %s\n", completed.ID, completed.Project, completed.Title)
	if len(unblocked) > 0 {
		var ids []string
		for _, u := range unblocked {
			ids = append(ids, u.ID)
		}
		fmt.Fprintf(stdout, "Unblocked tasks: %s\n", strings.Join(ids, ", "))
	}
	return 0
}

func runTaskUpdate(args []string, stdout, stderr io.Writer) int {
	pos, flagArgs := splitPositionalAndFlags(args, map[string]bool{
		"--project": true, "--title": true, "--desc": true, "--status": true, "--type": true,
		"--priority": true, "--complexity": true, "--parent": true, "--files": true,
		"--ac": true, "--link": true, "--label": true, "--branch": true, "--pr": true, "--commit": true, "--vault": true,
	})
	fs := flag.NewFlagSet("task update", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, title, desc, statusStr, typeStr, complexityStr, parentID string
	var files, acIDs, links, labels, branch, prURL, commitSHA, vaultPath string
	var priority int
	var replaceFiles, asJSON bool

	fs.StringVar(&project, "project", "", "Project name")
	fs.StringVar(&title, "title", "", "New title")
	fs.StringVar(&desc, "desc", "", "New description")
	fs.StringVar(&statusStr, "status", "", "New status")
	fs.StringVar(&typeStr, "type", "", "New task type")
	fs.IntVar(&priority, "priority", -1, "New priority (0-3)")
	fs.StringVar(&complexityStr, "complexity", "", "New complexity (low|med|high)")
	fs.StringVar(&parentID, "parent", "", "New parent ID")
	fs.StringVar(&files, "files", "", "Comma-separated file paths/globs")
	fs.BoolVar(&replaceFiles, "replace-files", false, "Replace existing files instead of appending")
	fs.StringVar(&acIDs, "ac", "", "Comma-separated AC IDs to add")
	fs.StringVar(&links, "link", "", "Comma-separated knowledge links to add")
	fs.StringVar(&labels, "label", "", "Comma-separated labels to add")
	fs.StringVar(&branch, "branch", "", "Feature branch")
	fs.StringVar(&prURL, "pr", "", "PR URL")
	fs.StringVar(&commitSHA, "commit", "", "Commit SHA")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(flagArgs); err != nil {
		return 1
	}
	if len(pos) < 1 {
		fmt.Fprintln(stderr, "Usage: agentkit task update <id> [options]")
		return 1
	}
	id := pos[0]
	project, _ = resolveTaskProject(project, "")

	opts := task.UpdateOptions{
		Files:          splitCSV(files),
		ReplaceFiles:   replaceFiles,
		ACIDs:          splitCSV(acIDs),
		KnowledgeLinks: splitCSV(links),
		Labels:         splitCSV(labels),
	}
	if title != "" {
		opts.Title = &title
	}
	if desc != "" {
		opts.Description = &desc
	}
	if statusStr != "" {
		s := task.Status(statusStr)
		opts.Status = &s
	}
	if typeStr != "" {
		tt := task.TaskType(typeStr)
		opts.Type = &tt
	}
	if priority >= 0 {
		opts.Priority = &priority
	}
	if complexityStr != "" {
		c := task.Complexity(complexityStr)
		opts.Complexity = &c
	}
	if parentID != "" {
		opts.ParentID = &parentID
	}
	if branch != "" {
		opts.Branch = &branch
	}
	if prURL != "" {
		opts.PRURL = &prURL
	}
	if commitSHA != "" {
		opts.CommitSHA = &commitSHA
	}

	store := task.NewStore(vaultPath)
	updated, err := store.UpdateTask(project, id, opts)
	if err != nil {
		fmt.Fprintf(stderr, "Error updating task: %v\n", err)
		return 1
	}

	if asJSON {
		data, _ := json.MarshalIndent(updated, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}
	fmt.Fprintf(stdout, "Updated task %s (%s): status=%s priority=P%d complexity=%s\n",
		updated.ID, updated.Project, updated.Status, updated.Priority, updated.Complexity)
	return 0
}

func runTaskDep(args []string, stdout, stderr io.Writer) int {
	pos, flagArgs := splitPositionalAndFlags(args, map[string]bool{
		"--project": true, "--vault": true,
	})
	fs := flag.NewFlagSet("task dep", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, vaultPath string
	var asJSON bool
	fs.StringVar(&project, "project", "", "Project name")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(flagArgs); err != nil {
		return 1
	}
	if len(pos) < 3 || (pos[0] != "add" && pos[0] != "remove") {
		fmt.Fprintln(stderr, "Usage: agentkit task dep <add|remove> <id> <depends-on-id> [--project <p>]")
		return 1
	}
	remove := pos[0] == "remove"
	id := pos[1]
	depID := pos[2]
	project, _ = resolveTaskProject(project, "")

	store := task.NewStore(vaultPath)
	updated, err := store.ModifyDependency(project, id, depID, remove)
	if err != nil {
		fmt.Fprintf(stderr, "Error updating dependency: %v\n", err)
		return 1
	}

	if asJSON {
		data, _ := json.MarshalIndent(updated, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}
	action := "Added"
	if remove {
		action = "Removed"
	}
	fmt.Fprintf(stdout, "%s dependency %s -> %s (%s)\n", action, updated.ID, depID, updated.Project)
	return 0
}

func runTaskNote(args []string, stdout, stderr io.Writer) int {
	pos, flagArgs := splitPositionalAndFlags(args, map[string]bool{
		"--project": true, "--author": true, "--vault": true,
	})
	fs := flag.NewFlagSet("task note", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, author, vaultPath string
	var asJSON bool
	fs.StringVar(&project, "project", "", "Project name")
	fs.StringVar(&author, "author", "", "Author name")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(flagArgs); err != nil {
		return 1
	}
	if len(pos) < 2 {
		fmt.Fprintln(stderr, "Usage: agentkit task note <id> <text> [--project <p>]")
		return 1
	}
	id := pos[0]
	body := strings.Join(pos[1:], " ")
	project, _ = resolveTaskProject(project, "")

	store := task.NewStore(vaultPath)
	updated, err := store.AddNote(project, id, author, body)
	if err != nil {
		fmt.Fprintf(stderr, "Error adding note: %v\n", err)
		return 1
	}

	if asJSON {
		data, _ := json.MarshalIndent(updated, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}
	fmt.Fprintf(stdout, "Added note to %s (%s)\n", updated.ID, updated.Project)
	return 0
}

func runTaskGraph(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("task graph", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, vaultPath string
	var asJSON bool
	fs.StringVar(&project, "project", "", "Project name")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(args); err != nil {
		return 1
	}
	project, _ = resolveTaskProject(project, "")

	store := task.NewStore(vaultPath)
	tasks, err := store.LoadProject(project)
	if err != nil {
		fmt.Fprintf(stderr, "Error loading tasks: %v\n", err)
		return 1
	}
	layers, err := task.ExecutionLayers(tasks)
	if err != nil {
		fmt.Fprintf(stderr, "Task graph validation failed: %v\n", err)
		return 1
	}

	if asJSON {
		type layerOut struct {
			Layer int          `json:"layer"`
			Tasks []*task.Task `json:"tasks"`
		}
		resp := struct {
			Project string     `json:"project"`
			Valid   bool       `json:"valid"`
			Layers  []layerOut `json:"layers"`
		}{Project: project, Valid: true}
		for i, l := range layers {
			resp.Layers = append(resp.Layers, layerOut{Layer: i, Tasks: l})
		}
		data, _ := json.MarshalIndent(resp, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}

	if len(layers) == 0 {
		fmt.Fprintf(stdout, "Task Graph (%s): empty\n", project)
		return 0
	}
	fmt.Fprintf(stdout, "Task Execution Graph: %s (%d stage(s))\n", project, len(layers))
	for i, l := range layers {
		fmt.Fprintf(stdout, "  Stage %d (%d task(s)):\n", i+1, len(l))
		for _, t := range l {
			deps := "none"
			if len(t.DependsOn) > 0 {
				deps = strings.Join(t.DependsOn, ", ")
			}
			fmt.Fprintf(stdout, "    • %s [%s] (%s) %s (deps: %s)\n", t.ID, t.Complexity, t.Status, t.Title, deps)
		}
	}
	return 0
}

func runTaskSync(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("task sync", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, repo, ttlStr, timeoutStr, vaultPath string
	var push, force, dryRun, quiet, background, asJSON bool

	fs.StringVar(&project, "project", "", "Project name")
	fs.StringVar(&repo, "repo", "", "GitHub repository (owner/repo)")
	fs.BoolVar(&push, "push", false, "Explicitly push idempotent progress comments to linked GitHub issues")
	fs.BoolVar(&force, "force", false, "Bypass sync TTL cache")
	fs.BoolVar(&dryRun, "dry-run", false, "Preview sync actions without modifying files or GitHub")
	fs.BoolVar(&quiet, "quiet", false, "Suppress human output")
	fs.BoolVar(&background, "background", false, "Background sync mode (non-blocking lock, offline-safe)")
	fs.StringVar(&ttlStr, "ttl", "5m", "Sync freshness TTL")
	fs.StringVar(&timeoutStr, "timeout", "15s", "Command timeout for gh CLI calls")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(args); err != nil {
		return 1
	}

	project, repo = resolveTaskProject(project, repo)
	ttl, err := parseFlexibleDuration(ttlStr)
	if err != nil {
		fmt.Fprintf(stderr, "Invalid --ttl: %v\n", err)
		return 1
	}
	timeout, err := parseFlexibleDuration(timeoutStr)
	if err != nil {
		fmt.Fprintf(stderr, "Invalid --timeout: %v\n", err)
		return 1
	}

	store := task.NewStore(vaultPath)
	res, syncErr := task.Sync(context.Background(), store, task.SyncOptions{
		Project:      project,
		Repo:         repo,
		Push:         push,
		Force:        force || !background,
		DryRun:       dryRun,
		NonBlocking:  background,
		AllowOffline: true,
		TTL:          ttl,
		Timeout:      timeout,
	})

	if asJSON {
		data, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(stdout, string(data))
		if syncErr != nil {
			return 1
		}
		return 0
	}

	if !quiet {
		fmt.Fprintf(stdout, "Task Sync (%s): status=%s imported=%d updated=%d closed=%d",
			res.Project, res.Status, res.Imported, res.Updated, res.Closed)
		if res.PushedComments > 0 {
			fmt.Fprintf(stdout, " pushed_comments=%d", res.PushedComments)
		}
		fmt.Fprintln(stdout)
		for _, m := range res.Messages {
			fmt.Fprintf(stdout, "  %s\n", m)
		}
		if res.Error != "" {
			fmt.Fprintf(stderr, "  Note: %s\n", res.Error)
		}
	}
	if syncErr != nil {
		return 1
	}
	return 0
}

func runTaskImport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("task import", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var githubRef, project, repo, vaultPath string
	var asJSON bool
	fs.StringVar(&githubRef, "github", "", "GitHub issue reference (owner/repo#42 or #42)")
	fs.StringVar(&project, "project", "", "Project name")
	fs.StringVar(&repo, "repo", "", "Default GitHub repo (owner/repo)")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(args); err != nil {
		return 1
	}
	if githubRef == "" && fs.NArg() > 0 {
		githubRef = fs.Arg(0)
	}
	project, repo = resolveTaskProject(project, repo)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	store := task.NewStore(vaultPath)
	imported, err := task.ImportIssue(ctx, store, project, githubRef, repo, nil)
	if err != nil {
		fmt.Fprintf(stderr, "Error importing GitHub issue: %v\n", err)
		return 1
	}

	if asJSON {
		data, _ := json.MarshalIndent(imported, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}
	fmt.Fprintf(stdout, "Imported %s#%d -> %s (%s): %s\n",
		imported.GitHub.Repo, imported.GitHub.Number, imported.ID, imported.Project, imported.Title)
	return 0
}

func runTaskPromote(args []string, stdout, stderr io.Writer) int {
	pos, flagArgs := splitPositionalAndFlags(args, map[string]bool{
		"--project": true, "--repo": true, "--vault": true,
	})
	fs := flag.NewFlagSet("task promote", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, repo, vaultPath string
	var dryRun, asJSON bool
	fs.StringVar(&project, "project", "", "Project name")
	fs.StringVar(&repo, "repo", "", "Target GitHub repo (owner/repo)")
	fs.BoolVar(&dryRun, "dry-run", false, "Preview without creating GitHub issue")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(flagArgs); err != nil {
		return 1
	}
	if len(pos) < 1 {
		fmt.Fprintln(stderr, "Usage: agentkit task promote <id> [--project <p>] [--repo <owner/repo>] [--dry-run]")
		return 1
	}
	id := pos[0]
	project, repo = resolveTaskProject(project, repo)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	store := task.NewStore(vaultPath)
	res, err := task.PromoteTask(ctx, store, task.PromoteOptions{
		Project: project,
		TaskID:  id,
		Repo:    repo,
		DryRun:  dryRun,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Error promoting task: %v\n", err)
		return 1
	}

	if asJSON {
		data, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}
	fmt.Fprintln(stdout, res.Message)
	return 0
}

func runTaskCompact(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("task compact", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, olderThanStr, vaultPath string
	var dryRun, asJSON bool
	fs.StringVar(&project, "project", "", "Project name")
	fs.StringVar(&olderThanStr, "older-than", "14d", "Archive closed/done tasks older than duration (e.g. 14d, 24h, 0)")
	fs.BoolVar(&dryRun, "dry-run", false, "Preview compaction without moving tasks")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON")

	if err := fs.Parse(args); err != nil {
		return 1
	}
	project, _ = resolveTaskProject(project, "")
	olderThan, err := parseFlexibleDuration(olderThanStr)
	if err != nil {
		fmt.Fprintf(stderr, "Invalid --older-than: %v\n", err)
		return 1
	}

	store := task.NewStore(vaultPath)
	res, err := store.Compact(project, olderThan, dryRun)
	if err != nil {
		fmt.Fprintf(stderr, "Error compacting tasks: %v\n", err)
		return 1
	}

	if asJSON {
		data, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}

	prefix := "Compacted"
	if dryRun {
		prefix = "[dry-run] Would compact"
	}
	fmt.Fprintf(stdout, "%s %d task(s) in %s (%d retained, archive: %s)\n",
		prefix, len(res.ArchivedIDs), res.Project, res.Retained, res.ArchivePath)
	return 0
}

func runTaskCanvas(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("task canvas", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var project, outputPath, vaultPath string
	var asJSON bool
	fs.StringVar(&project, "project", "", "Project name")
	fs.StringVar(&outputPath, "output", "", "Output .canvas path (defaults to AgentVault/Architecture/<project>-tasks.canvas)")
	fs.StringVar(&vaultPath, "vault", "", "Explicit AgentVault path override")
	fs.BoolVar(&asJSON, "json", false, "Output JSON summary")

	if err := fs.Parse(args); err != nil {
		return 1
	}
	project, _ = resolveTaskProject(project, "")

	store := task.NewStore(vaultPath)
	tasks, err := store.LoadProject(project)
	if err != nil {
		fmt.Fprintf(stderr, "Error loading tasks: %v\n", err)
		return 1
	}

	canvasBytes, err := task.RenderCanvas(project, tasks)
	if err != nil {
		fmt.Fprintf(stderr, "Error rendering canvas: %v\n", err)
		return 1
	}

	if outputPath == "" {
		outputPath = filepath.Join(store.VaultPath, "Architecture", project+"-tasks.canvas")
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		fmt.Fprintf(stderr, "Error creating canvas directory: %v\n", err)
		return 1
	}
	if err := os.WriteFile(outputPath, append(canvasBytes, '\n'), 0644); err != nil {
		fmt.Fprintf(stderr, "Error writing canvas file: %v\n", err)
		return 1
	}

	if asJSON {
		data, _ := json.MarshalIndent(map[string]any{
			"project": project,
			"path":    outputPath,
			"tasks":   len(tasks),
		}, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}
	fmt.Fprintf(stdout, "Generated task canvas for %s (%d task(s)) -> %s\n", project, len(tasks), outputPath)
	return 0
}
