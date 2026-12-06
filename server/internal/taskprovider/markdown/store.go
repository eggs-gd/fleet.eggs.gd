package markdown

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

var taskEditLocks sync.Map

// Hooks lets a caller keep a dashboard projection, derived index files, and
// the event log in sync with Markdown mutations without the provider
// depending on corechain directly.
type Hooks struct {
	AfterMutate  func(task tasklifecycle.Task, eventType string, message string, details map[string]any) error
	AfterObserve func(ObservedTaskChange) error
	OnEvent      func(task tasklifecycle.Task, eventType string, message string)
}

// Provider is the Markdown/file-backed task persistence adapter.
// It implements taskflow.TaskProvider and taskprovider.Provider.
type Provider struct {
	root  string
	hooks Hooks
}

// New creates a Markdown Provider rooted at root. Any Hooks field may be nil.
func New(root string, hooks Hooks) *Provider {
	return &Provider{root: root, hooks: hooks}
}

// PatchTaskFile is a convenience one-shot patch with no hooks.
func PatchTaskFile(root string, patch tasklifecycle.TaskPatch) (tasklifecycle.Task, error) {
	return New(root, Hooks{}).Mutate(patch)
}

// ClaimTaskForLaunch is a convenience one-shot claim with no hooks.
func ClaimTaskForLaunch(root string, path string) (tasklifecycle.Task, error) {
	return New(root, Hooks{}).Claim(path)
}

func (p *Provider) Type() string { return "markdown" }

func (p *Provider) Load(path string) (tasklifecycle.Task, error) {
	taskPath, err := safeTaskPath(p.root, path)
	if err != nil {
		return tasklifecycle.Task{}, err
	}
	return LoadTaskFile(p.root, taskPath)
}

// Reload reloads one task card after a filesystem change. Prefer
// ObserveFileChange when the caller also needs a normalized TaskEvent
// for the execution chain.
func (p *Provider) Reload(path string) (tasklifecycle.Task, error) {
	return p.Load(path)
}

func (p *Provider) List() ([]tasklifecycle.Task, error) {
	matches, err := filepath.Glob(filepath.Join(p.root, "Work", "*", "tasks", "*.md"))
	if err != nil {
		return nil, err
	}

	tasks := make([]tasklifecycle.Task, 0, len(matches))
	for _, path := range matches {
		if filepath.Base(path) == "README.md" {
			continue
		}
		task, err := LoadTaskFile(p.root, path)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	sort.Slice(tasks, func(i, j int) bool {
		return tasklifecycle.TaskPickupLess(tasks[i], tasks[j])
	})
	return tasks, nil
}

// CreateFile writes a brand-new task card verbatim at create.Path.
// Prefer CreateFromRequest / taskflow Create for normal application creates.
func (p *Provider) CreateFile(create tasklifecycle.TaskCreate) (tasklifecycle.Task, error) {
	taskPath, err := safeTaskPath(p.root, create.Path)
	if err != nil {
		return tasklifecycle.Task{}, err
	}
	lock := lockTaskFile(taskPath)
	defer lock.Unlock()

	if _, err := os.Stat(taskPath); err == nil {
		return tasklifecycle.Task{}, fmt.Errorf("%w: task already exists", tasklifecycle.ErrTaskConflict)
	} else if !errors.Is(err, os.ErrNotExist) {
		return tasklifecycle.Task{}, err
	}

	if err := tasklifecycle.WriteFileAtomic(taskPath, []byte(create.Content), 0o644); err != nil {
		return tasklifecycle.Task{}, err
	}
	return p.finalizeMutation(taskPath, "task_created", "Task file created through MarkdownProvider", nil)
}

func (p *Provider) Mutate(patch tasklifecycle.TaskPatch) (tasklifecycle.Task, error) {
	taskPath, err := safeTaskPath(p.root, patch.Path)
	if err != nil {
		return tasklifecycle.Task{}, err
	}
	lock := lockTaskFile(taskPath)
	defer lock.Unlock()

	return p.mutateLocked(taskPath, patch)
}

func (p *Provider) Transition(path string, status string) (tasklifecycle.Task, error) {
	return p.Mutate(tasklifecycle.TaskPatch{
		Path:   path,
		Status: status,
	})
}

func (p *Provider) Claim(path string) (tasklifecycle.Task, error) {
	taskPath, err := safeTaskPath(p.root, path)
	if err != nil {
		return tasklifecycle.Task{}, err
	}
	lock := lockTaskFile(taskPath)
	defer lock.Unlock()

	task, data, err := p.loadCurrentLocked(taskPath)
	if err != nil {
		return tasklifecycle.Task{}, err
	}
	pickupStatus := task.Status
	if !tasklifecycle.LaunchablePickupStatus(task.Status) {
		if p.hooks.OnEvent != nil {
			p.hooks.OnEvent(task, "task_claim_rejected", "Task claim rejected because status is not a pickup status")
		}
		return tasklifecycle.Task{}, fmt.Errorf("%w: status is %q", tasklifecycle.ErrTaskAlreadyClaimed, task.Status)
	}

	claimed, err := p.mutateLoadedLocked(taskPath, data, task, tasklifecycle.TaskPatch{
		Path:   task.Path,
		Status: "doing",
	})
	if err != nil {
		return tasklifecycle.Task{}, err
	}
	return p.finalizeLoadedMutation(claimed, "task_claimed", fmt.Sprintf("Task claimed for launch from %s", pickupStatus), map[string]any{
		"pickup_status": pickupStatus,
	})
}
