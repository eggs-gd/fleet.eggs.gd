package markdown

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/eggs-gd/fleet.eggs.gd/internal/mdfile"
	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

// applyFieldPatch sets status, assignee, priority and depends_on from patch.
func applyFieldPatch(doc *mdfile.Doc, current tasklifecycle.Task, patch tasklifecycle.TaskPatch) error {
	if patch.Status != "" {
		if !tasklifecycle.IsKnownTaskStatus(patch.Status) {
			return fmt.Errorf("unknown task status %q", patch.Status)
		}
		if !patch.AllowStatusOverride && !tasklifecycle.AllowedTaskStatusTransition(current.Status, patch.Status) {
			return fmt.Errorf("%w: %s -> %s", tasklifecycle.ErrTaskTransitionRejected, current.Status, patch.Status)
		}
		doc.SetString("status", patch.Status)
	}
	if patch.Assignee != "" {
		doc.SetString("assignee", patch.Assignee)
	}
	if patch.Priority != nil {
		if *patch.Priority < 1 || *patch.Priority > 5 {
			return fmt.Errorf("unknown task priority %d", *patch.Priority)
		}
		doc.SetString("priority", fmt.Sprintf("%d", *patch.Priority))
	}
	if patch.DependsOn != nil {
		doc.SetStrings("depends_on", tasklifecycle.NormalizeDependsOn(*patch.DependsOn))
	}
	return nil
}

// applyProjectPatch points the task at another project. It returns the path to
// write (the destination when the file moves), whether the task changed
// project, and a function releasing the destination lock; the caller defers it.
func (p *Provider) applyProjectPatch(doc *mdfile.Doc, taskPath string, patch tasklifecycle.TaskPatch) (string, bool, func(), error) {
	projectPatch := strings.TrimSpace(patch.Project)
	if projectPatch == "" {
		return taskPath, false, noUnlock, nil
	}
	if strings.Contains(projectPatch, "..") || strings.ContainsAny(projectPatch, `\:`) {
		return "", false, noUnlock, fmt.Errorf("project id %q is invalid", projectPatch)
	}
	workProjectID := workProjectDirID(projectPatch)
	if err := validateProjectForCreate(p.root, workProjectID); err != nil {
		return "", false, noUnlock, err
	}
	doc.SetString("project", workProjectID)
	repositories := []string{}
	if repo := strings.TrimSpace(patch.Repository); repo != "" {
		repositories = []string{repo}
	}
	doc.SetStrings("repositories", repositories)

	if workProjectID == filepath.Base(filepath.Dir(filepath.Dir(taskPath))) {
		return taskPath, false, noUnlock, nil
	}
	// A milestone belongs to one project's card, so it does not follow the task
	// to another project.
	doc.Remove("milestone")
	destPath, err := uniqueTaskDestinationPath(p.root, workProjectID, filepath.Base(taskPath))
	if err != nil {
		return "", true, noUnlock, err
	}
	if filepath.Clean(destPath) == filepath.Clean(taskPath) {
		return taskPath, true, noUnlock, nil
	}
	return destPath, true, lockTaskFile(destPath).Unlock, nil
}

// applyMilestonePatch sets or clears the milestone. Setting one holds the card
// lock from validation through the task write (the returned unlock, which the
// caller defers), so a milestone cannot be deleted between the two (see
// Dashboard.DeleteMilestone).
func applyMilestonePatch(doc *mdfile.Doc, taskPath string, value string) (func(), error) {
	milestone := strings.TrimSpace(value)
	if milestone == "" {
		doc.Remove("milestone")
		return noUnlock, nil
	}
	mdfile.EditMu.Lock()
	if err := validateMilestone(taskPath, milestone); err != nil {
		mdfile.EditMu.Unlock()
		return noUnlock, err
	}
	doc.SetString("milestone", milestone)
	return mdfile.EditMu.Unlock, nil
}

func uniqueTaskDestinationPath(root string, workProjectID string, fileName string) (string, error) {
	tasksDir := filepath.Join(root, "Work", workProjectID, "tasks")
	candidate := filepath.Join(tasksDir, fileName)
	if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate, nil
	} else if err != nil {
		return "", err
	}

	ext := filepath.Ext(fileName)
	base := strings.TrimSuffix(fileName, ext)
	for i := 2; ; i++ {
		candidate = filepath.Join(tasksDir, fmt.Sprintf("%s-%d%s", base, i, ext))
		_, err := os.Stat(candidate)
		if errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		if i > 1000 {
			return "", fmt.Errorf("could not allocate unique task destination for %s", fileName)
		}
	}
}

// validateMilestone checks id against the milestones on the task's own project
// card (Work/<project>/PROJECT.md), so a task cannot point at a milestone its
// project does not have.
func validateMilestone(taskPath string, id string) error {
	card := filepath.Join(filepath.Dir(filepath.Dir(taskPath)), "PROJECT.md")
	raw, err := os.ReadFile(card)
	if err != nil {
		return fmt.Errorf("milestone %q: read project card: %w", id, err)
	}
	records, err := mdfile.ListRecords(string(raw), "milestones")
	if err != nil {
		return fmt.Errorf("milestone %q: project card %s is malformed: %w", id, card, err)
	}
	for _, record := range records {
		if record["id"] == id {
			return nil
		}
	}
	return fmt.Errorf("project %s has no milestone %q", filepath.Base(filepath.Dir(card)), id)
}
