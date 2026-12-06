package plane

import (
	"html"
	"sort"
	"strings"

	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

// List returns every Plane work item Fleet created (or synced) in the
// configured project. Comments are fetched only for "blocked" tasks — the
// one status where Fleet actually reads Comments to derive BlockedReason for
// the dashboard/pickup surfaces — to keep a full List() call within Plane's
// 60 requests/minute budget regardless of board size. A single-task detail
// view always has full comments via Load.
func (p *Provider) List() ([]Task, error) {
	ctx, cancel := requestContext()
	defer cancel()

	if err := p.ensureProjectID(ctx); err != nil {
		return nil, err
	}

	items, err := p.client.ListWorkItems(ctx)
	if err != nil {
		return nil, err
	}
	states, err := p.cachedStates(ctx)
	if err != nil {
		return nil, err
	}
	labels, err := p.cachedLabels(ctx)
	if err != nil {
		return nil, err
	}

	tasks := make([]Task, 0, len(items))
	for _, item := range items {
		var comments []workComment
		if p.statusForState(item.State, states) == "blocked" {
			comments, err = p.client.ListComments(ctx, item.ID)
			if err != nil {
				return nil, err
			}
		}
		tasks = append(tasks, p.taskFromWorkItem(item, states, labels, comments))
	}
	sort.Slice(tasks, func(i, j int) bool { return tasklifecycle.TaskPickupLess(tasks[i], tasks[j]) })
	return tasks, nil
}

// Load returns one task with full comment history, by its
// "plane://workspace/project/work-item-id" locator.
func (p *Provider) Load(locator string) (Task, error) {
	id, err := workItemIDFromLocator(locator)
	if err != nil {
		return Task{}, err
	}
	ctx, cancel := requestContext()
	defer cancel()

	if err := p.ensureProjectID(ctx); err != nil {
		return Task{}, err
	}

	item, err := p.client.GetWorkItem(ctx, id)
	if err != nil {
		return Task{}, err
	}
	states, err := p.cachedStates(ctx)
	if err != nil {
		return Task{}, err
	}
	labels, err := p.cachedLabels(ctx)
	if err != nil {
		return Task{}, err
	}
	comments, err := p.client.ListComments(ctx, item.ID)
	if err != nil {
		return Task{}, err
	}
	return p.taskFromWorkItem(*item, states, labels, comments), nil
}

func (p *Provider) taskFromWorkItem(item workItem, states []stateObj, labels []labelObj, comments []workComment) Task {
	names := labelNames(item.Labels, labels)
	status := p.statusForState(item.State, states)
	assignee := assigneeFromLabels(names)

	task := Task{
		SchemaVersion: 1,
		ID:            "plane:" + item.ID,
		Ref:           item.ExternalID,
		Title:         item.Name,
		Type:          typeFromLabels(names),
		Status:        status,
		Priority:      corePriorityForPlane(item.Priority),
		Project:       p.settings.FleetProject,
		ProjectID:     p.settings.FleetProject,
		WorkspaceID:   p.settings.FleetProject,
		Repositories:  repositoriesFor(p.settings.Repository),
		Assignee:      assignee,
		Source:        "plane",
		CreatedAt:     item.CreatedAt,
		UpdatedAt:     item.UpdatedAt,
		Summary:       firstLine(item.DescriptionStripped, item.Name),
		Body:          item.DescriptionStripped,
		Comments:      commentsFromPlane(comments),
		Path:          "",
		RelativePath:  locatorFor(p.settings.Workspace, p.settings.ProjectID, item.ID),
		LaunchEvaluation: tasklifecycle.LaunchEvaluation{
			Agent: assignee,
		},
	}
	if status == "blocked" {
		task.BlockedReason = tasklifecycle.DeriveBlockedReason(task)
	}
	return task
}

func htmlParagraphs(text string) string {
	escaped := html.EscapeString(strings.TrimSpace(text))
	return strings.ReplaceAll(escaped, "\n", "<br/>")
}
