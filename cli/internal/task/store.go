package task

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Cooper-Wallace/agentkit/cli/internal/vault"
)

// Store manages per-project JSONL task files and generated Obsidian Markdown views inside AgentVault.
type Store struct {
	VaultPath string
}

// NewStore resolves the AgentVault path and returns a Store.
func NewStore(vaultPath string) *Store {
	return &Store{
		VaultPath: vault.ResolveVaultPath(vaultPath),
	}
}

// TasksDir returns AgentVault/Tasks.
func (s *Store) TasksDir() string {
	return filepath.Join(s.VaultPath, "Tasks")
}

// ArchiveDir returns AgentVault/Tasks/archive.
func (s *Store) ArchiveDir() string {
	return filepath.Join(s.TasksDir(), "archive")
}

// ProjectJSONLPath returns AgentVault/Tasks/<project>.jsonl.
func (s *Store) ProjectJSONLPath(project string) string {
	return filepath.Join(s.TasksDir(), project+".jsonl")
}

// ProjectArchivePath returns AgentVault/Tasks/archive/<project>.jsonl.
func (s *Store) ProjectArchivePath(project string) string {
	return filepath.Join(s.ArchiveDir(), project+".jsonl")
}

// ProjectMarkdownPath returns AgentVault/Tasks/<project>.md.
func (s *Store) ProjectMarkdownPath(project string) string {
	return filepath.Join(s.TasksDir(), project+".md")
}

// IndexMarkdownPath returns AgentVault/Tasks/Index.md.
func (s *Store) IndexMarkdownPath() string {
	return filepath.Join(s.TasksDir(), "Index.md")
}

// SyncMetaPath returns AgentVault/Tasks/.<project>.sync.json.
func (s *Store) SyncMetaPath(project string) string {
	return filepath.Join(s.TasksDir(), "."+project+".sync.json")
}

// ProjectLockPath returns AgentVault/Tasks/.<project>.lock.
func (s *Store) ProjectLockPath(project string) string {
	return filepath.Join(s.TasksDir(), "."+project+".lock")
}

// SyncLockPath returns AgentVault/Tasks/.<project>.sync.lock.
func (s *Store) SyncLockPath(project string) string {
	return filepath.Join(s.TasksDir(), "."+project+".sync.lock")
}

// EnsureDirs ensures AgentVault/Tasks and Tasks/archive exist.
func (s *Store) EnsureDirs() error {
	if err := os.MkdirAll(s.TasksDir(), 0755); err != nil {
		return err
	}
	return os.MkdirAll(s.ArchiveDir(), 0755)
}

// ListProjects returns sorted project names that have a .jsonl store in AgentVault/Tasks.
func (s *Store) ListProjects() ([]string, error) {
	entries, err := os.ReadDir(s.TasksDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var projects []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		projects = append(projects, strings.TrimSuffix(name, ".jsonl"))
	}
	sort.Strings(projects)
	return projects, nil
}

// LoadProject reads and parses AgentVault/Tasks/<project>.jsonl.
// Returns an empty slice when the file does not exist yet.
func (s *Store) LoadProject(project string) ([]*Task, error) {
	if err := ValidateProjectName(project); err != nil {
		return nil, err
	}
	return loadJSONLFile(s.ProjectJSONLPath(project))
}

// LoadArchive reads AgentVault/Tasks/archive/<project>.jsonl.
func (s *Store) LoadArchive(project string) ([]*Task, error) {
	if err := ValidateProjectName(project); err != nil {
		return nil, err
	}
	return loadJSONLFile(s.ProjectArchivePath(project))
}

func loadJSONLFile(path string) ([]*Task, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []*Task{}, nil
		}
		return nil, fmt.Errorf("failed to read task store %s: %w", path, err)
	}

	var tasks []*Task
	scanner := bufio.NewScanner(bytes.NewReader(data))
	// Support large descriptions/notes up to 4MB per line.
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var t Task
		if err := json.Unmarshal([]byte(line), &t); err != nil {
			return nil, fmt.Errorf("corrupted task JSONL at %s:%d: %w", path, lineNum, err)
		}
		tasks = append(tasks, &t)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to scan task store %s: %w", path, err)
	}
	sortTasksDeterministic(tasks)
	return tasks, nil
}

