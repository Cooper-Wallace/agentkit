package hook

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/Cooper-Wallace/agentkit/cli/internal/task"
	"github.com/Cooper-Wallace/agentkit/cli/internal/vault"
)

var taskIDTagRe = regexp.MustCompile(`(?i)\[task:\s*(ak-[a-z0-9]+)\]`)

// Injectable seam for hermetic unit tests.
var taskFileGuardDetectRepo = task.DetectRepoContext

type guardTaskFilesResponse struct {
	Decision string `json:"decision,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Status   string `json:"status,omitempty"`
	Message  string `json:"message,omitempty"`
}

// GuardTaskFiles implements a PreToolUse hook for invoke_subagent and swarm (action=="add")
// that detects overlapping --files globs across active claimed tasks in AgentVault.
// Emits an advisory warning by default; hard-denies when AGENTKIT_TASK_STRICT_FILES=1.
func GuardTaskFiles(args []string, stdin io.Reader, stdout io.Writer) int {
	for _, a := range args {
		if a == "--dry-run" {
			writeJSONLine(stdout, guardTaskFilesResponse{
				Status:  "dry-run",
				Message: "agentkit hook guard-task-files is operational",
			})
			return 0
		}
	}

	if bypass := strings.TrimSpace(os.Getenv("AGENTKIT_TASK_FILE_GUARD")); bypass == "0" || strings.EqualFold(bypass, "off") {
		writeJSONLine(stdout, guardTaskFilesResponse{
			Decision: "allow",
			Reason:   "Bypassed via AGENTKIT_TASK_FILE_GUARD",
		})
		return 0
	}

	var rawInput []byte
	if stdin != nil {
		rawInput, _ = io.ReadAll(stdin)
	}

	var payload map[string]any
	if len(strings.TrimSpace(string(rawInput))) > 0 {
		_ = json.Unmarshal(rawInput, &payload)
	}
	if payload == nil {
		payload = make(map[string]any)
	}

	toolName := ""
	var toolArgs map[string]any
	if tc, ok := payload["toolCall"].(map[string]any); ok {
		if n, ok := tc["name"].(string); ok {
			toolName = strings.TrimSpace(n)
		}
		if a, ok := tc["args"].(map[string]any); ok {
			toolArgs = a
		}
	}

	// On swarm tool calls, only guard worker-spawning `add` calls.
	if toolName == "swarm" && toolArgs != nil {
		action, _ := toolArgs["action"].(string)
		if !strings.EqualFold(strings.TrimSpace(action), "add") {
			writeJSONLine(stdout, guardTaskFilesResponse{Decision: "allow"})
			return 0
		}
	}

	var wsPaths []string
	if wsList, ok := payload["workspacePaths"].([]any); ok {
		for _, item := range wsList {
			if ws, ok := item.(string); ok && strings.TrimSpace(ws) != "" {
				wsPaths = append(wsPaths, strings.TrimSpace(ws))
			}
		}
	}

	vaultPath := vault.ResolveVaultPath(os.Getenv("AGENTKIT_VAULT_PATH"))
	repos := resolveWorkspaceRepos(wsPaths, vaultPath, taskFileGuardDetectRepo)
	if len(repos) == 0 {
		// Preserve single-workspace fallback when workspacePaths is omitted.
		if repoCtx := taskFileGuardDetectRepo(""); repoCtx.IsGitRepo && repoCtx.Project != "" && !isSameOrSubPath(repoCtx.RootDir, vaultPath) {
			repos = []task.RepoContext{repoCtx}
		}
	}
	if len(repos) == 0 {
		writeJSONLine(stdout, guardTaskFilesResponse{Decision: "allow"})
		return 0
	}

	store := task.NewStore(vaultPath)
	promptText := extractPromptFromArgs(toolArgs)
	taskTagMatch := taskIDTagRe.FindStringSubmatch(promptText)

	var conflicts []task.FileConflict
	conflictProject := repos[0].Project

	for _, repoCtx := range repos {
		tasks, err := store.LoadProject(repoCtx.Project)
		if err != nil || len(tasks) == 0 {
			continue
		}

		if len(taskTagMatch) == 2 {
			refID := strings.ToLower(taskTagMatch[1])
			for _, t := range tasks {
				if t != nil && strings.EqualFold(t.ID, refID) {
					if found := task.CheckFileOverlaps(t.Files, tasks, t.ID); len(found) > 0 {
						conflicts = append(conflicts, found...)
						conflictProject = repoCtx.Project
					}
					break
				}
			}
			if len(conflicts) > 0 {
				break
			}
		} else {
			if found := task.CheckActiveClaimedOverlaps(tasks); len(found) > 0 {
				conflicts = append(conflicts, found...)
				conflictProject = repoCtx.Project
				break
			}
		}
	}

	if len(conflicts) == 0 {
		writeJSONLine(stdout, guardTaskFilesResponse{Decision: "allow"})
		return 0
	}

	strict := strings.TrimSpace(os.Getenv("AGENTKIT_TASK_STRICT_FILES")) == "1"
	summary := formatConflictSummary(conflicts)

	if strict {
		writeJSONLine(stdout, guardTaskFilesResponse{
			Decision: "deny",
			Reason:   fmt.Sprintf("TASK FILE OVERLAP DENIED (%s): %s. Partition disjoint --files slices before dispatching concurrent workers.", conflictProject, summary),
		})
		return 0
	}

	writeJSONLine(stdout, guardTaskFilesResponse{
		Decision: "allow",
		Reason:   fmt.Sprintf("TASK FILE OVERLAP ADVISORY (%s): %s. Ensure concurrent workers edit strictly disjoint files (set AGENTKIT_TASK_STRICT_FILES=1 to hard-deny).", conflictProject, summary),
	})
	return 0
}

func extractPromptFromArgs(args map[string]any) string {
	if args == nil {
		return ""
	}
	var parts []string
	for _, key := range []string{"Prompt", "prompt", "brief", "Brief"} {
		if v, ok := args[key].(string); ok && v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, "\n")
}

func formatConflictSummary(conflicts []task.FileConflict) string {
	limit := len(conflicts)
	if limit > 3 {
		limit = 3
	}
	var items []string
	for i := 0; i < limit; i++ {
		c := conflicts[i]
		items = append(items, fmt.Sprintf("%s (%s <-> %s)", c.TaskID, c.CandidateFile, c.ConflictingRef))
	}
	msg := strings.Join(items, "; ")
	if len(conflicts) > limit {
		msg += fmt.Sprintf(" (+%d more)", len(conflicts)-limit)
	}
	return msg
}
