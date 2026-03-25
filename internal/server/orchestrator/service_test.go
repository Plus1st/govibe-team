package orchestrator

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/0xtonytr/gopro/internal/shared"
)

type fakeStore struct {
	board   shared.BoardSnapshot
	deps    []shared.TaskDependency
	updates []shared.UpdateTaskStatusRequest
}

func (f *fakeStore) GetBoard(context.Context, uuid.UUID) (shared.BoardSnapshot, error) {
	return f.board, nil
}

func (f *fakeStore) ListTasks(context.Context, uuid.UUID) ([]shared.Task, error) {
	return f.board.Tasks, nil
}

func (f *fakeStore) ListTaskDependencies(context.Context, uuid.UUID) ([]shared.TaskDependency, error) {
	return f.deps, nil
}

func (f *fakeStore) UpdateTaskStatus(_ context.Context, req shared.UpdateTaskStatusRequest) (shared.Task, error) {
	f.updates = append(f.updates, req)
	for i, task := range f.board.Tasks {
		if task.ID == req.TaskID {
			task.Status = req.Status
			task.Version++
			f.board.Tasks[i] = task
			return task, nil
		}
	}
	return shared.Task{}, context.Canceled
}

func TestEvaluateProducesActions(t *testing.T) {
	service := NewService()
	startedAt := time.Now().Add(-96 * time.Hour)
	doneID := uuid.New()
	blockedID := uuid.New()
	inProgressID := uuid.New()

	board := shared.BoardSnapshot{
		Tasks: []shared.Task{
			{ID: doneID, Status: shared.StatusDone},
			{ID: blockedID, Status: shared.StatusBlocked, Description: "blocked waiting blocked waiting"},
			{ID: inProgressID, Status: shared.StatusInProgress, StartedAt: &startedAt, AssigneeAgentID: "agent-c"},
		},
	}
	deps := []shared.TaskDependency{
		{TaskID: blockedID, DependsOnTaskID: doneID},
	}

	actions := service.Evaluate(board, deps)
	if len(actions) < 3 {
		t.Fatalf("expected at least 3 actions, got %d", len(actions))
	}
}

func TestExecuteAppliesAutoReady(t *testing.T) {
	service := NewService()
	doneID := uuid.New()
	blockedID := uuid.New()
	store := &fakeStore{
		board: shared.BoardSnapshot{
			Tasks: []shared.Task{
				{ID: doneID, Status: shared.StatusDone, Version: 3},
				{ID: blockedID, Status: shared.StatusBlocked, Version: 4},
			},
		},
		deps: []shared.TaskDependency{
			{TaskID: blockedID, DependsOnTaskID: doneID},
		},
	}

	report, err := service.Execute(context.Background(), store, uuid.New(), "system", "orchestrator")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(report.Applied) != 1 {
		t.Fatalf("expected 1 applied action, got %d", len(report.Applied))
	}
	if !report.Applied[0].Applied {
		t.Fatalf("expected applied action to be marked applied")
	}
	if len(store.updates) != 1 {
		t.Fatalf("expected 1 status update, got %d", len(store.updates))
	}
	if store.updates[0].Status != shared.StatusReady {
		t.Fatalf("expected ready transition, got %s", store.updates[0].Status)
	}
}
