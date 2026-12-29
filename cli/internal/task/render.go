package task

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// RenderProjectMarkdown produces a strictly one-way Obsidian Markdown view
// for AgentVault/Tasks/<project>.md, designed for inline transclusion via ![[Tasks/<project>]].
func RenderProjectMarkdown(project string, tasks []*Task, meta *SyncMeta) string {
	today := time.Now().UTC().Format("2006-01-02")
	syncedStr := "never"
	syncRepo := ""
	if meta != nil {
		if !meta.SyncedAt.IsZero() {
			syncedStr = meta.SyncedAt.UTC().Format(time.RFC3339)
		}
		syncRepo = meta.Repo
	}

	ready := ReadyTasks(tasks)
	readySet := make(map[string]bool, len(ready))
	for _, t := range ready {
		readySet[t.ID] = true
	}

	var claimed, blockedOrOpen, inReview, done []*Task
	for _, t := range tasks {
		if t == nil {
			continue
		}
		switch t.Status {
		case StatusClaimed:
			claimed = append(claimed, t)
		case StatusInReview:
			inReview = append(inReview, t)
		case StatusDone, StatusClosed:
			done = append(done, t)
		default:
			if !readySet[t.ID] {
				blockedOrOpen = append(blockedOrOpen, t)
			}
		}
	}

	sortTasksByPriority(claimed)
	sortTasksByPriority(blockedOrOpen)
	sortTasksByPriority(inReview)
	sortTasksDeterministic(done)

	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("tags:\n")
	sb.WriteString("  - tasks\n")
	sb.WriteString(fmt.Sprintf("  - %s\n", project))
	sb.WriteString("type: task-view\n")
	sb.WriteString(fmt.Sprintf("project: %s\n", project))
	sb.WriteString(fmt.Sprintf("last_updated: %s\n", today))
	sb.WriteString(fmt.Sprintf("last_synced: %s\n", syncedStr))
	sb.WriteString("generated_by: agentkit\n")
	sb.WriteString("---\n\n")

	sb.WriteString(fmt.Sprintf("# Tasks: [[Projects/%s|%s]]\n\n", project, project))
	sb.WriteString("> [!note] Auto-Generated View (Read-Only Projection)\n")
	sb.WriteString(fmt.Sprintf("> Source of truth: `Tasks/%s.jsonl`. Do not hand-edit this file; embed it in `Projects/%s.md` via `![[Tasks/%s]]`.\n", project, project, project))
	if syncRepo != "" {
		sb.WriteString(fmt.Sprintf("> GitHub Repo: `%s` | Last Sync: `%s`\n", syncRepo, syncedStr))
	}
	sb.WriteString("\n")

	sb.WriteString(fmt.Sprintf("**Summary**: %d ready · %d claimed · %d blocked · %d in review · %d done\n\n",
		len(ready), len(claimed), len(blockedOrOpen), len(inReview), len(done)))

	writeSection := func(heading string, list []*Task, check string) {
		sb.WriteString(fmt.Sprintf("## %s (%d)\n", heading, len(list)))
		if len(list) == 0 {
			sb.WriteString("_None_\n\n")
			return
		}
		for _, t := range list {
			sb.WriteString(formatTaskMarkdownLine(t, check))
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}

	writeSection("Ready Queue", ready, " ")
	writeSection("In Progress / Claimed", claimed, "/")
	writeSection("Blocked / Waiting", blockedOrOpen, " ")
	writeSection("In Review", inReview, "/")
	writeSection("Completed", done, "x")

	return sb.String()
}

func formatTaskMarkdownLine(t *Task, check string) string {
	var badges []string
	badges = append(badges, fmt.Sprintf("`%s`", t.ID))
	badges = append(badges, fmt.Sprintf("P%d", t.Priority))
	badges = append(badges, fmt.Sprintf("[%s]", t.Complexity))
	if t.Type != "" && t.Type != TypeTask {
		badges = append(badges, string(t.Type))
	}

	titlePart := t.Title
	if t.GitHub != nil && t.GitHub.Number > 0 {
		if t.GitHub.URL != "" {
			titlePart = fmt.Sprintf("[#%d](%s) %s", t.GitHub.Number, t.GitHub.URL, t.Title)
		} else {
			titlePart = fmt.Sprintf("#%d %s", t.GitHub.Number, t.Title)
		}
	}

	var meta []string
	if t.ParentID != "" {
		meta = append(meta, fmt.Sprintf("parent:`%s`", t.ParentID))
	}
	if len(t.DependsOn) > 0 {
		meta = append(meta, fmt.Sprintf("deps:`%s`", strings.Join(t.DependsOn, ",")))
	}
	if t.ClaimedBy != "" && t.Status == StatusClaimed {
		meta = append(meta, fmt.Sprintf("claimed:%s", t.ClaimedBy))
	}
	if len(t.ACIDs) > 0 {
		meta = append(meta, strings.Join(t.ACIDs, ", "))
	}
	if len(t.Files) > 0 {
		meta = append(meta, fmt.Sprintf("files:`%s`", strings.Join(t.Files, ",")))
	}
	if t.CommitSHA != "" {
		sha := t.CommitSHA
		if len(sha) > 7 {
			sha = sha[:7]
		}
		meta = append(meta, fmt.Sprintf("commit:`%s`", sha))
	}
	if t.PRURL != "" {
		meta = append(meta, fmt.Sprintf("[PR](%s)", t.PRURL))
	}
	if len(t.KnowledgeLinks) > 0 {
		meta = append(meta, strings.Join(t.KnowledgeLinks, " "))
	}

	line := fmt.Sprintf("- [%s] %s — %s", check, strings.Join(badges, " "), titlePart)
	if len(meta) > 0 {
		line += " _(" + strings.Join(meta, " · ") + ")_"
	}
	return line
}

// RenderIndexMarkdown renders AgentVault/Tasks/Index.md summarizing task queues across all projects.
func RenderIndexMarkdown(allProjects map[string][]*Task) string {
	today := time.Now().UTC().Format("2006-01-02")
	var names []string
	for name := range allProjects {
		names = append(names, name)
	}
	sort.Strings(names)

	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString("tags:\n")
	sb.WriteString("  - tasks\n")
	sb.WriteString("  - dashboard\n")
	sb.WriteString("type: task-index\n")
	sb.WriteString(fmt.Sprintf("last_updated: %s\n", today))
	sb.WriteString("generated_by: agentkit\n")
	sb.WriteString("---\n\n")
	sb.WriteString("# AgentKit Task Index\n\n")
	sb.WriteString("> [!info] Cross-Repository Execution Queues\n")
	sb.WriteString("> Auto-generated index over `AgentVault/Tasks/*.jsonl`. Each project view can be embedded via `![[Tasks/<project>]]`.\n\n")
	sb.WriteString("| Project | Ready | Claimed | Blocked | In Review | Done | Total |\n")
	sb.WriteString("| :--- | :---: | :---: | :---: | :---: | :---: | :---: |\n")

	for _, name := range names {
		tasks := allProjects[name]
		ready := ReadyTasks(tasks)
		readySet := make(map[string]bool, len(ready))
		for _, r := range ready {
			readySet[r.ID] = true
		}
		claimed, blocked, inReview, done := 0, 0, 0, 0
		for _, t := range tasks {
			switch t.Status {
			case StatusClaimed:
				claimed++
			case StatusInReview:
				inReview++
			case StatusDone, StatusClosed:
				done++
			default:
				if !readySet[t.ID] {
					blocked++
				}
			}
		}
		sb.WriteString(fmt.Sprintf("| [[Tasks/%s\\|%s]] | %d | %d | %d | %d | %d | %d |\n",
			name, name, len(ready), claimed, blocked, inReview, done, len(tasks)))
	}
	sb.WriteString("\n")
	return sb.String()
}

// CanvasNode represents a node in the open JSON Canvas 1.0 specification.
type CanvasNode struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Text   string `json:"text,omitempty"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Color  string `json:"color,omitempty"`
}

// CanvasEdge represents a directed dependency edge in JSON Canvas 1.0.
type CanvasEdge struct {
	ID       string `json:"id"`
	FromNode string `json:"fromNode"`
	FromSide string `json:"fromSide,omitempty"`
	ToNode   string `json:"toNode"`
	ToSide   string `json:"toSide,omitempty"`
	Label    string `json:"label,omitempty"`
}

// CanvasDocument is the top-level JSON Canvas 1.0 payload.
type CanvasDocument struct {
	Nodes []CanvasNode `json:"nodes"`
	Edges []CanvasEdge `json:"edges"`
}

// RenderCanvas generates an Open JSON Canvas 1.0 layout from a project's task dependency DAG.
func RenderCanvas(project string, tasks []*Task) ([]byte, error) {
	doc := CanvasDocument{
		Nodes: []CanvasNode{},
		Edges: []CanvasEdge{},
	}
	if len(tasks) == 0 {
		return json.MarshalIndent(doc, "", "  ")
	}

	layers, err := ExecutionLayers(tasks)
	if err != nil {
		return nil, err
	}

	ready := ReadyTasks(tasks)
	readySet := make(map[string]bool, len(ready))
	for _, r := range ready {
		readySet[r.ID] = true
	}

	present := make(map[string]bool, len(tasks))
	const (
		colWidth  = 340
		rowHeight = 170
		nodeW     = 280
		nodeH     = 120
	)

	for layerIdx, layer := range layers {
		for rowIdx, t := range layer {
			present[t.ID] = true
			color := "5" // cyan: ready
			switch t.Status {
			case StatusDone, StatusClosed:
				color = "4" // green
			case StatusClaimed:
				color = "3" // yellow
			case StatusInReview:
				color = "6" // purple
			default:
				if !readySet[t.ID] {
					color = "1" // red: blocked
				}
			}

			header := fmt.Sprintf("**%s** `[%s]` (P%d)", t.ID, t.Complexity, t.Priority)
			if t.GitHub != nil && t.GitHub.Number > 0 {
				header += fmt.Sprintf(" #%d", t.GitHub.Number)
			}
			text := fmt.Sprintf("%s\n\n%s\n\nStatus: `%s`", header, t.Title, t.Status)
			if len(t.Files) > 0 {
				text += fmt.Sprintf("\nFiles: `%s`", strings.Join(t.Files, ", "))
			}

			doc.Nodes = append(doc.Nodes, CanvasNode{
				ID:     t.ID,
				Type:   "text",
				Text:   text,
				X:      layerIdx * colWidth,
				Y:      rowIdx * rowHeight,
				Width:  nodeW,
				Height: nodeH,
				Color:  color,
			})
		}
	}

	for _, t := range tasks {
		for _, dep := range t.DependsOn {
			if !present[dep] {
				continue
			}
			doc.Edges = append(doc.Edges, CanvasEdge{
				ID:       fmt.Sprintf("edge-%s-%s", dep, t.ID),
				FromNode: dep,
				FromSide: "right",
				ToNode:   t.ID,
				ToSide:   "left",
				Label:    "blocks",
			})
		}
	}

	return json.MarshalIndent(doc, "", "  ")
}

func sortTasksByPriority(tasks []*Task) {
	sort.Slice(tasks, func(i, j int) bool {
		if tasks[i].Priority != tasks[j].Priority {
			return tasks[i].Priority < tasks[j].Priority
		}
		if !tasks[i].CreatedAt.Equal(tasks[j].CreatedAt) {
			return tasks[i].CreatedAt.Before(tasks[j].CreatedAt)
		}
		return tasks[i].ID < tasks[j].ID
	})
}
