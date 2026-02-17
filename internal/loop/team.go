package loop

import (
	"context"
	"fmt"
	"sync"

	"github.com/minicodemonkey/chief/embed"
	"github.com/minicodemonkey/chief/internal/config"
	"github.com/minicodemonkey/chief/internal/git"
	"github.com/minicodemonkey/chief/internal/prd"
)

// WorkerState represents the state of a team worker.
type WorkerState int

const (
	WorkerStateReady WorkerState = iota
	WorkerStateRunning
	WorkerStateComplete
	WorkerStateError
)

func (s WorkerState) String() string {
	switch s {
	case WorkerStateReady:
		return "Ready"
	case WorkerStateRunning:
		return "Running"
	case WorkerStateComplete:
		return "Complete"
	case WorkerStateError:
		return "Error"
	default:
		return "Unknown"
	}
}

// WorkerInstance represents a single worker in a team.
type WorkerInstance struct {
	Name        string
	WorktreeDir string
	Branch      string
	Assignment  StoryAssignment
	State       WorkerState
	Error       error
}

// TeamEvent wraps a ManagerEvent with worker identification.
type TeamEvent struct {
	WorkerName string
	Event      Event
	Completed  bool // True when this worker finished all assigned stories
}

// TeamManager orchestrates parallel workers for a single PRD.
type TeamManager struct {
	prdPath     string
	prdName     string
	baseDir     string
	manager     *Manager
	config      *config.Config
	workers     map[string]*WorkerInstance
	assignments map[string]StoryAssignment
	events      chan TeamEvent
	maxWorkers  int
	mu          sync.RWMutex
}

// NewTeamManager creates a new TeamManager.
func NewTeamManager(prdPath, prdName, baseDir string, manager *Manager, cfg *config.Config, maxWorkers int) *TeamManager {
	return &TeamManager{
		prdPath:     prdPath,
		prdName:     prdName,
		baseDir:     baseDir,
		manager:     manager,
		config:      cfg,
		workers:     make(map[string]*WorkerInstance),
		assignments: make(map[string]StoryAssignment),
		events:      make(chan TeamEvent, 100),
		maxWorkers:  maxWorkers,
	}
}

// Start loads the PRD, partitions stories, creates worktrees, and starts all workers.
func (t *TeamManager) Start(ctx context.Context) error {
	// Load the PRD
	p, err := prd.LoadPRD(t.prdPath)
	if err != nil {
		return fmt.Errorf("failed to load PRD: %w", err)
	}

	// Determine worker count
	numWorkers := t.maxWorkers
	if numWorkers <= 0 {
		// Auto: min of incomplete stories and 4
		incomplete := 0
		for _, s := range p.UserStories {
			if !s.Passes {
				incomplete++
			}
		}
		numWorkers = incomplete
		if numWorkers > 4 {
			numWorkers = 4
		}
	}

	if numWorkers <= 0 {
		return fmt.Errorf("no incomplete stories to work on")
	}

	// Partition stories among workers
	partitions := PartitionStories(p, numWorkers)
	if len(partitions) == 0 {
		return fmt.Errorf("no stories to assign")
	}

	// Create worktrees and register workers
	for i, assignment := range partitions {
		workerName := fmt.Sprintf("%s-worker-%d", t.prdName, i)

		// Create worker worktree
		worktreePath, branch, err := git.CreateWorkerWorktree(t.baseDir, t.prdName, i)
		if err != nil {
			// Clean up any already-created worktrees
			t.cleanup()
			return fmt.Errorf("failed to create worktree for worker %d: %w", i, err)
		}

		// Generate the worker's prompt
		storyDescriptions := FormatStoryDescriptions(assignment)
		prompt := embed.GetTeamPrompt(t.prdPath, storyDescriptions)

		// Register with the manager
		if err := t.manager.RegisterWithPrompt(workerName, t.prdPath, worktreePath, branch, prompt); err != nil {
			t.cleanup()
			return fmt.Errorf("failed to register worker %s: %w", workerName, err)
		}

		// Set assigned stories on the loop instance so completion check is scoped
		// (This will be set when the loop starts via manager.Start)

		worker := &WorkerInstance{
			Name:        workerName,
			WorktreeDir: worktreePath,
			Branch:      branch,
			Assignment:  assignment,
			State:       WorkerStateReady,
		}

		t.mu.Lock()
		t.workers[workerName] = worker
		t.assignments[workerName] = assignment
		t.mu.Unlock()
	}

	// Start all workers
	for name, worker := range t.workers {
		if err := t.manager.Start(name); err != nil {
			return fmt.Errorf("failed to start worker %s: %w", name, err)
		}
		worker.State = WorkerStateRunning
	}

	// Forward manager events with worker identification
	go t.forwardEvents(ctx)

	return nil
}

