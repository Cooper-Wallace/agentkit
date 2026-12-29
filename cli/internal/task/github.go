package task

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	progressMarkerBegin = "<!-- agentkit-task-progress -->"
	progressMarkerEnd   = "<!-- /agentkit-task-progress -->"
	DefaultSyncTTL      = 5 * time.Minute
)

// CommandRunner abstracts subprocess execution (e.g. `gh`) for hermetic testing.
type CommandRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.CombinedOutput()
}

// DefaultRunner executes real commands via os/exec.
var DefaultRunner CommandRunner = execRunner{}

// SyncOptions configures GitHub issue synchronization.
type SyncOptions struct {
	Project      string
	Repo         string
	Push         bool
	Force        bool
	DryRun       bool
	NonBlocking  bool
	AllowOffline bool
	TTL          time.Duration
	Timeout      time.Duration
	Runner       CommandRunner
}

// SyncResult reports the outcome of a GitHub sync operation.
type SyncResult struct {
	Project        string   `json:"project"`
	Repo           string   `json:"repo,omitempty"`
	Status         string   `json:"status"` // "synced", "fresh_skipped", "lock_busy", "offline_skipped", "dry_run", "error"
	Imported       int      `json:"imported"`
	Updated        int      `json:"updated"`
	Closed         int      `json:"closed"`
	PushedComments int      `json:"pushed_comments,omitempty"`
	DryRun         bool     `json:"dry_run,omitempty"`
	Messages       []string `json:"messages,omitempty"`
	Error          string   `json:"error,omitempty"`
	SyncedAt       string   `json:"synced_at,omitempty"`
}

type ghIssuePayload struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	State     string    `json:"state"`
	URL       string    `json:"url"`
	Body      string    `json:"body"`
	UpdatedAt time.Time `json:"updatedAt"`
	Labels    []struct {
		Name string `json:"name"`
	} `json:"labels"`
}

type ghCommentPayload struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
}

