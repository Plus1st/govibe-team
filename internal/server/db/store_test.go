package db

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/0xtonytr/gopro/internal/shared"
)

func TestClaimTaskHonorsOptimisticLocking(t *testing.T) {
	store, cleanup := openTestStore(t)
	defer cleanup()

	ctx := context.Background()
	project := mustCreateProject(t, ctx, store)
	task := mustCreateTask(t, ctx, store, project.ID, "claimable")

	firstClaim, err := store.ClaimTask(ctx, shared.ClaimTaskRequest{
		TaskID:        task.ID,
		AgentID:       "agent-a",
		ClaimedBy:     "user-a",
		ExpectVersion: task.Version,
	})
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}

	if firstClaim.Status != shared.StatusInProgress {
		t.Fatalf("expected in_progress, got %s", firstClaim.Status)
	}

	_, err = store.ClaimTask(ctx, shared.ClaimTaskRequest{
		TaskID:        task.ID,
		AgentID:       "agent-b",
		ClaimedBy:     "user-b",
		ExpectVersion: task.Version,
	})
	if !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}
}

func TestAddTaskDependencyRejectsCycles(t *testing.T) {
	store, cleanup := openTestStore(t)
	defer cleanup()

	ctx := context.Background()
	project := mustCreateProject(t, ctx, store)
	taskA := mustCreateTask(t, ctx, store, project.ID, "task-a")
	taskB := mustCreateTask(t, ctx, store, project.ID, "task-b")
	taskC := mustCreateTask(t, ctx, store, project.ID, "task-c")

	if err := store.AddTaskDependency(ctx, shared.TaskDependency{TaskID: taskB.ID, DependsOnTaskID: taskA.ID}); err != nil {
		t.Fatalf("add b -> a: %v", err)
	}
	if err := store.AddTaskDependency(ctx, shared.TaskDependency{TaskID: taskC.ID, DependsOnTaskID: taskB.ID}); err != nil {
		t.Fatalf("add c -> b: %v", err)
	}

	err := store.AddTaskDependency(ctx, shared.TaskDependency{TaskID: taskA.ID, DependsOnTaskID: taskC.ID})
	if !errors.Is(err, ErrDependencyCycle) {
		t.Fatalf("expected ErrDependencyCycle, got %v", err)
	}
}

func TestUpdateTaskStatusReevaluatesDependents(t *testing.T) {
	store, cleanup := openTestStore(t)
	defer cleanup()

	ctx := context.Background()
	project := mustCreateProject(t, ctx, store)
	prereq := mustCreateTask(t, ctx, store, project.ID, "prereq")
	dependent := mustCreateTask(t, ctx, store, project.ID, "dependent")

	if err := store.AddTaskDependency(ctx, shared.TaskDependency{TaskID: dependent.ID, DependsOnTaskID: prereq.ID}); err != nil {
		t.Fatalf("add dependency: %v", err)
	}

	dependent, err := store.GetTask(ctx, dependent.ID)
	if err != nil {
		t.Fatalf("get dependent after dep: %v", err)
	}
	if dependent.DependencyReady {
		t.Fatalf("expected dependent to be blocked until prereq is done")
	}
	if dependent.Status != shared.StatusBlocked {
		t.Fatalf("expected blocked status, got %s", dependent.Status)
	}

	prereq, err = store.UpdateTaskStatus(ctx, shared.UpdateTaskStatusRequest{
		TaskID:        prereq.ID,
		Status:        shared.StatusDone,
		ActorID:       "agent-a",
		ActorType:     "agent",
		ExpectVersion: prereq.Version,
	})
	if err != nil {
		t.Fatalf("complete prereq: %v", err)
	}

	dependent, err = store.GetTask(ctx, dependent.ID)
	if err != nil {
		t.Fatalf("reload dependent: %v", err)
	}
	if !dependent.DependencyReady {
		t.Fatalf("expected dependent to become dependency ready")
	}
	if dependent.Status != shared.StatusReady {
		t.Fatalf("expected ready status, got %s", dependent.Status)
	}

	events, err := store.ListTaskEvents(ctx, prereq.ID)
	if err != nil {
		t.Fatalf("list task events: %v", err)
	}
	if len(events) == 0 {
		t.Fatalf("expected at least one task event")
	}
}

