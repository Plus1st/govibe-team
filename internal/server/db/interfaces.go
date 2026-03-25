package db

import (
	"context"

	"github.com/google/uuid"

	"github.com/0xtonytr/gopro/internal/shared"
)

type Store interface {
	ProjectRepository
	MembershipRepository
	EpicRepository
	StoryRepository
	TaskRepository
	TaskEventRepository
	AgentLogRepository
	GetBoard(ctx context.Context, projectID uuid.UUID) (shared.BoardSnapshot, error)
	Close() error
}

type ProjectRepository interface {
	CreateProject(ctx context.Context, project shared.Project) (shared.Project, error)
	GetProject(ctx context.Context, projectID uuid.UUID) (shared.Project, error)
	ListProjects(ctx context.Context) ([]shared.Project, error)
}

type MembershipRepository interface {
	UpsertMembership(ctx context.Context, membership shared.Membership) (shared.Membership, error)
	ListMemberships(ctx context.Context, projectID uuid.UUID) ([]shared.Membership, error)
}

type EpicRepository interface {
	CreateEpic(ctx context.Context, epic shared.Epic) (shared.Epic, error)
	ListEpicsByProject(ctx context.Context, projectID uuid.UUID) ([]shared.Epic, error)
}

type StoryRepository interface {
	CreateStory(ctx context.Context, story shared.Story) (shared.Story, error)
	ListStoriesByProject(ctx context.Context, projectID uuid.UUID) ([]shared.Story, error)
}

type TaskRepository interface {
	CreateTask(ctx context.Context, task shared.Task) (shared.Task, error)
	GetTask(ctx context.Context, taskID uuid.UUID) (shared.Task, error)
	ListTasks(ctx context.Context, filter shared.Filter) ([]shared.Task, error)
	UpdateTask(ctx context.Context, request shared.UpdateTaskRequest, actorUserID string, taskID uuid.UUID) (shared.Task, error)
	AddTaskDependency(ctx context.Context, dependency shared.TaskDependency) error
	ListTaskDependencies(ctx context.Context, taskID uuid.UUID) ([]shared.TaskDependency, error)
	ClaimTask(ctx context.Context, request shared.ClaimTaskRequest) (shared.Task, error)
	UpdateTaskStatus(ctx context.Context, request shared.UpdateTaskStatusRequest) (shared.Task, error)
}

type TaskEventRepository interface {
	ListTaskEvents(ctx context.Context, taskID uuid.UUID) ([]shared.TaskEvent, error)
}

type AgentLogRepository interface {
	AppendAgentLog(ctx context.Context, log shared.AgentLog) (shared.AgentLog, error)
	ListAgentLogs(ctx context.Context, projectID uuid.UUID, limit int) ([]shared.AgentLog, error)
}