// Sync pulls GitHub issues into the project's JSONL store (pull-only by default; writes require opts.Push).
func Sync(ctx context.Context, store *Store, opts SyncOptions) (SyncResult, error) {
	res := SyncResult{
		Project: opts.Project,
		Repo:    opts.Repo,
		DryRun:  opts.DryRun,
	}
	if err := ValidateProjectName(opts.Project); err != nil {
		res.Status = "error"
		res.Error = err.Error()
		return res, err
	}
	if opts.Repo == "" {
		res.Status = "offline_skipped"
		res.Error = "no GitHub repository configured or detected"
		if opts.AllowOffline {
			return res, nil
		}
		return res, errors.New(res.Error)
	}

	ttl := opts.TTL
	if ttl <= 0 {
		ttl = DefaultSyncTTL
	}
	if !opts.Force && !opts.Push {
		if meta, err := store.ReadSyncMeta(opts.Project); err == nil && meta != nil && meta.LastStatus == "synced" {
			if time.Since(meta.SyncedAt) < ttl {
				res.Status = "fresh_skipped"
				res.SyncedAt = meta.SyncedAt.UTC().Format(time.RFC3339)
				return res, nil
			}
		}
	}

	syncLock, err := acquireLock(store.SyncLockPath(opts.Project), opts.NonBlocking)
	if err != nil {
		if errors.Is(err, ErrLockBusy) {
			res.Status = "lock_busy"
			return res, nil
		}
		res.Status = "error"
		res.Error = err.Error()
		return res, err
	}
	defer syncLock.Release()

	runner := opts.Runner
	if runner == nil {
		runner = DefaultRunner
	}

	runCtx := ctx
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	out, err := runner.Run(runCtx, "gh", "issue", "list",
		"--repo", opts.Repo,
		"--state", "all",
		"--limit", "100",
		"--json", "number,title,state,labels,url,updatedAt,body",
	)
	if err != nil {
		res.Status = "offline_skipped"
		res.Error = sanitizeCommandErr(err, out)
		if !opts.DryRun {
			_ = store.WriteSyncMeta(SyncMeta{
				Project:    opts.Project,
				Repo:       opts.Repo,
				SyncedAt:   time.Now().UTC(),
				LastStatus: "offline_skipped",
				Error:      res.Error,
			})
		}
		if opts.AllowOffline {
			return res, nil
		}
		return res, fmt.Errorf("github sync failed: %s", res.Error)
	}

	var issues []ghIssuePayload
	if err := json.Unmarshal(extractJSONPayload(out), &issues); err != nil {
		res.Status = "error"
		res.Error = fmt.Sprintf("failed to parse gh issue list output: %v", err)
		return res, errors.New(res.Error)
	}

	projLock, err := acquireLock(store.ProjectLockPath(opts.Project), false)
	if err != nil {
		res.Status = "error"
		res.Error = err.Error()
		return res, err
	}
	defer projLock.Release()

	tasks, err := store.LoadProject(opts.Project)
	if err != nil {
		res.Status = "error"
		res.Error = err.Error()
		return res, err
	}

	byID := make(map[string]*Task, len(tasks))
	byGHNum := make(map[int]*Task)
	for _, t := range tasks {
		byID[t.ID] = t
		if t.GitHub != nil && t.GitHub.Number > 0 && (t.GitHub.Repo == "" || strings.EqualFold(t.GitHub.Repo, opts.Repo)) {
			byGHNum[t.GitHub.Number] = t
		}
	}

	now := time.Now().UTC()
	for _, iss := range issues {
		ghState := strings.ToLower(strings.TrimSpace(iss.State))
		labels := extractLabelNames(iss)

		if existing, ok := byGHNum[iss.Number]; ok {
			// Strict field ownership: GitHub owns title, labels, github.state/url/synced_at.
			// Local agentkit retains depends_on, files, complexity, ac_ids, knowledge_links, claimed_by, subtasks.
			changed := false
			if existing.Title != iss.Title && strings.TrimSpace(iss.Title) != "" {
				existing.Title = strings.TrimSpace(iss.Title)
				changed = true
			}
			if existing.GitHub == nil {
				existing.GitHub = &GitHubRef{Repo: opts.Repo, Number: iss.Number}
			}
			existing.GitHub.Repo = opts.Repo
			existing.GitHub.URL = iss.URL
			existing.GitHub.SyncedAt = &now
			if existing.GitHub.State != ghState {
				existing.GitHub.State = ghState
				changed = true
			}
			if !stringSlicesEqual(existing.Labels, labels) {
				existing.Labels = labels
				changed = true
			}
			if ghState == "closed" && existing.Status != StatusClosed {
				existing.Status = StatusClosed
				existing.ClosedAt = &now
				res.Closed++
				changed = true
			} else if ghState == "open" && existing.Status == StatusClosed {
				existing.Status = StatusOpen
				existing.ClosedAt = nil
				changed = true
			}
			if changed {
				existing.UpdatedAt = now
				res.Updated++
			}
			continue
		}

		// Do not import historical closed GitHub issues that were never tracked locally.
		if ghState != "open" {
			continue
		}

		newTask := buildTaskFromGitHub(opts.Project, opts.Repo, iss, labels, byID, now)
		tasks = append(tasks, newTask)
		byID[newTask.ID] = newTask
		byGHNum[iss.Number] = newTask
		res.Imported++
	}

	if opts.DryRun {
		res.Status = "dry_run"
		res.Messages = append(res.Messages, fmt.Sprintf("[dry-run] would import %d, update %d, close %d tasks in %s",
			res.Imported, res.Updated, res.Closed, opts.Project))
	} else {
		syncMeta := SyncMeta{
			Project:    opts.Project,
			Repo:       opts.Repo,
			SyncedAt:   now,
			LastStatus: "synced",
			IssueCount: len(issues),
		}
		if err := store.saveProjectLockedWithMeta(opts.Project, tasks, &syncMeta); err != nil {
			res.Status = "error"
			res.Error = err.Error()
			return res, err
		}
		res.Status = "synced"
		res.SyncedAt = now.Format(time.RFC3339)
	}

	// Explicit opt-in push: update single idempotent progress comment per linked epic with subtasks.
	if opts.Push {
		pushed, msgs, pushErr := pushProgressComments(runCtx, runner, opts.Repo, tasks, opts.DryRun)
		res.PushedComments = pushed
		res.Messages = append(res.Messages, msgs...)
		if pushErr != nil {
			res.Error = pushErr.Error()
			if !opts.AllowOffline {
				return res, pushErr
			}
		}
	}

	return res, nil
}

