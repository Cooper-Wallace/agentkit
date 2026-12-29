package task

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
)

// FileConflict describes an overlapping file ownership slice between two tasks.
type FileConflict struct {
	TaskID         string `json:"task_id"`
	TaskTitle      string `json:"task_title"`
	ClaimedBy      string `json:"claimed_by,omitempty"`
	CandidateFile  string `json:"candidate_file"`
	ConflictingRef string `json:"conflicting_file"`
}

// ValidateGraph checks for duplicate IDs, missing local dependency references, and cycles.
func ValidateGraph(tasks []*Task) error {
	byID := make(map[string]*Task, len(tasks))
	for _, t := range tasks {
		if t == nil {
			return errors.New("task graph contains nil task")
		}
		if t.ID == "" {
			return errors.New("task graph contains task with empty ID")
		}
		if _, dup := byID[t.ID]; dup {
			return fmt.Errorf("duplicate task ID %q", t.ID)
		}
		byID[t.ID] = t
	}

	for _, t := range tasks {
		if t.ParentID != "" && !IsExternalRef(t.ParentID) {
			if t.ParentID == t.ID {
				return fmt.Errorf("self-parent not permitted on task %q", t.ID)
			}
			if _, ok := byID[t.ParentID]; !ok {
				return fmt.Errorf("task %q references unknown parent %q", t.ID, t.ParentID)
			}
		}
		for _, dep := range t.DependsOn {
			if dep == t.ID {
				return fmt.Errorf("self-dependency not permitted on task %q", t.ID)
			}
			if IsExternalRef(dep) {
				continue
			}
			if _, ok := byID[dep]; !ok {
				return fmt.Errorf("task %q references unknown dependency %q", t.ID, dep)
			}
		}
	}

	// Validate acyclicity on local parent_id hierarchy chains.
	for _, t := range tasks {
		if t.ParentID == "" || IsExternalRef(t.ParentID) {
			continue
		}
		visited := map[string]bool{t.ID: true}
		curr := t.ParentID
		for curr != "" && !IsExternalRef(curr) {
			if visited[curr] {
				return fmt.Errorf("parent hierarchy cycle detected involving task %q", t.ID)
			}
			visited[curr] = true
			parentTask, ok := byID[curr]
			if !ok {
				break
			}
			curr = parentTask.ParentID
		}
	}

	_, err := TopologicalSort(tasks)
	return err
}

// TopologicalSort returns tasks in deterministic dependency order using Kahn's algorithm.
// External references (e.g. "repokit:ak-1234") are ignored for local topological ordering.
func TopologicalSort(tasks []*Task) ([]*Task, error) {
	sortedInput := make([]*Task, len(tasks))
	copy(sortedInput, tasks)
	sortTasksDeterministic(sortedInput)

	byID := make(map[string]*Task, len(sortedInput))
	inDegree := make(map[string]int, len(sortedInput))
	dependents := make(map[string][]string, len(sortedInput))

	for _, t := range sortedInput {
		byID[t.ID] = t
		inDegree[t.ID] = 0
	}

	for _, t := range sortedInput {
		for _, dep := range t.DependsOn {
			if IsExternalRef(dep) {
				continue
			}
			if _, exists := byID[dep]; !exists {
				return nil, fmt.Errorf("task %q references unknown dependency %q", t.ID, dep)
			}
			inDegree[t.ID]++
			dependents[dep] = append(dependents[dep], t.ID)
		}
	}

	var queue []string
	for _, t := range sortedInput {
		if inDegree[t.ID] == 0 {
			queue = append(queue, t.ID)
		}
	}

	var result []*Task
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		result = append(result, byID[curr])

		nextIDs := dependents[curr]
		sort.Strings(nextIDs)
		for _, depID := range nextIDs {
			inDegree[depID]--
			if inDegree[depID] == 0 {
				queue = append(queue, depID)
			}
		}
	}

	if len(result) != len(sortedInput) {
		return nil, errors.New("cycle detected in task dependency graph")
	}
	return result, nil
}

// ExecutionLayers groups tasks into parallel dispatch stages where layer K depends only on layers < K.
func ExecutionLayers(tasks []*Task) ([][]*Task, error) {
	if len(tasks) == 0 {
		return nil, nil
	}
	if err := ValidateGraph(tasks); err != nil {
		return nil, err
	}

	sorted, err := TopologicalSort(tasks)
	if err != nil {
		return nil, err
	}

	nodeLayer := make(map[string]int, len(sorted))
	maxLayer := 0
	for _, t := range sorted {
		layer := 0
		for _, dep := range t.DependsOn {
			if IsExternalRef(dep) {
				continue
			}
			if depLayer, ok := nodeLayer[dep]; ok && depLayer+1 > layer {
				layer = depLayer + 1
			}
		}
		nodeLayer[t.ID] = layer
		if layer > maxLayer {
			maxLayer = layer
		}
	}

	layers := make([][]*Task, maxLayer+1)
	for _, t := range sorted {
		l := nodeLayer[t.ID]
		layers[l] = append(layers[l], t)
	}
	return layers, nil
}

