package markdown

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/eggs-gd/fleet.eggs.gd/internal/mdfile"
	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

func (p *Provider) mutateLocked(taskPath string, patch tasklifecycle.TaskPatch) (tasklifecycle.Task, error) {
	task, data, err := p.loadCurrentLocked(taskPath)
	if err != nil {
		return tasklifecycle.Task{}, err
	}
	mutated, err := p.mutateLoadedLocked(taskPath, data, task, patch)
	if err != nil {
		return tasklifecycle.Task{}, err
	}
	return p.finalizeLoadedMutation(mutated, "task_patched", "Task file patched through MarkdownProvider", map[string]any{
		"stage":         "status-update",
		"source":        "markdown_provider",
		"index_rebuilt": true,
		"changes":       tasklifecycle.TaskPatchChangeSummary(task, mutated, patch),
		"previous": map[string]any{
			"status":   task.Status,
			"assignee": task.Assignee,
			"priority": task.Priority,
			"project":  firstNonEmpty(task.ProjectID, task.Project),
			"path":     task.RelativePath,
		},
		"current": map[string]any{
			"status":   mutated.Status,
			"assignee": mutated.Assignee,
			"priority": mutated.Priority,
			"project":  firstNonEmpty(mutated.ProjectID, mutated.Project),
			"path":     mutated.RelativePath,
		},
		"patch": map[string]any{
			"status":     patch.Status,
			"assignee":   patch.Assignee,
			"priority":   patch.Priority,
			"project":    patch.Project,
			"repository": patch.Repository,
			"comment":    strings.TrimSpace(patch.Comment) != "",
			"body":       patch.Body != nil,
		},
	})
}

func (p *Provider) loadCurrentLocked(taskPath string) (tasklifecycle.Task, []byte, error) {
	data, err := os.ReadFile(taskPath)
	if err != nil {
		return tasklifecycle.Task{}, nil, err
	}
	task, err := LoadTaskFile(p.root, taskPath)
	if err != nil {
		return tasklifecycle.Task{}, nil, err
	}
	return task, data, nil
}

func (p *Provider) mutateLoadedLocked(taskPath string, data []byte, current tasklifecycle.Task, patch tasklifecycle.TaskPatch) (tasklifecycle.Task, error) {
	if err := validateExpectedTaskVersion(current, data, patch); err != nil {
		return tasklifecycle.Task{}, err
	}
	doc, err := mdfile.ParseDoc(string(data))
	if err != nil {
		return tasklifecycle.Task{}, fmt.Errorf("task markdown: %w", err)
	}
	body := doc.Body()

	if err := applyFieldPatch(doc, current, patch); err != nil {
		return tasklifecycle.Task{}, err
	}
	writePath, projectMoved, unlockDestination, err := p.applyProjectPatch(doc, taskPath, patch)
	if err != nil {
		return tasklifecycle.Task{}, err
	}
	defer unlockDestination()
	if patch.Milestone != nil && !projectMoved {
		unlockMilestone, err := applyMilestonePatch(doc, taskPath, *patch.Milestone)
		if err != nil {
			return tasklifecycle.Task{}, err
		}
		defer unlockMilestone()
	}

	doc.SetString("updated_at", time.Now().Format(time.RFC3339))

	if patch.Body != nil {
		body = strings.TrimSpace(*patch.Body) + "\n"
	}
	if strings.TrimSpace(patch.Comment) != "" {
		body = appendReviewComment(body, patch.CommentAuthor, patch.Comment)
	}

	if err := tasklifecycle.WriteFileAtomic(writePath, []byte(doc.Render(body)), 0o644); err != nil {
		return tasklifecycle.Task{}, err
	}
	if writePath != taskPath {
		if err := os.Remove(taskPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return tasklifecycle.Task{}, fmt.Errorf("remove old task path after project move: %w", err)
		}
	}

	return LoadTaskFile(p.root, writePath)
}

// noUnlock stands in for an unlock when no lock was taken.
func noUnlock() {
	// Nothing was locked.
}

func (p *Provider) finalizeMutation(taskPath string, eventType string, message string, details map[string]any) (tasklifecycle.Task, error) {
	task, err := LoadTaskFile(p.root, taskPath)
	if err != nil {
		return tasklifecycle.Task{}, err
	}
	return p.finalizeLoadedMutation(task, eventType, message, details)
}

func (p *Provider) finalizeLoadedMutation(task tasklifecycle.Task, eventType string, message string, details map[string]any) (tasklifecycle.Task, error) {
	if p.hooks.AfterMutate != nil {
		if err := p.hooks.AfterMutate(task, eventType, message, details); err != nil {
			return tasklifecycle.Task{}, err
		}
	}
	return task, nil
}

func validateExpectedTaskVersion(current tasklifecycle.Task, data []byte, patch tasklifecycle.TaskPatch) error {
	if patch.ExpectedUpdatedAt != "" && patch.ExpectedUpdatedAt != current.UpdatedAt {
		return fmt.Errorf("%w: updated_at is %q, expected %q", tasklifecycle.ErrTaskConflict, current.UpdatedAt, patch.ExpectedUpdatedAt)
	}
	if patch.ExpectedHash != "" {
		actual := taskContentHash(data)
		if patch.ExpectedHash != actual {
			return fmt.Errorf("%w: hash is %q, expected %q", tasklifecycle.ErrTaskConflict, actual, patch.ExpectedHash)
		}
	}
	return nil
}

func taskContentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func lockTaskFile(path string) *sync.Mutex {
	clean := filepath.Clean(path)
	value, _ := taskEditLocks.LoadOrStore(clean, &sync.Mutex{})
	lock := value.(*sync.Mutex)
	lock.Lock()
	return lock
}