// ImportIssue fetches a single GitHub issue (e.g. "#42" or "owner/repo#42") and upserts it locally.
func ImportIssue(ctx context.Context, store *Store, project, repoRef, defaultRepo string, runner CommandRunner) (*Task, error) {
	repo, num, err := parseGitHubIssueRef(repoRef, defaultRepo)
	if err != nil {
		return nil, err
	}
	if project == "" {
		parts := strings.Split(repo, "/")
		if len(parts) == 2 {
			project = parts[1]
		}
	}
	if err := ValidateProjectName(project); err != nil {
		return nil, err
	}
	if runner == nil {
		runner = DefaultRunner
	}

	out, err := runner.Run(ctx, "gh", "issue", "view", strconv.Itoa(num),
		"--repo", repo,
		"--json", "number,title,state,labels,url,updatedAt,body",
	)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch GitHub issue %s#%d: %s", repo, num, sanitizeCommandErr(err, out))
	}

	var iss ghIssuePayload
	if err := json.Unmarshal(extractJSONPayload(out), &iss); err != nil {
		return nil, fmt.Errorf("failed to parse gh issue view output: %w", err)
	}

	lock, err := acquireLock(store.ProjectLockPath(project), false)
	if err != nil {
		return nil, err
	}
	defer lock.Release()

	tasks, err := store.LoadProject(project)
	if err != nil {
		return nil, err
	}

	byID := make(map[string]*Task, len(tasks))
	now := time.Now().UTC()
	labels := extractLabelNames(iss)

	for _, existing := range tasks {
		byID[existing.ID] = existing
		if existing.GitHub != nil && existing.GitHub.Number == iss.Number && strings.EqualFold(existing.GitHub.Repo, repo) {
			existing.Title = strings.TrimSpace(iss.Title)
			existing.Labels = labels
			existing.GitHub.URL = iss.URL
			existing.GitHub.State = strings.ToLower(iss.State)
			existing.GitHub.SyncedAt = &now
			existing.UpdatedAt = now
			if strings.EqualFold(iss.State, "closed") {
				existing.Status = StatusClosed
				existing.ClosedAt = &now
			}
			if err := store.saveProjectLocked(project, tasks); err != nil {
				return nil, err
			}
			return existing, nil
		}
	}

	created := buildTaskFromGitHub(project, repo, iss, labels, byID, now)
	if strings.EqualFold(iss.State, "closed") {
		created.Status = StatusClosed
		created.ClosedAt = &now
	}
	tasks = append(tasks, created)
	if err := store.saveProjectLocked(project, tasks); err != nil {
		return nil, err
	}
	return created, nil
}

// PromoteOptions configures promoting a local task to a GitHub issue.
type PromoteOptions struct {
	Project string
	TaskID  string
	Repo    string
	DryRun  bool
	Runner  CommandRunner
}

// PromoteResult captures the promoted GitHub issue binding.
type PromoteResult struct {
	TaskID  string `json:"task_id"`
	Repo    string `json:"repo"`
	Number  int    `json:"number,omitempty"`
	URL     string `json:"url,omitempty"`
	DryRun  bool   `json:"dry_run,omitempty"`
	Message string `json:"message,omitempty"`
}

var ghIssueURLNumRe = regexp.MustCompile(`/issues/(\d+)\s*$`)

