package taskflow

import (
	"context"
	"errors"
	"strings"
	"sync"
)

// Sentinel errors returned by Service validation.
var (
	ErrClosed            = errors.New("task service closed")
	ErrInvalidTransition = errors.New("task status transition rejected")
	// ErrMilestoneNotPersisted means a milestone patch was accepted by the
	// provider call but the task read back without it (the provider has no
	// milestone field), so reporting success would silently lose the change.
	ErrMilestoneNotPersisted = errors.New("task provider does not store milestones")
	ErrAlreadyClaimed        = errors.New("task is already claimed")
	ErrUnknownOutcome        = errors.New("unknown execution outcome")
	ErrEmptyTaskID           = errors.New("task id is required")
	ErrEmptyComment          = errors.New("comment text is required")
	ErrNilExecutionResult    = errors.New("execution result is required")
)

// Service is the single application-level TaskService implementation.
// Writes are serialized through a private command channel processed by one
// goroutine. Reads call the provider directly and do not enter the queue.
//
// Callers never receive the command channel. Provider-specific storage
// details stay behind TaskProvider.
type Service struct {
	provider TaskProvider
	cmds     chan taskCommand
	done     chan struct{}

	mu        sync.RWMutex
	closed    bool
	closeOnce sync.Once
}

// taskCommand is the private write-queue unit. Callers never see this type
// or its result channel — public methods enqueue and await typed results.
type taskCommand struct {
	ctx    context.Context
	run    func(context.Context, TaskProvider) (any, error)
	result chan taskCommandResult
}

type taskCommandResult struct {
	value any
	err   error
}

// Compile-time check that Service implements TaskService.
var _ TaskService = (*Service)(nil)

// Close stops accepting new mutations and waits for the worker to exit.
// Concurrent Close calls are safe. In-flight commands still complete.
func (s *Service) Close() {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		close(s.cmds)
		s.mu.Unlock()
		<-s.done
	})
}

func (s *Service) loop() {
	defer close(s.done)
	for cmd := range s.cmds {
		ctx := cmd.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		value, err := cmd.run(ctx, s.provider)
		cmd.result <- taskCommandResult{value: value, err: err}
	}
}

// execWrite enqueues a mutation and waits for its typed result.
func (s *Service) execWrite(ctx context.Context, run func(context.Context, TaskProvider) (any, error)) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	result := make(chan taskCommandResult, 1)
	cmd := taskCommand{ctx: ctx, run: run, result: result}

	s.mu.RLock()
	if s.closed {
		s.mu.RUnlock()
		return nil, ErrClosed
	}
	select {
	case s.cmds <- cmd:
		s.mu.RUnlock()
	case <-ctx.Done():
		s.mu.RUnlock()
		return nil, ctx.Err()
	}

	select {
	case res := <-result:
		return res.value, res.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Create enqueues a task create and returns the persisted task.
func (s *Service) Create(ctx context.Context, input CreateTask) (Task, error) {
	value, err := s.execWrite(ctx, func(ctx context.Context, p TaskProvider) (any, error) {
		return p.Create(ctx, input)
	})
	if err != nil {
		return Task{}, err
	}
	task, _ := value.(Task)
	return task, nil
}

// Get reads one task by opaque id. Reads bypass the write queue.
func (s *Service) Get(ctx context.Context, id string) (Task, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Task{}, ErrEmptyTaskID
	}
	return s.provider.Get(ctx, id)
}

// List reads tasks matching filter. Reads bypass the write queue.
func (s *Service) List(ctx context.Context, filter TaskFilter) ([]Task, error) {
	return s.provider.List(ctx, filter)
}

// Claim moves a pickup-status task (todo|needs_rework) to doing inside the
// write queue. The pickup check and status write are one serialized mutation
// so concurrent launchers cannot both observe a free pickup status.
func (s *Service) Claim(ctx context.Context, id string) (Task, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Task{}, ErrEmptyTaskID
	}
	value, err := s.execWrite(ctx, func(ctx context.Context, p TaskProvider) (any, error) {
		return claimLocked(ctx, p, id)
	})
	if err != nil {
		return Task{}, err
	}
	task, _ := value.(Task)
	return task, nil
}

// Transition validates DOMAIN_MODEL status rules then persists the change.
// Optional TransitionMeta.Comment / Reason are recorded as a comment.
func (s *Service) Transition(ctx context.Context, id string, to Status, meta TransitionMeta) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrEmptyTaskID
	}
	_, err := s.execWrite(ctx, func(ctx context.Context, p TaskProvider) (any, error) {
		return nil, transitionLocked(ctx, p, id, to, meta)
	})
	return err
}

// Update persists a full task writeback through the serialized queue.
// Prefer Transition for status-only changes so DOMAIN_MODEL rules stay central.
func (s *Service) Update(ctx context.Context, task Task) error {
	locator := strings.TrimSpace(task.Locator)
	if locator == "" {
		locator = strings.TrimSpace(task.ID)
	}
	if locator == "" {
		return ErrEmptyTaskID
	}
	task.Locator = locator
	_, err := s.execWrite(ctx, func(ctx context.Context, p TaskProvider) (any, error) {
		return nil, p.Update(ctx, task)
	})
	return err
}

// Patch applies a combined manager/dashboard mutation in one queued write.
// Status changes are validated against DOMAIN_MODEL; comments use CommentAuthor
// when provided (via context for provider adapters).
func (s *Service) Patch(ctx context.Context, id string, patch PatchInput) (Task, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Task{}, ErrEmptyTaskID
	}
	value, err := s.execWrite(ctx, func(ctx context.Context, p TaskProvider) (any, error) {
		return patchLocked(ctx, p, id, patch)
	})
	if err != nil {
		return Task{}, err
	}
	task, _ := value.(Task)
	return task, nil
}

// AddComment appends an operator/worker-visible comment.
func (s *Service) AddComment(ctx context.Context, id string, text string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return ErrEmptyTaskID
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return ErrEmptyComment
	}
	_, err := s.execWrite(ctx, func(ctx context.Context, p TaskProvider) (any, error) {
		return nil, p.AddComment(ctx, id, text)
	})
	return err
}

// ReportExecution applies the Finalizer outcome→status table in one queued
// mutation: comment first, then validated transition. Must not re-enter the
// public Transition/AddComment methods (that would deadlock the queue).
func (s *Service) ReportExecution(ctx context.Context, result ExecutionResult) error {
	if strings.TrimSpace(result.TaskID) == "" {
		return ErrNilExecutionResult
	}
	_, err := s.execWrite(ctx, func(ctx context.Context, p TaskProvider) (any, error) {
		return nil, reportExecutionLocked(ctx, p, result)
	})
	return err
}

// NewService starts the serialized mutation worker against provider.
// Close the service when the process is shutting down.
func NewService(provider TaskProvider) *Service {
	if provider == nil {
		panic("taskflow: NewService requires a non-nil TaskProvider")
	}
	s := &Service{
		provider: provider,
		cmds:     make(chan taskCommand),
		done:     make(chan struct{}),
	}
	go s.loop()
	return s
}
