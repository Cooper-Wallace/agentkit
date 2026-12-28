package task

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Status describes the lifecycle state of a task node.
type Status string

const (
	StatusOpen     Status = "open"
	StatusClaimed  Status = "claimed"
	StatusBlocked  Status = "blocked"
	StatusInReview Status = "in_review"
	StatusDone     Status = "done"
	StatusClosed   Status = "closed"
)

// TaskType classifies the granularity or nature of a task.
type TaskType string

const (
	TypeEpic    TaskType = "epic"
	TypeFeature TaskType = "feature"
	TypeBug     TaskType = "bug"
	TypeTask    TaskType = "task"
	TypeChore   TaskType = "chore"
)

// Complexity aligns with agentkit subagent complexity tiering.
type Complexity string

const (
	ComplexityLow  Complexity = "low"
	ComplexityMed  Complexity = "med"
	ComplexityHigh Complexity = "high"
)

// GitHubRef binds a task node to an external GitHub issue.
type GitHubRef struct {
	Repo     string     `json:"repo"`
	Number   int        `json:"number"`
	URL      string     `json:"url,omitempty"`
	State    string     `json:"state,omitempty"`
	SyncedAt *time.Time `json:"synced_at,omitempty"`
}

// Note records a timestamped commentary entry on a task.
type Note struct {
	Author    string    `json:"author,omitempty"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// Task represents a single agent-native issue/subtask node in a per-project JSONL DAG.
type Task struct {
	ID             string     `json:"id"`
	Project        string     `json:"project"`
	Title          string     `json:"title"`
	Description    string     `json:"description,omitempty"`
	Type           TaskType   `json:"type"`
	Status         Status     `json:"status"`
	Priority       int        `json:"priority"`
	Complexity     Complexity `json:"complexity"`
	ParentID       string     `json:"parent_id,omitempty"`
	DependsOn      []string   `json:"depends_on,omitempty"`
	Files          []string   `json:"files,omitempty"`
	ACIDs          []string   `json:"ac_ids,omitempty"`
	KnowledgeLinks []string   `json:"knowledge_links,omitempty"`
	Labels         []string   `json:"labels,omitempty"`
	GitHub         *GitHubRef `json:"github,omitempty"`
	ClaimedBy      string     `json:"claimed_by,omitempty"`
	Branch         string     `json:"branch,omitempty"`
	CommitSHA      string     `json:"commit_sha,omitempty"`
	PRURL          string     `json:"pr_url,omitempty"`
	Notes          []Note     `json:"notes,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	ClosedAt       *time.Time `json:"closed_at,omitempty"`
}

// SyncMeta records lightweight per-project GitHub sync TTL state outside the JSONL file.
type SyncMeta struct {
	Project    string    `json:"project"`
	Repo       string    `json:"repo,omitempty"`
	SyncedAt   time.Time `json:"synced_at"`
	LastStatus string    `json:"last_status"` // "synced", "offline_skipped", "error"
	IssueCount int       `json:"issue_count"`
	Error      string    `json:"error,omitempty"`
}

var validProjectRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// ValidateProjectName rejects empty names, slashes, and path traversal segments.
func ValidateProjectName(project string) error {
	trimmed := strings.TrimSpace(project)
	if trimmed == "" {
		return errors.New("project name cannot be empty")
	}
	if strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, `/\`) {
		return fmt.Errorf("invalid project name %q: must not contain path separators or '..'", project)
	}
	if !validProjectRe.MatchString(trimmed) {
		return fmt.Errorf("invalid project name %q: must start with alphanumeric and contain only [a-zA-Z0-9._-]", project)
	}
	return nil
}

// ValidateStatus checks whether s is a supported task status.
func ValidateStatus(s Status) error {
	switch s {
	case StatusOpen, StatusClaimed, StatusBlocked, StatusInReview, StatusDone, StatusClosed:
		return nil
	default:
		return fmt.Errorf("invalid status %q: must be open, claimed, blocked, in_review, done, or closed", s)
	}
}

// ValidateTaskType checks whether t is a supported task type.
func ValidateTaskType(t TaskType) error {
	switch t {
	case TypeEpic, TypeFeature, TypeBug, TypeTask, TypeChore:
		return nil
	default:
		return fmt.Errorf("invalid task type %q: must be epic, feature, bug, task, or chore", t)
	}
}

// ValidateComplexity checks whether c is a supported complexity tier.
func ValidateComplexity(c Complexity) error {
	switch c {
	case ComplexityLow, ComplexityMed, ComplexityHigh:
		return nil
	default:
		return fmt.Errorf("invalid complexity %q: must be low, med, or high", c)
	}
}

// IsTerminal reports whether the task status counts as resolved for dependency unblocking.
func (s Status) IsTerminal() bool {
	return s == StatusDone || s == StatusClosed
}

// NormalizeAndValidate applies sensible defaults and validates core task fields.
func (t *Task) NormalizeAndValidate() error {
	if t == nil {
		return errors.New("task cannot be nil")
	}
	t.ID = strings.TrimSpace(t.ID)
	t.Project = strings.TrimSpace(t.Project)
	t.Title = strings.TrimSpace(t.Title)
	t.Description = strings.TrimSpace(t.Description)
	t.ParentID = strings.TrimSpace(t.ParentID)
	t.ClaimedBy = strings.TrimSpace(t.ClaimedBy)
	t.Branch = strings.TrimSpace(t.Branch)
	t.CommitSHA = strings.TrimSpace(t.CommitSHA)
	t.PRURL = strings.TrimSpace(t.PRURL)

	if err := ValidateProjectName(t.Project); err != nil {
		return err
	}
	if t.Title == "" {
		return errors.New("task title cannot be empty")
	}
	if t.Type == "" {
		t.Type = TypeTask
	}
	if err := ValidateTaskType(t.Type); err != nil {
		return err
	}
	if t.Status == "" {
		t.Status = StatusOpen
	}
	if err := ValidateStatus(t.Status); err != nil {
		return err
	}
	if t.Complexity == "" {
		t.Complexity = ComplexityMed
	}
	if err := ValidateComplexity(t.Complexity); err != nil {
		return err
	}
	if t.Priority < 0 || t.Priority > 3 {
		return fmt.Errorf("invalid priority %d: must be between 0 (critical) and 3 (low)", t.Priority)
	}

	t.DependsOn = dedupeTrimmed(t.DependsOn)
	t.Files = dedupeNormalizedPaths(t.Files)
	t.ACIDs = dedupeTrimmed(t.ACIDs)
	t.KnowledgeLinks = dedupeTrimmed(t.KnowledgeLinks)
	t.Labels = dedupeTrimmed(t.Labels)

	for _, dep := range t.DependsOn {
		if dep == t.ID && t.ID != "" {
			return fmt.Errorf("self-dependency not permitted on task %q", t.ID)
		}
	}
	if t.ParentID != "" && t.ParentID == t.ID {
		return fmt.Errorf("task %q cannot be its own parent", t.ID)
	}

	now := time.Now().UTC()
	if t.CreatedAt.IsZero() {
		t.CreatedAt = now
	}
	if t.UpdatedAt.IsZero() {
		t.UpdatedAt = now
	}
	if t.Status.IsTerminal() && t.ClosedAt == nil {
		closed := now
		t.ClosedAt = &closed
	}
	if !t.Status.IsTerminal() {
		t.ClosedAt = nil
	}
	return nil
}

// GenerateID creates a collision-free hash ID prefixed with "ak-" (4 hex chars, expanding up to 8 on collision).
func GenerateID(project, title string, existing map[string]*Task) string {
	var nonce [8]byte
	_, _ = rand.Read(nonce[:])

	for attempt := 0; attempt < 32; attempt++ {
		h := sha256.New()
		h.Write([]byte(project))
		h.Write([]byte{0})
		h.Write([]byte(title))
		h.Write([]byte{0})
		h.Write([]byte(time.Now().UTC().Format(time.RFC3339Nano)))
		h.Write(nonce[:])
		h.Write([]byte{byte(attempt)})
		digest := hex.EncodeToString(h.Sum(nil))

		for _, length := range []int{4, 6, 8} {
			candidate := "ak-" + digest[:length]
			if existing == nil {
				return candidate
			}
			if _, exists := existing[candidate]; !exists {
				return candidate
			}
		}
	}

	// Deterministic fallback using full 12-char digest
	h := sha256.Sum256([]byte(fmt.Sprintf("%s:%s:%d", project, title, time.Now().UnixNano())))
	return "ak-" + hex.EncodeToString(h[:])[:12]
}

// IsExternalRef returns true when a dependency reference points to another project or GitHub issue
// (e.g. "repokit:ak-1a2b" or "github:Cooper-Wallace/repokit#62").
func IsExternalRef(ref string) bool {
	return strings.Contains(ref, ":") || strings.HasPrefix(ref, "#")
}

func dedupeTrimmed(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(items))
	var out []string
	for _, raw := range items {
		v := strings.TrimSpace(raw)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func dedupeNormalizedPaths(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(items))
	var out []string
	for _, raw := range items {
		v := normalizeRepoPath(raw)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func normalizeRepoPath(p string) string {
	v := strings.TrimSpace(p)
	if v == "" {
		return ""
	}
	v = strings.ReplaceAll(v, `\`, "/")
	for strings.HasPrefix(v, "./") {
		v = strings.TrimPrefix(v, "./")
	}
	v = strings.TrimPrefix(v, "/")
	v = strings.TrimSuffix(v, "/")
	return v
}