// PromoteTask creates a GitHub issue from a local task and records its GitHubRef.
func PromoteTask(ctx context.Context, store *Store, opts PromoteOptions) (PromoteResult, error) {
	res := PromoteResult{
		TaskID: opts.TaskID,
		Repo:   opts.Repo,
		DryRun: opts.DryRun,
	}
	if err := ValidateProjectName(opts.Project); err != nil {
		return res, err
	}
	if opts.Repo == "" {
		return res, errors.New("target GitHub repo (--repo owner/repo) is required to promote a task")
	}
	runner := opts.Runner
	if runner == nil {
		runner = DefaultRunner
	}

	lock, err := acquireLock(store.ProjectLockPath(opts.Project), false)
	if err != nil {
		return res, err
	}
	defer lock.Release()

	tasks, err := store.LoadProject(opts.Project)
	if err != nil {
		return res, err
	}

	var target *Task
	for _, t := range tasks {
		if t.ID == opts.TaskID {
			target = t
			break
		}
	}
	if target == nil {
		return res, fmt.Errorf("task %q not found in project %q", opts.TaskID, opts.Project)
	}
	if target.GitHub != nil && target.GitHub.Number > 0 {
		return res, fmt.Errorf("task %q is already linked to GitHub issue %s#%d", target.ID, target.GitHub.Repo, target.GitHub.Number)
	}

	body := formatPromoteIssueBody(target)
	if opts.DryRun {
		res.Message = fmt.Sprintf("[dry-run] would create GitHub issue in %s for task %s (%q)", opts.Repo, target.ID, target.Title)
		return res, nil
	}

	out, err := runner.Run(ctx, "gh", "issue", "create",
		"--repo", opts.Repo,
		"--title", target.Title,
		"--body", body,
	)
	if err != nil {
		return res, fmt.Errorf("failed to create GitHub issue: %s", sanitizeCommandErr(err, out))
	}

	url := strings.TrimSpace(string(out))
	// Extract the last line in case gh emitted warnings before the URL.
	lines := strings.Split(url, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, "https://") || strings.HasPrefix(line, "http://") {
			url = line
			break
		}
	}
	num := 0
	if m := ghIssueURLNumRe.FindStringSubmatch(url); len(m) == 2 {
		num, _ = strconv.Atoi(m[1])
	}
	if num == 0 {
		return res, fmt.Errorf("created GitHub issue but could not parse issue number from output: %q", url)
	}

	now := time.Now().UTC()
	target.GitHub = &GitHubRef{
		Repo:     opts.Repo,
		Number:   num,
		URL:      url,
		State:    "open",
		SyncedAt: &now,
	}
	target.UpdatedAt = now
	if err := store.saveProjectLocked(opts.Project, tasks); err != nil {
		return res, err
	}

	res.Number = num
	res.URL = url
	res.Message = fmt.Sprintf("Promoted %s -> %s#%d (%s)", target.ID, opts.Repo, num, url)
	return res, nil
}