// SaveProjectLocked atomically persists tasks to JSONL in deterministic order and refreshes Markdown views.
// Caller must already hold the project lock.
func (s *Store) saveProjectLocked(project string, tasks []*Task) error {
	return s.saveProjectLockedWithMeta(project, tasks, nil)
}

// saveProjectLockedWithMeta atomically persists tasks to JSONL, optionally updates SyncMeta,
// and renders fresh Markdown + Index views using the latest SyncMeta.
// Caller must already hold the project lock.
func (s *Store) saveProjectLockedWithMeta(project string, tasks []*Task, meta *SyncMeta) error {
	if err := ValidateProjectName(project); err != nil {
		return err
	}
	if err := ValidateGraph(tasks); err != nil {
		return err
	}
	if err := s.EnsureDirs(); err != nil {
		return err
	}

	if err := writeJSONLAtomic(s.ProjectJSONLPath(project), tasks); err != nil {
		return err
	}

	if meta != nil {
		_ = s.WriteSyncMeta(*meta)
	} else {
		meta, _ = s.ReadSyncMeta(project)
	}
	md := RenderProjectMarkdown(project, tasks, meta)
	if err := writeFileAtomic(s.ProjectMarkdownPath(project), []byte(md)); err != nil {
		return err
	}

	_ = s.refreshIndexLocked(project, tasks)
	return nil
}

func (s *Store) refreshIndexLocked(updatedProject string, updatedTasks []*Task) error {
	idxLock, err := acquireLock(filepath.Join(s.TasksDir(), ".index.lock"), false)
	if err != nil {
		return err
	}
	defer idxLock.Release()

	projects, err := s.ListProjects()
	if err != nil {
		return err
	}
	all := make(map[string][]*Task, len(projects)+1)
	for _, p := range projects {
		if p == updatedProject {
			all[p] = updatedTasks
			continue
		}
		if loaded, lErr := s.LoadProject(p); lErr == nil {
			all[p] = loaded
		}
	}
	all[updatedProject] = updatedTasks
	idxMD := RenderIndexMarkdown(all)
	return writeFileAtomic(s.IndexMarkdownPath(), []byte(idxMD))
}

// SaveProject acquires the project lock and saves tasks + Markdown views atomically.
func (s *Store) SaveProject(project string, tasks []*Task) error {
	if err := ValidateProjectName(project); err != nil {
		return err
	}
	lock, err := acquireLock(s.ProjectLockPath(project), false)
	if err != nil {
		return err
	}
	defer lock.Release()
	return s.saveProjectLocked(project, tasks)
}

