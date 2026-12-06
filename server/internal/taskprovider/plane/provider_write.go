package plane

import (
	"fmt"
	"strings"

	"github.com/eggs-gd/fleet.eggs.gd/internal/projecttag"
	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

// CreateFromRequest validates req with the same rules the Markdown adapter
// uses (tasklifecycle.NormalizeTaskCreateRequest), allocates a ref from the
// tag of the Fleet project this Plane project is mapped to, and creates the corresponding Plane work item with that ref recorded
// in external_id/external_source.
func (p *Provider) CreateFromRequest(req TaskCreateRequest) (Task, error) {
	normalized, err := tasklifecycle.NormalizeTaskCreateRequest(req)
	if err != nil {
		return Task{}, err
	}
	if !tasklifecycle.KnownAssignee(p.coreRoot, normalized.Assignee) {
		return Task{}, fmt.Errorf("unknown assignee %q: use unassigned, an agent, or a person with a Fleet/<name>.md file", normalized.Assignee)
	}
	if normalized.Project != "" && !strings.EqualFold(normalized.Project, p.settings.FleetProject) {
		return Task{}, fmt.Errorf("plane: project %q is not served by this provider (configured for %q)", normalized.Project, p.settings.FleetProject)
	}

	tag, err := projecttag.ForProject(p.coreRoot, p.settings.FleetProject)
	if err != nil {
		return Task{}, err
	}
	ref, err := tasklifecycle.AllocateNextRef(p.coreRoot, tag)
	if err != nil {
		return Task{}, err
	}

	ctx, cancel := requestContext()
	defer cancel()

	if err := p.ensureProjectID(ctx); err != nil {
		return Task{}, err
	}

	states, err := p.cachedStates(ctx)
	if err != nil {
		return Task{}, err
	}
	stateID, err := p.stateIDForStatus(normalized.Status, states)
	if err != nil {
		return Task{}, err
	}
	labels, err := p.cachedLabels(ctx)
	if err != nil {
		return Task{}, err
	}
	assigneeLabelID, labels, err := p.ensureLabel(ctx, assigneeLabelPrefix+normalized.Assignee, labels)
	if err != nil {
		return Task{}, err
	}
	typeLabelID, labels, err := p.ensureLabel(ctx, typeLabelPrefix+normalized.Type, labels)
	if err != nil {
		return Task{}, err
	}

	description := normalized.Request
	if normalized.AssignmentReason != "" {
		description += "\n\nAssignment reason: " + normalized.AssignmentReason
	}
	priority := 5
	if normalized.Priority != nil {
		priority = *normalized.Priority
	}

	payload := map[string]any{
		"name":                 normalized.Title,
		"description_stripped": description,
		"description_html":     "<p>" + htmlParagraphs(description) + "</p>",
		"priority":             planePriorityForCore(priority),
		"state":                stateID,
		"external_id":          ref,
		"external_source":      externalSource,
		"labels":               []string{assigneeLabelID, typeLabelID},
	}
	item, err := p.client.CreateWorkItem(ctx, payload)
	if err != nil {
		return Task{}, err
	}
	return p.taskFromWorkItem(*item, states, labels, nil), nil
}

// Mutate applies a status transition, priority change, assignee
// reassignment, review comment, and/or body replacement to one Plane work
// item. Status transition legality is enforced with the identical
// tasklifecycle rules the Markdown adapter uses, so "which transitions are
// allowed" never depends on which provider is active.
func (p *Provider) Mutate(patch TaskPatch) (Task, error) {
	id, err := workItemIDFromLocator(patch.Path)
	if err != nil {
		return Task{}, err
	}
	ctx, cancel := requestContext()
	defer cancel()

	if err := p.ensureProjectID(ctx); err != nil {
		return Task{}, err
	}

	current, err := p.client.GetWorkItem(ctx, id)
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

	payload := map[string]any{}
	if patch.Status != "" {
		currentStatus := p.statusForState(current.State, states)
		if !patch.AllowStatusOverride && !tasklifecycle.AllowedTaskStatusTransition(currentStatus, patch.Status) {
			return Task{}, fmt.Errorf("%w: %s -> %s", tasklifecycle.ErrTaskTransitionRejected, currentStatus, patch.Status)
		}
		stateID, err := p.stateIDForStatus(patch.Status, states)
		if err != nil {
			return Task{}, err
		}
		payload["state"] = stateID
	}
	if patch.Priority != nil {
		if *patch.Priority < 1 || *patch.Priority > 5 {
			return Task{}, fmt.Errorf("unknown task priority %d", *patch.Priority)
		}
		payload["priority"] = planePriorityForCore(*patch.Priority)
	}
	if patch.Assignee != "" {
		assigneeLabelID, updatedLabels, err := p.ensureLabel(ctx, assigneeLabelPrefix+patch.Assignee, labels)
		if err != nil {
			return Task{}, err
		}
		labels = updatedLabels
		payload["labels"] = replaceLabelWithPrefix(current.Labels, assigneeLabelPrefix, assigneeLabelID, labels)
	}
	if strings.TrimSpace(patch.Project) != "" {
		return Task{}, fmt.Errorf("plane provider does not support moving tasks between projects")
	}
	if patch.Body != nil {
		payload["description_stripped"] = *patch.Body
		payload["description_html"] = "<p>" + htmlParagraphs(*patch.Body) + "</p>"
	}
	// DependsOn is Markdown-backed; Plane has no durable field yet.
	// Ignore the patch key so status/assignee updates from TaskService still work.

	updated := current
	if len(payload) > 0 {
		updated, err = p.client.UpdateWorkItem(ctx, id, payload)
		if err != nil {
			return Task{}, err
		}
	}
	if strings.TrimSpace(patch.Comment) != "" {
		if err := p.client.AddComment(ctx, id, formatCommentHTML(patch.CommentAuthor, patch.Comment)); err != nil {
			return Task{}, err
		}
	}

	comments, err := p.client.ListComments(ctx, id)
	if err != nil {
		return Task{}, err
	}
	return p.taskFromWorkItem(*updated, states, labels, comments), nil
}

// Claim mirrors MarkdownProvider.Claim semantics exactly (reject
// unless the task is in a launchable pickup status, then transition to
// "doing"), reusing the same status set and sentinel error so a caller
// cannot tell from error type/behavior which provider rejected the claim.
func (p *Provider) Claim(locator string) (Task, error) {
	current, err := p.Load(locator)
	if err != nil {
		return Task{}, err
	}
	if !tasklifecycle.LaunchablePickupStatus(current.Status) {
		return Task{}, fmt.Errorf("%w: status is %q", tasklifecycle.ErrTaskAlreadyClaimed, current.Status)
	}
	return p.Mutate(TaskPatch{Path: locator, Status: "doing"})
}