func pushProgressComments(ctx context.Context, runner CommandRunner, repo string, tasks []*Task, dryRun bool) (int, []string, error) {
	childrenByParent := make(map[string][]*Task)
	for _, t := range tasks {
		if t.ParentID != "" {
			childrenByParent[t.ParentID] = append(childrenByParent[t.ParentID], t)
		}
	}

	pushed := 0
	var msgs []string
	for _, epic := range tasks {
		if epic.GitHub == nil || epic.GitHub.Number <= 0 {
			continue
		}
		children := childrenByParent[epic.ID]
		if len(children) == 0 {
			continue
		}
		commentBody := formatProgressComment(epic, children)
		if dryRun {
			msgs = append(msgs, fmt.Sprintf("[dry-run] would update progress comment on %s#%d (%d subtasks)", repo, epic.GitHub.Number, len(children)))
			pushed++
			continue
		}

		// Check existing comments for our idempotent marker (up to 100 comments in one page).
		listEndpoint := fmt.Sprintf("repos/%s/issues/%d/comments?per_page=100", repo, epic.GitHub.Number)
		postEndpoint := fmt.Sprintf("repos/%s/issues/%d/comments", repo, epic.GitHub.Number)
		out, err := runner.Run(ctx, "gh", "api", listEndpoint)
		if err != nil {
			return pushed, msgs, fmt.Errorf("failed to list comments on %s#%d: %s", repo, epic.GitHub.Number, sanitizeCommandErr(err, out))
		}
		var comments []ghCommentPayload
		if err := json.Unmarshal(extractJSONPayload(out), &comments); err != nil {
			return pushed, msgs, fmt.Errorf("failed to parse comments on %s#%d: %w", repo, epic.GitHub.Number, err)
		}

		var existingCommentID int64
		for _, c := range comments {
			if strings.Contains(c.Body, progressMarkerBegin) {
				existingCommentID = c.ID
				break
			}
		}

		if existingCommentID > 0 {
			patchEndpoint := fmt.Sprintf("repos/%s/issues/comments/%d", repo, existingCommentID)
			if pOut, pErr := runner.Run(ctx, "gh", "api", "--method", "PATCH", patchEndpoint, "-f", "body="+commentBody); pErr != nil {
				return pushed, msgs, fmt.Errorf("failed to update progress comment on %s#%d: %s", repo, epic.GitHub.Number, sanitizeCommandErr(pErr, pOut))
			}
			msgs = append(msgs, fmt.Sprintf("Updated progress comment on %s#%d", repo, epic.GitHub.Number))
		} else {
			if pOut, pErr := runner.Run(ctx, "gh", "api", "--method", "POST", postEndpoint, "-f", "body="+commentBody); pErr != nil {
				return pushed, msgs, fmt.Errorf("failed to create progress comment on %s#%d: %s", repo, epic.GitHub.Number, sanitizeCommandErr(pErr, pOut))
			}
			msgs = append(msgs, fmt.Sprintf("Posted progress comment on %s#%d", repo, epic.GitHub.Number))
		}
		pushed++
	}
	return pushed, msgs, nil
}

func formatProgressComment(epic *Task, children []*Task) string {
	ordered := make([]*Task, len(children))
	copy(ordered, children)
	sortTasksDeterministic(ordered)

	doneCount := 0
	for _, c := range ordered {
		if c.Status.IsTerminal() {
			doneCount++
		}
	}

	var sb strings.Builder
	sb.WriteString(progressMarkerBegin + "\n")
	sb.WriteString(fmt.Sprintf("### AgentKit Execution Progress (`%s`: %d/%d complete)\n\n", epic.ID, doneCount, len(ordered)))
	for _, c := range ordered {
		box := " "
		if c.Status.IsTerminal() {
			box = "x"
		}
		extra := fmt.Sprintf("`%s` [%s] (%s)", c.ID, c.Complexity, c.Status)
		if c.CommitSHA != "" {
			sha := c.CommitSHA
			if len(sha) > 7 {
				sha = sha[:7]
			}
			extra += fmt.Sprintf(" commit `%s`", sha)
		}
		sb.WriteString(fmt.Sprintf("- [%s] %s — %s\n", box, extra, c.Title))
	}
	sb.WriteString("\n" + progressMarkerEnd)
	return sb.String()
}

func formatPromoteIssueBody(t *Task) string {
	var sb strings.Builder
	if t.Description != "" {
		sb.WriteString(t.Description + "\n\n")
	}
	sb.WriteString("### AgentKit Task Metadata\n")
	sb.WriteString(fmt.Sprintf("- **Task ID**: `%s`\n", t.ID))
	sb.WriteString(fmt.Sprintf("- **Complexity**: `%s`\n", t.Complexity))
	sb.WriteString(fmt.Sprintf("- **Priority**: `P%d`\n", t.Priority))
	if len(t.ACIDs) > 0 {
		sb.WriteString(fmt.Sprintf("- **Acceptance Criteria**: %s\n", strings.Join(t.ACIDs, ", ")))
	}
	if len(t.Files) > 0 {
		sb.WriteString(fmt.Sprintf("- **Scoped Files**: `%s`\n", strings.Join(t.Files, "`, `")))
	}
	if len(t.KnowledgeLinks) > 0 {
		sb.WriteString(fmt.Sprintf("- **Knowledge Refs**: %s\n", strings.Join(t.KnowledgeLinks, ", ")))
	}
	return sb.String()
}