func writeJSONLAtomic(targetPath string, tasks []*Task) error {
	ordered := make([]*Task, len(tasks))
	copy(ordered, tasks)
	sortTasksDeterministic(ordered)

	var buf bytes.Buffer
	for _, t := range ordered {
		line, err := json.Marshal(t)
		if err != nil {
			return fmt.Errorf("failed to marshal task %q: %w", t.ID, err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return writeFileAtomic(targetPath, buf.Bytes())
}

func writeFileAtomic(targetPath string, content []byte) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-agentkit-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0644); err != nil {
		return err
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ReadSyncMeta reads lightweight sync TTL metadata for a project.
func (s *Store) ReadSyncMeta(project string) (*SyncMeta, error) {
	if err := ValidateProjectName(project); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(s.SyncMetaPath(project))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var meta SyncMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

// WriteSyncMeta atomically records per-project sync TTL state.
func (s *Store) WriteSyncMeta(meta SyncMeta) error {
	if err := ValidateProjectName(meta.Project); err != nil {
		return err
	}
	if err := s.EnsureDirs(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.SyncMetaPath(meta.Project), append(data, '\n'))
}

// AddTask inserts a new validated task with a collision-free hash ID into the project store.
func (s *Store) AddTask(t *Task) (*Task, []FileConflict, error) {
	if t == nil {
		return nil, nil, errors.New("task cannot be nil")
	}
	if err := ValidateProjectName(t.Project); err != nil {
		return nil, nil, err
	}

	lock, err := acquireLock(s.ProjectLockPath(t.Project), false)
	if err != nil {
		return nil, nil, err
	}
	defer lock.Release()

	tasks, err := s.LoadProject(t.Project)
	if err != nil {
		return nil, nil, err
	}

	existing := make(map[string]*Task, len(tasks))
	for _, item := range tasks {
		existing[item.ID] = item
	}

	clone := *t
	if strings.TrimSpace(clone.ID) == "" {
		clone.ID = GenerateID(clone.Project, clone.Title, existing)
	}
	if clone.Priority == 0 && t.Priority == 0 {
		// Priority 0 is valid (critical); caller sets default 2 when flag omitted.
	}
	if err := clone.NormalizeAndValidate(); err != nil {
		return nil, nil, err
	}

	if _, dup := existing[clone.ID]; dup {
		return nil, nil, fmt.Errorf("task with ID %q already exists", clone.ID)
	}

	conflicts := CheckFileOverlaps(clone.Files, tasks, clone.ID)
	tasks = append(tasks, &clone)
	if err := s.saveProjectLocked(clone.Project, tasks); err != nil {
		return nil, nil, err
	}
	return &clone, conflicts, nil
}

// GetTask retrieves a single task by ID within a project.
func (s *Store) GetTask(project, id string) (*Task, error) {
	tasks, err := s.LoadProject(project)
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		if t.ID == id {
			return t, nil
		}
	}
	return nil, fmt.Errorf("task %q not found in project %q", id, project)
}

// ClaimOptions controls atomic task claiming.
type ClaimOptions struct {
	ClaimedBy   string
	Branch      string
	Files       []string
	Force       bool
	StrictFiles bool
}

// ClaimTask transitions an open or blocked task to claimed and checks for disjoint-file overlaps.
func (s *Store) ClaimTask(project, id string, opts ClaimOptions) (*Task, []FileConflict, error) {
	if err := ValidateProjectName(project); err != nil {
		return nil, nil, err
	}
	lock, err := acquireLock(s.ProjectLockPath(project), false)
	if err != nil {
		return nil, nil, err
	}
	defer lock.Release()

	tasks, err := s.LoadProject(project)
	if err != nil {
		return nil, nil, err
	}

	var target *Task
	for _, t := range tasks {
		if t.ID == id {
			target = t
			break
		}
	}
	if target == nil {
		return nil, nil, fmt.Errorf("task %q not found in project %q", id, project)
	}
	if target.Status.IsTerminal() && !opts.Force {
		return nil, nil, fmt.Errorf("task %q is already %s (use --force to reclaim)", id, target.Status)
	}
	if target.Status == StatusClaimed && !opts.Force && target.ClaimedBy != "" && target.ClaimedBy != strings.TrimSpace(opts.ClaimedBy) {
		return nil, nil, fmt.Errorf("task %q is already claimed by %q (use --force to override)", id, target.ClaimedBy)
	}

	if len(opts.Files) > 0 {
		target.Files = dedupeNormalizedPaths(append(target.Files, opts.Files...))
	}
	conflicts := CheckFileOverlaps(target.Files, tasks, target.ID)
	if len(conflicts) > 0 && opts.StrictFiles && !opts.Force {
		return nil, conflicts, fmt.Errorf("cannot claim %q: overlapping files with active claimed task %q (%s <-> %s)",
			id, conflicts[0].TaskID, conflicts[0].CandidateFile, conflicts[0].ConflictingRef)
	}

	target.Status = StatusClaimed
	if opts.ClaimedBy != "" {
		target.ClaimedBy = strings.TrimSpace(opts.ClaimedBy)
	} else if target.ClaimedBy == "" {
		target.ClaimedBy = "agent"
	}
	if opts.Branch != "" {
		target.Branch = strings.TrimSpace(opts.Branch)
	}
	target.UpdatedAt = time.Now().UTC()
	target.ClosedAt = nil

	if err := s.saveProjectLocked(project, tasks); err != nil {
		return nil, nil, err
	}
	return target, conflicts, nil
}

// DoneOptions captures completion metadata for a task.
type DoneOptions struct {
	CommitSHA string
	PRURL     string
	Note      string
	Author    string
}

// CompleteTask marks a task as done, records commit/PR metadata, and returns newly unblocked ready tasks.
func (s *Store) CompleteTask(project, id string, opts DoneOptions) (*Task, []*Task, error) {
	if err := ValidateProjectName(project); err != nil {
		return nil, nil, err
	}
	lock, err := acquireLock(s.ProjectLockPath(project), false)
	if err != nil {
		return nil, nil, err
	}
	defer lock.Release()

	tasks, err := s.LoadProject(project)
	if err != nil {
		return nil, nil, err
	}

	var target *Task
	for _, t := range tasks {
		if t.ID == id {
			target = t
			break
		}
	}
	if target == nil {
		return nil, nil, fmt.Errorf("task %q not found in project %q", id, project)
	}

	now := time.Now().UTC()
	target.Status = StatusDone
	if opts.CommitSHA != "" {
		target.CommitSHA = strings.TrimSpace(opts.CommitSHA)
	}
	if opts.PRURL != "" {
		target.PRURL = strings.TrimSpace(opts.PRURL)
	}
	if strings.TrimSpace(opts.Note) != "" {
		target.Notes = append(target.Notes, Note{
			Author:    opts.Author,
			Body:      strings.TrimSpace(opts.Note),
			CreatedAt: now,
		})
	}
	target.UpdatedAt = now
	target.ClosedAt = &now

	if err := s.saveProjectLocked(project, tasks); err != nil {
		return nil, nil, err
	}

	// Identify tasks directly unblocked by completing id
	ready := ReadyTasks(tasks)
	var unblocked []*Task
	for _, r := range ready {
		for _, dep := range r.DependsOn {
			if dep == id {
				unblocked = append(unblocked, r)
				break
			}
		}
	}
	return target, unblocked, nil
}

// UpdateOptions carries mutable fields for updating an existing task.
type UpdateOptions struct {
	Title          *string
	Description    *string
	Status         *Status
	Type           *TaskType
	Priority       *int
	Complexity     *Complexity
	ParentID       *string
	Files          []string
	ReplaceFiles   bool
	ACIDs          []string
	KnowledgeLinks []string
	Labels         []string
	Branch         *string
	PRURL          *string
	CommitSHA      *string
}

// UpdateTask applies partial updates to a task node atomically.
func (s *Store) UpdateTask(project, id string, opts UpdateOptions) (*Task, error) {
	if err := ValidateProjectName(project); err != nil {
		return nil, err
	}
	lock, err := acquireLock(s.ProjectLockPath(project), false)
	if err != nil {
		return nil, err
	}
	defer lock.Release()

	tasks, err := s.LoadProject(project)
	if err != nil {
		return nil, err
	}

	var target *Task
	for _, t := range tasks {
		if t.ID == id {
			target = t
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("task %q not found in project %q", id, project)
	}

	if opts.Title != nil {
		target.Title = *opts.Title
	}
	if opts.Description != nil {
		target.Description = *opts.Description
	}
	if opts.Status != nil {
		target.Status = *opts.Status
	}
	if opts.Type != nil {
		target.Type = *opts.Type
	}
	if opts.Priority != nil {
		target.Priority = *opts.Priority
	}
	if opts.Complexity != nil {
		target.Complexity = *opts.Complexity
	}
	if opts.ParentID != nil {
		target.ParentID = *opts.ParentID
	}
	if len(opts.Files) > 0 || opts.ReplaceFiles {
		if opts.ReplaceFiles {
			target.Files = opts.Files
		} else {
			target.Files = append(target.Files, opts.Files...)
		}
	}
	if len(opts.ACIDs) > 0 {
		target.ACIDs = append(target.ACIDs, opts.ACIDs...)
	}
	if len(opts.KnowledgeLinks) > 0 {
		target.KnowledgeLinks = append(target.KnowledgeLinks, opts.KnowledgeLinks...)
	}
	if len(opts.Labels) > 0 {
		target.Labels = append(target.Labels, opts.Labels...)
	}
	if opts.Branch != nil {
		target.Branch = *opts.Branch
	}
	if opts.PRURL != nil {
		target.PRURL = *opts.PRURL
	}
	if opts.CommitSHA != nil {
		target.CommitSHA = *opts.CommitSHA
	}

	target.UpdatedAt = time.Now().UTC()
	if err := target.NormalizeAndValidate(); err != nil {
		return nil, err
	}
	if err := s.saveProjectLocked(project, tasks); err != nil {
		return nil, err
	}
	return target, nil
}

// ModifyDependency adds or removes a dependency edge and validates cycle-freedom.
func (s *Store) ModifyDependency(project, id, dependsOnID string, remove bool) (*Task, error) {
	if err := ValidateProjectName(project); err != nil {
		return nil, err
	}
	dependsOnID = strings.TrimSpace(dependsOnID)
	if dependsOnID == "" {
		return nil, errors.New("dependency ID cannot be empty")
	}
	if id == dependsOnID {
		return nil, fmt.Errorf("self-dependency not permitted on task %q", id)
	}

	lock, err := acquireLock(s.ProjectLockPath(project), false)
	if err != nil {
		return nil, err
	}
	defer lock.Release()

	tasks, err := s.LoadProject(project)
	if err != nil {
		return nil, err
	}

	var target *Task
	for _, t := range tasks {
		if t.ID == id {
			target = t
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("task %q not found in project %q", id, project)
	}

	if remove {
		var kept []string
		for _, dep := range target.DependsOn {
			if dep != dependsOnID {
				kept = append(kept, dep)
			}
		}
		target.DependsOn = kept
	} else {
		target.DependsOn = dedupeTrimmed(append(target.DependsOn, dependsOnID))
	}
	target.UpdatedAt = time.Now().UTC()

	if err := s.saveProjectLocked(project, tasks); err != nil {
		return nil, err
	}
	return target, nil
}

// AddNote appends a timestamped note to a task.
func (s *Store) AddNote(project, id, author, body string) (*Task, error) {
	if strings.TrimSpace(body) == "" {
		return nil, errors.New("note body cannot be empty")
	}
	if err := ValidateProjectName(project); err != nil {
		return nil, err
	}
	lock, err := acquireLock(s.ProjectLockPath(project), false)
	if err != nil {
		return nil, err
	}
	defer lock.Release()

	tasks, err := s.LoadProject(project)
	if err != nil {
		return nil, err
	}

	var target *Task
	for _, t := range tasks {
		if t.ID == id {
			target = t
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("task %q not found in project %q", id, project)
	}

	now := time.Now().UTC()
	target.Notes = append(target.Notes, Note{
		Author:    strings.TrimSpace(author),
		Body:      strings.TrimSpace(body),
		CreatedAt: now,
	})
	target.UpdatedAt = now

	if err := s.saveProjectLocked(project, tasks); err != nil {
		return nil, err
	}
	return target, nil
}

// CompactResult reports archived and retained task counts.
type CompactResult struct {
	Project     string   `json:"project"`
	ArchivedIDs []string `json:"archived_ids"`
	Retained    int      `json:"retained_count"`
	DryRun      bool     `json:"dry_run,omitempty"`
	ArchivePath string   `json:"archive_path"`
}

// Compact moves terminal (done/closed) tasks older than olderThan into Tasks/archive/<project>.jsonl,
// preserving any task still referenced as a dependency or parent by an active task.
func (s *Store) Compact(project string, olderThan time.Duration, dryRun bool) (CompactResult, error) {
	res := CompactResult{
		Project:     project,
		DryRun:      dryRun,
		ArchivePath: s.ProjectArchivePath(project),
	}
	if err := ValidateProjectName(project); err != nil {
		return res, err
	}

	lock, err := acquireLock(s.ProjectLockPath(project), false)
	if err != nil {
		return res, err
	}
	defer lock.Release()

	tasks, err := s.LoadProject(project)
	if err != nil {
		return res, err
	}

	cutoff := time.Now().UTC().Add(-olderThan)

	// First pass: mark non-terminal tasks and anything still referenced by them as retained.
	retainedSet := make(map[string]bool)
	for _, t := range tasks {
		if !t.Status.IsTerminal() {
			retainedSet[t.ID] = true
		} else {
			ts := t.UpdatedAt
			if t.ClosedAt != nil {
				ts = *t.ClosedAt
			}
			if olderThan > 0 && ts.After(cutoff) {
				retainedSet[t.ID] = true
			}
		}
	}
	// Preserve terminal prerequisites/parents still referenced by retained tasks so ValidateGraph stays clean.
	changed := true
	for changed {
		changed = false
		for _, t := range tasks {
			if !retainedSet[t.ID] {
				continue
			}
			if t.ParentID != "" && !IsExternalRef(t.ParentID) && !retainedSet[t.ParentID] {
				retainedSet[t.ParentID] = true
				changed = true
			}
			for _, dep := range t.DependsOn {
				if !IsExternalRef(dep) && !retainedSet[dep] {
					retainedSet[dep] = true
					changed = true
				}
			}
		}
	}

	var kept []*Task
	var toArchive []*Task
	for _, t := range tasks {
		if retainedSet[t.ID] {
			kept = append(kept, t)
		} else {
			toArchive = append(toArchive, t)
			res.ArchivedIDs = append(res.ArchivedIDs, t.ID)
		}
	}
	res.Retained = len(kept)

	if dryRun || len(toArchive) == 0 {
		return res, nil
	}

	existingArchive, err := s.LoadArchive(project)
	if err != nil {
		return res, err
	}
	mergedArchive := make(map[string]*Task, len(existingArchive)+len(toArchive))
	for _, t := range existingArchive {
		mergedArchive[t.ID] = t
	}
	for _, t := range toArchive {
		mergedArchive[t.ID] = t
	}
	var archiveSlice []*Task
	for _, t := range mergedArchive {
		archiveSlice = append(archiveSlice, t)
	}

	if err := s.EnsureDirs(); err != nil {
		return res, err
	}
	if err := writeJSONLAtomic(s.ProjectArchivePath(project), archiveSlice); err != nil {
		return res, err
	}
	if err := s.saveProjectLocked(project, kept); err != nil {
		return res, err
	}
	return res, nil
}

// RepoContext summarizes the Git workspace project and GitHub owner/repo.
type RepoContext struct {
	IsGitRepo  bool
	RootDir    string
	Project    string
	GitHubRepo string
}

var (
	githubHTTPSRe = regexp.MustCompile(`github\.com[:/]([^/\s]+)/([^/\s]+?)(?:\.git)?/?$`)
)

// ParseGitHubRepoFromRemote extracts "owner/repo" from a GitHub HTTPS or SSH remote URL.
func ParseGitHubRepoFromRemote(remoteURL string) string {
	trimmed := strings.TrimSpace(remoteURL)
	if trimmed == "" {
		return ""
	}
	m := githubHTTPSRe.FindStringSubmatch(trimmed)
	if len(m) == 3 {
		return m[1] + "/" + m[2]
	}
	return ""
}

// DetectRepoContext inspects dir to infer whether it is a Git repository, its project name,
// and its GitHub "owner/repo" slug (if origin points to GitHub).
func DetectRepoContext(dir string) RepoContext {
	if strings.TrimSpace(dir) == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return RepoContext{}
		}
		dir = cwd
	}
	absDir, err := filepath.Abs(dir)
	if err == nil {
		dir = absDir
	}

	ctx := RepoContext{
		Project: filepath.Base(dir),
	}

	topCmd := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel")
	topOut, err := topCmd.Output()
	if err != nil {
		return ctx
	}
	ctx.IsGitRepo = true
	ctx.RootDir = strings.TrimSpace(string(topOut))
	if ctx.RootDir != "" {
		ctx.Project = filepath.Base(ctx.RootDir)
	}

	remCmd := exec.Command("git", "-C", dir, "remote", "get-url", "origin")
	if remOut, rErr := remCmd.Output(); rErr == nil {
		ctx.GitHubRepo = ParseGitHubRepoFromRemote(string(remOut))
		if ctx.GitHubRepo != "" {
			parts := strings.Split(ctx.GitHubRepo, "/")
			if len(parts) == 2 && parts[1] != "" {
				ctx.Project = parts[1]
			}
		}
	}

	return ctx
}
