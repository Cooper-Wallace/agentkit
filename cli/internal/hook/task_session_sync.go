package hook

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cooper-Wallace/agentkit/cli/internal/task"
	"github.com/Cooper-Wallace/agentkit/cli/internal/vault"
)

const defaultInlineSyncTimeout = 2 * time.Second

// Injectable seams for hermetic unit tests.
var (
	taskSyncDetectRepo  = task.DetectRepoContext
	taskSyncSpawnDetach = task.SpawnDetachedSync
	taskSyncRunner      task.CommandRunner
	taskSyncResolveBin  = resolveAgentkitBinary
)

type sessionStartPayload struct {
	WorkspacePaths       []string `json:"workspacePaths"`
	ParentConversationID string   `json:"parentConversationId"`
	IsSubagent           bool     `json:"isSubagent"`
	TranscriptPath       string   `json:"transcriptPath"`
}

type sessionStartResponse struct {
	Status      string               `json:"status,omitempty"`
	Message     string               `json:"message,omitempty"`
	InjectSteps []sessionInjectEntry `json:"injectSteps,omitempty"`
}

type sessionInjectEntry struct {
	SystemMessage sessionSystemMessage `json:"systemMessage"`
}

type sessionSystemMessage struct {
	SystemMessage string `json:"systemMessage"`
}

// TaskSessionSync implements the SessionStart hook for stale-while-revalidate task sync.
// It skips subagents and non-Git workspaces, enforces a 5m TTL debounce, attempts detached
// background refresh (decoupled from caffeine), and falls back to a bounded <=2s inline sync.
func TaskSessionSync(args []string, stdin io.Reader, stdout io.Writer) int {
	for _, a := range args {
		if a == "--dry-run" {
			writeJSONLine(stdout, sessionStartResponse{
				Status:  "dry-run",
				Message: "agentkit hook task-session-sync is operational",
			})
			return 0
		}
	}

	if bypass := strings.TrimSpace(os.Getenv("AGENTKIT_SKIP_TASK_SYNC")); bypass == "1" || strings.EqualFold(bypass, "true") {
		writeJSONLine(stdout, map[string]any{})
		return 0
	}

	var rawInput []byte
	if stdin != nil {
		rawInput, _ = io.ReadAll(stdin)
	}
	var payload sessionStartPayload
	if len(strings.TrimSpace(string(rawInput))) > 0 {
		_ = json.Unmarshal(rawInput, &payload)
	}

	// Never trigger sync from subagents to avoid multi-worker stampedes.
	if payload.IsSubagent || strings.TrimSpace(payload.ParentConversationID) != "" {
		writeJSONLine(stdout, map[string]any{})
		return 0
	}

	vaultPath := vault.ResolveVaultPath(os.Getenv("AGENTKIT_VAULT_PATH"))
	repos := resolveWorkspaceRepos(payload.WorkspacePaths, vaultPath, taskSyncDetectRepo)
	if len(repos) == 0 {
		writeJSONLine(stdout, map[string]any{})
		return 0
	}

	store := task.NewStore(vaultPath)
	ttl := parseDurationEnv("AGENTKIT_TASK_SYNC_TTL", task.DefaultSyncTTL)
	syncMode := strings.ToLower(strings.TrimSpace(os.Getenv("AGENTKIT_TASK_SYNC_MODE")))

	// Shared bounded deadline across all repos if inline fallback is triggered.
	inlineCtx, inlineCancel := context.WithTimeout(context.Background(), defaultInlineSyncTimeout)
	defer inlineCancel()

	var summaries []string
	for _, repoCtx := range repos {
		tasks, err := store.LoadProject(repoCtx.Project)
		if err != nil {
			// Safe degrade: never break SessionStart on unreadable task file.
			continue
		}

		stale := isSyncStale(store, repoCtx.Project, ttl)
		bgRefreshStarted := false
		inlineRefreshed := false

		if stale && repoCtx.GitHubRepo != "" {
			runInline := syncMode == "inline"
			if !runInline {
				binPath := taskSyncResolveBin()
				if binPath != "" {
					if spawnErr := taskSyncSpawnDetach(binPath, vaultPath, repoCtx.Project, repoCtx.GitHubRepo); spawnErr == nil {
						bgRefreshStarted = true
					} else {
						runInline = true
					}
				} else {
					runInline = true
				}
			}

			if runInline && inlineCtx.Err() == nil {
				remaining := defaultInlineSyncTimeout
				if dl, ok := inlineCtx.Deadline(); ok {
					remaining = time.Until(dl)
				}
				if remaining > 0 {
					syncRes, syncErr := task.Sync(inlineCtx, store, task.SyncOptions{
						Project:      repoCtx.Project,
						Repo:         repoCtx.GitHubRepo,
						TTL:          ttl,
						Timeout:      remaining,
						NonBlocking:  true,
						AllowOffline: true,
						Runner:       taskSyncRunner,
					})
					if syncErr == nil && syncRes.Status == "synced" {
						inlineRefreshed = true
						if reloaded, lErr := store.LoadProject(repoCtx.Project); lErr == nil {
							tasks = reloaded
						}
					}
				}
			}
		}

		if line := buildSessionTaskSummary(repoCtx.Project, tasks, bgRefreshStarted, inlineRefreshed); line != "" {
			summaries = append(summaries, line)
		}
	}

	if len(summaries) == 0 {
		writeJSONLine(stdout, map[string]any{})
		return 0
	}

	writeJSONLine(stdout, sessionStartResponse{
		InjectSteps: []sessionInjectEntry{
			{
				SystemMessage: sessionSystemMessage{
					SystemMessage: strings.Join(summaries, "\n"),
				},
			},
		},
	})
	return 0
}