func buildTaskFromGitHub(project, repo string, iss ghIssuePayload, labels []string, existing map[string]*Task, now time.Time) *Task {
	taskType := TypeTask
	complexity := ComplexityMed
	priority := 2

	for _, lbl := range labels {
		lower := strings.ToLower(lbl)
		switch {
		case lower == "bug":
			taskType = TypeBug
		case lower == "epic":
			taskType = TypeEpic
		case lower == "feature" || lower == "enhancement":
			taskType = TypeFeature
		case lower == "chore" || lower == "governance-sync":
			taskType = TypeChore
		case lower == "complexity:low":
			complexity = ComplexityLow
		case lower == "complexity:med" || lower == "complexity:medium":
			complexity = ComplexityMed
		case lower == "complexity:high":
			complexity = ComplexityHigh
		case lower == "priority:0" || lower == "p0" || lower == "critical":
			priority = 0
		case lower == "priority:1" || lower == "p1" || lower == "high":
			priority = 1
		case lower == "priority:2" || lower == "p2":
			priority = 2
		case lower == "priority:3" || lower == "p3" || lower == "low":
			priority = 3
		}
	}

	syncedAt := now
	t := &Task{
		ID:          GenerateID(project, fmt.Sprintf("gh-%d-%s", iss.Number, iss.Title), existing),
		Project:     project,
		Title:       strings.TrimSpace(iss.Title),
		Description: truncateString(strings.TrimSpace(iss.Body), 1000),
		Type:        taskType,
		Status:      StatusOpen,
		Priority:    priority,
		Complexity:  complexity,
		Labels:      labels,
		GitHub: &GitHubRef{
			Repo:     repo,
			Number:   iss.Number,
			URL:      iss.URL,
			State:    strings.ToLower(strings.TrimSpace(iss.State)),
			SyncedAt: &syncedAt,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	return t
}

func parseGitHubIssueRef(ref, defaultRepo string) (string, int, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return "", 0, errors.New("GitHub issue reference cannot be empty")
	}
	trimmed = strings.TrimPrefix(trimmed, "github:")
	if strings.HasPrefix(trimmed, "#") {
		if defaultRepo == "" {
			return "", 0, fmt.Errorf("short issue ref %q requires --repo or a GitHub origin remote", ref)
		}
		num, err := strconv.Atoi(strings.TrimPrefix(trimmed, "#"))
		if err != nil || num <= 0 {
			return "", 0, fmt.Errorf("invalid issue number in %q", ref)
		}
		return defaultRepo, num, nil
	}
	parts := strings.SplitN(trimmed, "#", 2)
	if len(parts) != 2 || !strings.Contains(parts[0], "/") {
		return "", 0, fmt.Errorf("invalid GitHub issue reference %q: expected owner/repo#123 or #123", ref)
	}
	num, err := strconv.Atoi(parts[1])
	if err != nil || num <= 0 {
		return "", 0, fmt.Errorf("invalid issue number in %q", ref)
	}
	return parts[0], num, nil
}

func extractLabelNames(iss ghIssuePayload) []string {
	if len(iss.Labels) == 0 {
		return nil
	}
	out := make([]string, 0, len(iss.Labels))
	for _, l := range iss.Labels {
		if n := strings.TrimSpace(l.Name); n != "" {
			out = append(out, n)
		}
	}
	return dedupeTrimmed(out)
}

func extractJSONPayload(raw []byte) []byte {
	trimmed := bytes.TrimSpace(raw)
	for i, b := range trimmed {
		if b == '[' || b == '{' {
			return trimmed[i:]
		}
	}
	return trimmed
}

func sanitizeCommandErr(err error, out []byte) string {
	text := strings.TrimSpace(string(out))
	if text == "" {
		return err.Error()
	}
	if len(text) > 240 {
		text = text[:240] + "..."
	}
	return text
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