// forwardEvents reads from the manager's event channel and re-emits as TeamEvents.
func (t *TeamManager) forwardEvents(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			close(t.events)
			return
		case event, ok := <-t.manager.Events():
			if !ok {
				close(t.events)
				return
			}

			// Check if this event belongs to one of our workers
			t.mu.RLock()
			worker, isOurs := t.workers[event.PRDName]
			t.mu.RUnlock()

			if !isOurs {
				continue
			}

			// Update worker state
			if event.Completed {
				t.mu.Lock()
				worker.State = WorkerStateComplete
				t.mu.Unlock()
			}
			if event.Event.Type == EventError {
				t.mu.Lock()
				worker.State = WorkerStateError
				worker.Error = event.Event.Err
				t.mu.Unlock()
			}

			t.events <- TeamEvent{
				WorkerName: event.PRDName,
				Event:      event.Event,
				Completed:  event.Completed,
			}
		}
	}
}

// Events returns the channel for receiving team events.
func (t *TeamManager) Events() <-chan TeamEvent {
	return t.events
}

// GetWorkers returns a snapshot of all worker instances.
func (t *TeamManager) GetWorkers() []*WorkerInstance {
	t.mu.RLock()
	defer t.mu.RUnlock()

	result := make([]*WorkerInstance, 0, len(t.workers))
	for _, w := range t.workers {
		copy := &WorkerInstance{
			Name:        w.Name,
			WorktreeDir: w.WorktreeDir,
			Branch:      w.Branch,
			Assignment:  w.Assignment,
			State:       w.State,
			Error:       w.Error,
		}
		result = append(result, copy)
	}
	return result
}

// GetWorker returns a snapshot of a specific worker.
func (t *TeamManager) GetWorker(name string) *WorkerInstance {
	t.mu.RLock()
	defer t.mu.RUnlock()

	w, ok := t.workers[name]
	if !ok {
		return nil
	}
	return &WorkerInstance{
		Name:        w.Name,
		WorktreeDir: w.WorktreeDir,
		Branch:      w.Branch,
		Assignment:  w.Assignment,
		State:       w.State,
		Error:       w.Error,
	}
}

// AllComplete returns true if all workers have completed their assigned stories.
func (t *TeamManager) AllComplete() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()

	for _, w := range t.workers {
		if w.State != WorkerStateComplete {
			return false
		}
	}
	return len(t.workers) > 0
}

// MergeCompleted merges all completed worker branches back to the PRD branch.
func (t *TeamManager) MergeCompleted() ([]git.MergeResult, error) {
	t.mu.RLock()
	var branches []string
	for _, w := range t.workers {
		if w.State == WorkerStateComplete {
			branches = append(branches, w.Branch)
		}
	}
	t.mu.RUnlock()

	if len(branches) == 0 {
		return nil, fmt.Errorf("no completed workers to merge")
	}

	// Determine target branch - use the PRD's branch from the manager
	targetBranch := fmt.Sprintf("chief/%s", t.prdName)

	results, err := git.MergeWorkerBranches(t.baseDir, targetBranch, branches)
	if err != nil {
		return nil, err
	}

	return results, nil
}

// Stop stops a specific worker.
func (t *TeamManager) Stop(name string) {
	t.manager.Stop(name)
	t.mu.Lock()
	if w, ok := t.workers[name]; ok {
		w.State = WorkerStateError
	}
	t.mu.Unlock()
}

// StopAll stops all workers.
func (t *TeamManager) StopAll() {
	t.mu.RLock()
	names := make([]string, 0, len(t.workers))
	for name := range t.workers {
		names = append(names, name)
	}
	t.mu.RUnlock()

	for _, name := range names {
		t.manager.Stop(name)
	}
}

// cleanup removes any worktrees created during setup.
func (t *TeamManager) cleanup() {
	t.mu.RLock()
	defer t.mu.RUnlock()

	for _, w := range t.workers {
		if w.WorktreeDir != "" {
			_ = git.RemoveWorktree(t.baseDir, w.WorktreeDir)
		}
	}
}

// WorkerCount returns the number of workers.
func (t *TeamManager) WorkerCount() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.workers)
}

// PRDName returns the PRD name.
func (t *TeamManager) PRDName() string {
	return t.prdName
}

// PRDPath returns the PRD path.
func (t *TeamManager) PRDPath() string {
	return t.prdPath
}
