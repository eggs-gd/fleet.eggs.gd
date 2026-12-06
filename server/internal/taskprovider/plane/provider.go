package plane

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/eggs-gd/fleet.eggs.gd/internal/providerconfig"
	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
	"github.com/eggs-gd/fleet.eggs.gd/internal/taskprovider"
)

type (
	Task              = tasklifecycle.Task
	TaskPatch         = tasklifecycle.TaskPatch
	TaskCreateRequest = tasklifecycle.TaskCreateRequest
)

// requestTimeout bounds every Plane API call this provider makes. Chosen to
// comfortably exceed normal latency while still failing a hung request
// before it blocks a daemon mutation/launch path indefinitely.
const requestTimeout = 20 * time.Second

// cacheTTL bounds how long states/labels are trusted between refetches.
// Both change rarely (an operator editing project workflow/labels in the
// Plane UI) relative to Fleet's task pickup cadence, so caching them avoids
// spending a meaningful fraction of Plane's 60 req/min budget on metadata
// that is not the thing actually changing.
const cacheTTL = 60 * time.Second

// Provider implements taskprovider.Provider against one Plane
// workspace/project, per providerconfig.PlaneSettings. Use Flow() for the
// taskflow.TaskProvider application contract. Setup and metadata
// placement: _docs/PLANE_TASK_PROVIDER.md.
//
// Provider also implements taskprovider.ChangeSource so Runtime can attach
// the listener without Type() or *plane.Provider branches.
type Provider struct {
	client   *Client
	settings providerconfig.PlaneSettings
	coreRoot string

	mu       sync.Mutex
	states   []stateObj
	statesAt time.Time
	labels   []labelObj
	labelsAt time.Time

	pollMu      sync.Mutex
	pollTracker *PollTracker
}

// New builds a Plane-backed taskprovider.Provider. coreRoot is needed only
// to allocate refs from the tag of the mapped Fleet project and the same
// _registry/counters.json the Markdown adapter uses (refs must never collide
// between providers — see tasklifecycle.AllocateNextRef).
func New(settings providerconfig.PlaneSettings, apiToken string, coreRoot string) *Provider {
	client := NewClient(ClientConfig{
		BaseURL:   settings.BaseURL,
		Workspace: settings.Workspace,
		ProjectID: settings.ProjectID,
		APIToken:  apiToken,
	})
	return &Provider{client: client, settings: settings, coreRoot: coreRoot}
}

var (
	_ taskprovider.Provider     = (*Provider)(nil)
	_ taskprovider.ChangeSource = (*Provider)(nil)
)

func (p *Provider) Type() string { return "plane" }

// ObserveChanges implements taskprovider.ChangeSource. Dedup state lives on
// the provider so corechain never imports plane.PollTracker.
func (p *Provider) ObserveChanges() ([]taskprovider.ObservedChange, error) {
	p.pollMu.Lock()
	defer p.pollMu.Unlock()
	if p.pollTracker == nil {
		p.pollTracker = NewPollTracker()
	}

	changes, err := p.ObservePoll(p.pollTracker)
	if err != nil {
		return nil, err
	}
	out := make([]taskprovider.ObservedChange, 0, len(changes))
	for _, change := range changes {
		out = append(out, taskprovider.ObservedChange{
			Event: change.Event,
			Task:  change.Task,
		})
	}
	return out, nil
}

func requestContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), requestTimeout)
}

// ensureProjectID resolves p.client.projectID by matching settings.FleetProject
// against the workspace's project list (case-insensitively, by Plane
// identifier or name), when config did not pin a raw project UUID. An
// explicit settings.ProjectID always wins and skips the lookup entirely.
//
// Resolution is cached for the lifetime of the Provider once it succeeds —
// nothing in Plane's own workspace/project identifiers is expected to
// change without an operator noticing and restarting the daemon.
func (p *Provider) ensureProjectID(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client.projectID != "" {
		return nil
	}
	projects, err := p.client.ListProjects(ctx)
	if err != nil {
		return fmt.Errorf("plane: resolve project for core project %q: %w", p.settings.FleetProject, err)
	}
	for _, project := range projects {
		if strings.EqualFold(project.Identifier, p.settings.FleetProject) || strings.EqualFold(project.Name, p.settings.FleetProject) {
			// Keep both in sync: client.projectID drives request URLs,
			// settings.ProjectID is what locatorFor/RelativePath and error
			// messages elsewhere in this package read directly.
			p.client.projectID = project.ID
			p.settings.ProjectID = project.ID
			return nil
		}
	}
	return fmt.Errorf("plane: no project in workspace %q matches core project %q by identifier or name — pin taskProvider.project explicitly or rename the Plane project", p.settings.Workspace, p.settings.FleetProject)
}

func (p *Provider) cachedStates(ctx context.Context) ([]stateObj, error) {
	p.mu.Lock()
	if p.states != nil && time.Since(p.statesAt) < cacheTTL {
		states := p.states
		p.mu.Unlock()
		return states, nil
	}
	p.mu.Unlock()

	states, err := p.client.ListStates(ctx)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.states, p.statesAt = states, time.Now()
	p.mu.Unlock()
	return states, nil
}

func (p *Provider) cachedLabels(ctx context.Context) ([]labelObj, error) {
	p.mu.Lock()
	if p.labels != nil && time.Since(p.labelsAt) < cacheTTL {
		labels := p.labels
		p.mu.Unlock()
		return labels, nil
	}
	p.mu.Unlock()

	labels, err := p.client.ListLabels(ctx)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.labels, p.labelsAt = labels, time.Now()
	p.mu.Unlock()
	return labels, nil
}