// resolveWorkspaceRepos scans all workspacePaths (skipping AgentVault and non-Git directories)
// and returns deduplicated Git repositories in order.
func resolveWorkspaceRepos(workspacePaths []string, vaultPath string, detect func(string) task.RepoContext) []task.RepoContext {
	candidates := make([]string, 0, len(workspacePaths))
	for _, raw := range workspacePaths {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			candidates = append(candidates, trimmed)
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	seen := make(map[string]bool, len(candidates))
	var repos []task.RepoContext
	for _, ws := range candidates {
		if isSameOrSubPath(ws, vaultPath) {
			continue
		}
		repoCtx := detect(ws)
		if !repoCtx.IsGitRepo || repoCtx.Project == "" {
			continue
		}
		if err := task.ValidateProjectName(repoCtx.Project); err != nil {
			continue
		}
		if seen[repoCtx.Project] {
			continue
		}
		seen[repoCtx.Project] = true
		repos = append(repos, repoCtx)
	}
	return repos
}

func isSyncStale(store *task.Store, project string, ttl time.Duration) bool {
	meta, err := store.ReadSyncMeta(project)
	if err != nil || meta == nil || meta.SyncedAt.IsZero() {
		return true
	}
	return time.Since(meta.SyncedAt) >= ttl
}

func buildSessionTaskSummary(project string, tasks []*task.Task, bgRefreshStarted, inlineRefreshed bool) string {
	ready := task.ReadyTasks(tasks)
	claimedCount := 0
	for _, t := range tasks {
		if t != nil && t.Status == task.StatusClaimed {
			claimedCount++
		}
	}

	if len(ready) == 0 && claimedCount == 0 && !bgRefreshStarted {
		return ""
	}

	var parts []string
	parts = append(parts, fmt.Sprintf("[agentkit task] %s: %d ready, %d claimed", project, len(ready), claimedCount))
	if len(ready) > 0 {
		top := ready[0]
		ref := top.ID
		if top.GitHub != nil && top.GitHub.Number > 0 {
			ref = fmt.Sprintf("%s/#%d", top.ID, top.GitHub.Number)
		}
		parts = append(parts, fmt.Sprintf("top: %s [%s] %q", ref, top.Complexity, top.Title))
	}
	if bgRefreshStarted {
		parts = append(parts, "GitHub issue refresh running in background (run 'agentkit task ready' before planning)")
	} else if inlineRefreshed {
		parts = append(parts, "synced from GitHub")
	}

	return strings.Join(parts, " | ")
}

func parseDurationEnv(envName string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(envName))
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return fallback
	}
	return d
}

func isSameOrSubPath(candidate, base string) bool {
	if candidate == "" || base == "" {
		return false
	}
	absCand, err1 := filepath.Abs(candidate)
	absBase, err2 := filepath.Abs(base)
	if err1 != nil || err2 != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(absCand); err == nil {
		absCand = resolved
	}
	if resolved, err := filepath.EvalSymlinks(absBase); err == nil {
		absBase = resolved
	}
	if absCand == absBase {
		return true
	}
	rel, err := filepath.Rel(absBase, absCand)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func resolveAgentkitBinary() string {
	if envBin := strings.TrimSpace(os.Getenv("AGENTKIT_BIN")); envBin != "" {
		return envBin
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		return exe
	}
	return ""
}