// ReadyTasks returns all open tasks whose local dependencies are all in a terminal state (done/closed).
// Results are deterministically ordered by priority ascending, then creation time, then ID.
func ReadyTasks(tasks []*Task) []*Task {
	byID := make(map[string]*Task, len(tasks))
	for _, t := range tasks {
		if t != nil {
			byID[t.ID] = t
		}
	}

	var ready []*Task
	for _, t := range tasks {
		if t == nil || t.Status != StatusOpen {
			continue
		}
		allSatisfied := true
		for _, dep := range t.DependsOn {
			if IsExternalRef(dep) {
				continue
			}
			depTask, exists := byID[dep]
			if !exists || !depTask.Status.IsTerminal() {
				allSatisfied = false
				break
			}
		}
		if allSatisfied {
			ready = append(ready, t)
		}
	}

	sort.Slice(ready, func(i, j int) bool {
		if ready[i].Priority != ready[j].Priority {
			return ready[i].Priority < ready[j].Priority
		}
		if !ready[i].CreatedAt.Equal(ready[j].CreatedAt) {
			return ready[i].CreatedAt.Before(ready[j].CreatedAt)
		}
		return ready[i].ID < ready[j].ID
	})
	return ready
}

// CheckFileOverlaps reports overlaps between candidateFiles and any other currently claimed tasks.
func CheckFileOverlaps(candidateFiles []string, tasks []*Task, excludeID string) []FileConflict {
	normCandidates := dedupeNormalizedPaths(candidateFiles)
	if len(normCandidates) == 0 {
		return nil
	}

	var conflicts []FileConflict
	for _, t := range tasks {
		if t == nil || t.ID == excludeID || t.Status != StatusClaimed {
			continue
		}
		for _, cand := range normCandidates {
			for _, existing := range t.Files {
				if pathsOverlap(cand, existing) {
					conflicts = append(conflicts, FileConflict{
						TaskID:         t.ID,
						TaskTitle:      t.Title,
						ClaimedBy:      t.ClaimedBy,
						CandidateFile:  cand,
						ConflictingRef: existing,
					})
				}
			}
		}
	}
	return conflicts
}

// CheckActiveClaimedOverlaps inspects all currently claimed tasks for pairwise file-glob overlaps.
func CheckActiveClaimedOverlaps(tasks []*Task) []FileConflict {
	var claimed []*Task
	for _, t := range tasks {
		if t != nil && t.Status == StatusClaimed && len(t.Files) > 0 {
			claimed = append(claimed, t)
		}
	}
	sortTasksDeterministic(claimed)

	var conflicts []FileConflict
	for i := 0; i < len(claimed); i++ {
		for j := i + 1; j < len(claimed); j++ {
			a, b := claimed[i], claimed[j]
			for _, fa := range a.Files {
				for _, fb := range b.Files {
					if pathsOverlap(fa, fb) {
						conflicts = append(conflicts, FileConflict{
							TaskID:         b.ID,
							TaskTitle:      fmt.Sprintf("%s <-> %s", a.ID, b.Title),
							ClaimedBy:      b.ClaimedBy,
							CandidateFile:  fa,
							ConflictingRef: fb,
						})
					}
				}
			}
		}
	}
	return conflicts
}

// pathsOverlap checks whether two normalized repo paths or globs can refer to the same file.
func pathsOverlap(a, b string) bool {
	a = normalizeRepoPath(a)
	b = normalizeRepoPath(b)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}

	// Directory prefix containment (e.g. "cli/internal/task" vs "cli/internal/task/store.go")
	if strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/") {
		return true
	}

	// Strip trailing /** or /* to check glob directory coverage
	aDir := globBaseDir(a)
	bDir := globBaseDir(b)
	if aDir != "" && (b == aDir || strings.HasPrefix(b, aDir+"/")) {
		return true
	}
	if bDir != "" && (a == bDir || strings.HasPrefix(a, bDir+"/")) {
		return true
	}
	if aDir != "" && bDir != "" && (aDir == bDir || strings.HasPrefix(aDir, bDir+"/") || strings.HasPrefix(bDir, aDir+"/")) {
		return true
	}

	// Standard POSIX path.Match glob checks in both directions
	if ok, err := path.Match(a, b); err == nil && ok {
		return true
	}
	if ok, err := path.Match(b, a); err == nil && ok {
		return true
	}
	return false
}

func globBaseDir(p string) string {
	idx := strings.IndexAny(p, "*?[")
	if idx == -1 {
		return ""
	}
	prefix := strings.TrimSuffix(p[:idx], "/")
	return prefix
}

func sortTasksDeterministic(tasks []*Task) {
	sort.Slice(tasks, func(i, j int) bool {
		if !tasks[i].CreatedAt.Equal(tasks[j].CreatedAt) {
			return tasks[i].CreatedAt.Before(tasks[j].CreatedAt)
		}
		return tasks[i].ID < tasks[j].ID
	})
}
