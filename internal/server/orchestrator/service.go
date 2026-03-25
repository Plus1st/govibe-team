package orchestrator

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/0xtonytr/gopro/internal/shared"
)

type Action struct {
	Type        string            `json:"type"`
	TaskID      string            `json:"task_id,omitempty"`
	Description string            `json:"description"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

type AppliedAction struct {
	Action  Action       `json:"action"`
	Task    *shared.Task `json:"task,omitempty"`
	Applied bool         `json:"applied"`
	Error   string       `json:"error,omitempty"`
}

type Report struct {
	ProjectID   uuid.UUID       `json:"project_id"`
	EvaluatedAt time.Time       `json:"evaluated_at"`
	Actions     []Action        `json:"actions"`
	Applied     []AppliedAction `json:"applied,omitempty"`
}

type Store interface {
	ListTasks(ctx context.Context, projectID uuid.UUID) ([]shared.Task, error)
	ListTaskDependencies(ctx context.Context, projectID uuid.UUID) ([]shared.TaskDependency, error)
	UpdateTaskStatus(ctx context.Context, request shared.UpdateTaskStatusRequest) (shared.Task, error)
}

type Service struct {
	now func() time.Time
}

func NewService() *Service {
	return &Service{now: time.Now}
}

func (s *Service) Evaluate(board shared.BoardSnapshot, deps []shared.TaskDependency) []Action {
	actions := make([]Action, 0)
	actions = append(actions, s.autoReady(board.Tasks, deps)...)
	actions = append(actions, s.overdue(board.Tasks)...)
	actions = append(actions, s.repeatedBlockers(board.Tasks)...)

	sort.Slice(actions, func(i, j int) bool {
		return actions[i].Description < actions[j].Description
	})

	return actions
}

func (s *Service) Execute(ctx context.Context, store Store, projectID uuid.UUID, actorType, actorID string) (Report, error) {
	tasks, err := store.ListTasks(ctx, projectID)
	if err != nil {
		return Report{}, err
	}
	deps, err := store.ListTaskDependencies(ctx, projectID)
	if err != nil {
		return Report{}, err
	}

	actions := s.Evaluate(shared.BoardSnapshot{Tasks: tasks}, deps)
	report := Report{
		ProjectID:   projectID,
		EvaluatedAt: s.now(),
		Actions:     actions,
		Applied:     make([]AppliedAction, 0, len(actions)),
	}

	lookup := make(map[string]shared.Task, len(tasks))
	for _, task := range tasks {
		lookup[task.ID.String()] = task
	}

	for _, action := range actions {
		applied := AppliedAction{Action: action}
		if action.Type != "auto_ready" {
			report.Applied = append(report.Applied, applied)
			continue
		}

		task, ok := lookup[action.TaskID]
		if !ok {
			applied.Error = "task not found"
			report.Applied = append(report.Applied, applied)
			continue
		}
		updated, err := store.UpdateTaskStatus(ctx, shared.UpdateTaskStatusRequest{
			TaskID:        task.ID,
			Status:        shared.StatusReady,
			ActorType:     actorType,
			ActorID:       actorID,
			ExpectVersion: task.Version,
		})
		if err != nil {
			applied.Error = err.Error()
			report.Applied = append(report.Applied, applied)
			continue
		}

		lookup[action.TaskID] = updated
		applied.Applied = true
		applied.Task = &updated
		report.Applied = append(report.Applied, applied)
	}

	return report, nil
}

func (s *Service) autoReady(tasks []shared.Task, deps []shared.TaskDependency) []Action {
	done := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		done[task.ID.String()] = task.Status == shared.StatusDone
	}

	blockedByDeps := make(map[string]bool)
	for _, dep := range deps {
		if !done[dep.DependsOnTaskID.String()] {
			blockedByDeps[dep.TaskID.String()] = true
		}
	}

	actions := make([]Action, 0)
	for _, task := range tasks {
		if blockedByDeps[task.ID.String()] {
			continue
		}
		if task.Status == shared.StatusBacklog || task.Status == shared.StatusBlocked {
			actions = append(actions, Action{
				Type:        "auto_ready",
				TaskID:      task.ID.String(),
				Description: "task can move to ready because dependencies are clear",
			})
		}
	}

	return actions
}

func (s *Service) overdue(tasks []shared.Task) []Action {
	now := s.now()
	actions := make([]Action, 0)
	for _, task := range tasks {
		if task.Status != shared.StatusInProgress {
			continue
		}
		if task.StartedAt == nil {
			continue
		}
		if now.Sub(*task.StartedAt) < 72*time.Hour {
			continue
		}

		actions = append(actions, Action{
			Type:        "overdue_alert",
			TaskID:      task.ID.String(),
			Description: "task has been in progress for more than 72 hours",
			Metadata: map[string]string{
				"assignee_agent_id": task.AssigneeAgentID,
			},
		})
	}

	return actions
}

func (s *Service) repeatedBlockers(tasks []shared.Task) []Action {
	actions := make([]Action, 0)
	for _, task := range tasks {
		if task.Status != shared.StatusBlocked {
			continue
		}

		description := strings.ToLower(task.Description)
		if strings.Count(description, "blocked") < 2 && strings.Count(description, "waiting") < 2 {
			continue
		}

		actions = append(actions, Action{
			Type:        "repeated_blocker_suggestion",
			TaskID:      task.ID.String(),
			Description: "task shows repeated blocker language; suggest splitting or escalation",
		})
	}

	return actions
}