func TestUpdateTaskAppliesPartialFieldsAndStatusTransition(t *testing.T) {
	store, cleanup := openTestStore(t)
	defer cleanup()

	ctx := context.Background()
	project := mustCreateProject(t, ctx, store)
	task := mustCreateTask(t, ctx, store, project.ID, "patchable")

	updated, err := store.UpdateTask(ctx, shared.UpdateTaskRequest{
		Title:           ptrString("patchable-updated"),
		Description:     ptrString("new description"),
		Priority:        ptrString(shared.PriorityHigh),
		AssigneeUserID:  ptrString("sam-dev"),
		AssigneeAgentID: ptrString("agent-x"),
		AssigneeType:    ptrString(shared.AgentTypeCodex),
		ClaimedByUserID: ptrString("user-x"),
		ExpectVersion:   task.Version,
	}, "user-x", task.ID)
	if err != nil {
		t.Fatalf("update task partial fields: %v", err)
	}

	if updated.Title != "patchable-updated" {
		t.Fatalf("expected updated title, got %s", updated.Title)
	}
	if updated.Priority != shared.PriorityHigh {
		t.Fatalf("expected updated priority, got %s", updated.Priority)
	}
	if updated.AssigneeUserID != "sam-dev" {
		t.Fatalf("expected updated assignee user, got %s", updated.AssigneeUserID)
	}
	if updated.AssigneeType != shared.AgentTypeCodex {
		t.Fatalf("expected updated assignee type, got %s", updated.AssigneeType)
	}
	if updated.Status != shared.StatusReady {
		t.Fatalf("expected status to remain ready, got %s", updated.Status)
	}

	updated, err = store.UpdateTask(ctx, shared.UpdateTaskRequest{
		Status:        ptrString(shared.StatusInProgress),
		ExpectVersion: updated.Version,
	}, "user-x", task.ID)
	if err != nil {
		t.Fatalf("update task status transition: %v", err)
	}
	if updated.Status != shared.StatusInProgress {
		t.Fatalf("expected in_progress, got %s", updated.Status)
	}
	if updated.StartedAt == nil {
		t.Fatalf("expected started_at to be set")
	}

	events, err := store.ListTaskEvents(ctx, task.ID)
	if err != nil {
		t.Fatalf("list task events: %v", err)
	}
	if len(events) < 2 {
		t.Fatalf("expected at least 2 task events, got %d", len(events))
	}
	if events[len(events)-1].Type != "task.updated" {
		t.Fatalf("expected latest event to be task.updated, got %s", events[len(events)-1].Type)
	}
}

func TestCreateTaskDefaultsToBacklogAndBoardSnapshotIncludesData(t *testing.T) {
	store, cleanup := openTestStore(t)
	defer cleanup()

	ctx := context.Background()
	project := mustCreateProject(t, ctx, store)
	task, err := store.CreateTask(ctx, shared.Task{
		ID:              uuid.New(),
		ProjectID:       project.ID,
		Title:           "backlog task",
		Priority:        shared.PriorityMedium,
		DependencyReady: true,
		AssigneeAgentID: shared.AgentIdentifierUnassigned,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if task.Status != shared.StatusBacklog {
		t.Fatalf("expected backlog status, got %s", task.Status)
	}

	board, err := store.GetBoard(ctx, project.ID)
	if err != nil {
		t.Fatalf("get board: %v", err)
	}
	if board.Project.ID != project.ID {
		t.Fatalf("expected board project %s, got %s", project.ID, board.Project.ID)
	}
	if len(board.Tasks) != 1 {
		t.Fatalf("expected 1 task on board, got %d", len(board.Tasks))
	}
}

func TestAgentLogsPersistAndReturnNewestFirst(t *testing.T) {
	store, cleanup := openTestStore(t)
	defer cleanup()

	ctx := context.Background()
	project := mustCreateProject(t, ctx, store)
	task := mustCreateTask(t, ctx, store, project.ID, "logged-task")

	first, err := store.AppendAgentLog(ctx, shared.AgentLog{
		ProjectID: project.ID,
		TaskID:    &task.ID,
		AgentID:   "agent-a",
		AgentType: shared.AgentTypeCodex,
		Message:   "first",
	})
	if err != nil {
		t.Fatalf("append first log: %v", err)
	}
	second, err := store.AppendAgentLog(ctx, shared.AgentLog{
		ProjectID: project.ID,
		AgentID:   "agent-b",
		AgentType: shared.AgentTypeManual,
		Message:   "second",
	})
	if err != nil {
		t.Fatalf("append second log: %v", err)
	}

	logs, err := store.ListAgentLogs(ctx, project.ID, 10)
	if err != nil {
		t.Fatalf("list agent logs: %v", err)
	}
	if len(logs) != 2 {
		t.Fatalf("expected 2 logs, got %d", len(logs))
	}
	if logs[0].Message != second.Message {
		t.Fatalf("expected newest log first, got %#v", logs)
	}
	if logs[1].Message != first.Message {
		t.Fatalf("expected oldest log second, got %#v", logs)
	}
	if logs[1].TaskID == nil || *logs[1].TaskID != task.ID {
		t.Fatalf("expected task-scoped log to keep task id, got %#v", logs[1])
	}
}

func mustCreateProject(t *testing.T, ctx context.Context, store *PostgresStore) shared.Project {
	t.Helper()

	project, err := store.CreateProject(ctx, shared.Project{
		ID:   uuid.New(),
		Key:  "PROJ",
		Name: "Project",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	return project
}

func mustCreateTask(t *testing.T, ctx context.Context, store *PostgresStore, projectID uuid.UUID, title string) shared.Task {
	t.Helper()

	task, err := store.CreateTask(ctx, shared.Task{
		ID:              uuid.New(),
		ProjectID:       projectID,
		Title:           title,
		Status:          shared.StatusReady,
		Priority:        shared.PriorityMedium,
		DependencyReady: true,
		AssigneeAgentID: shared.AgentIdentifierUnassigned,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	return task
}

func ptrString(value string) *string {
	return &value
}
