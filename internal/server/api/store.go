package api

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/0xtonytr/gopro/internal/server/db"
	"github.com/0xtonytr/gopro/internal/shared"
)

type Store interface {
	Close() error
	CreateProject(ctx context.Context, project shared.Project) (shared.Project, error)
	ListProjects(ctx context.Context) ([]shared.Project, error)
	GetBoard(ctx context.Context, projectID uuid.UUID) (shared.BoardSnapshot, error)
	AppendAgentLog(ctx context.Context, log shared.AgentLog) (shared.AgentLog, error)
	ListAgentLogs(ctx context.Context, projectID uuid.UUID, limit int) ([]shared.AgentLog, error)
	AddMember(ctx context.Context, membership shared.Membership) error
	ListMembers(ctx context.Context, projectID uuid.UUID) ([]shared.Membership, error)
	CreateEpic(ctx context.Context, epic shared.Epic) (shared.Epic, error)
	CreateStory(ctx context.Context, story shared.Story) (shared.Story, error)
	CreateTask(ctx context.Context, task shared.Task) (shared.Task, error)
	GetTask(ctx context.Context, taskID uuid.UUID) (shared.Task, error)
	ListTasks(ctx context.Context, projectID uuid.UUID) ([]shared.Task, error)
	UpdateTask(ctx context.Context, req shared.UpdateTaskRequest, actorUserID string, taskID uuid.UUID) (shared.Task, error)
	ClaimTask(ctx context.Context, req shared.ClaimTaskRequest) (shared.Task, error)
	UpdateTaskStatus(ctx context.Context, req shared.UpdateTaskStatusRequest) (shared.Task, error)
	AddTaskDependency(ctx context.Context, dep shared.TaskDependency) error
	ListTaskDependencies(ctx context.Context, projectID uuid.UUID) ([]shared.TaskDependency, error)
}

type MemoryStore struct {
	mu sync.RWMutex

	projects      map[uuid.UUID]shared.Project
	projectOrder  []uuid.UUID
	members       map[uuid.UUID]map[string]shared.Membership
	epics         map[uuid.UUID]shared.Epic
	epicOrder     map[uuid.UUID][]uuid.UUID
	stories       map[uuid.UUID]shared.Story
	storyOrder    map[uuid.UUID][]uuid.UUID
	tasks         map[uuid.UUID]shared.Task
	taskOrder     map[uuid.UUID][]uuid.UUID
	dependencies  map[uuid.UUID][]shared.TaskDependency
	taskToProject map[uuid.UUID]uuid.UUID
	agentLogs     map[uuid.UUID][]shared.AgentLog
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		projects:      make(map[uuid.UUID]shared.Project),
		members:       make(map[uuid.UUID]map[string]shared.Membership),
		epics:         make(map[uuid.UUID]shared.Epic),
		epicOrder:     make(map[uuid.UUID][]uuid.UUID),
		stories:       make(map[uuid.UUID]shared.Story),
		storyOrder:    make(map[uuid.UUID][]uuid.UUID),
		tasks:         make(map[uuid.UUID]shared.Task),
		taskOrder:     make(map[uuid.UUID][]uuid.UUID),
		dependencies:  make(map[uuid.UUID][]shared.TaskDependency),
		taskToProject: make(map[uuid.UUID]uuid.UUID),
		agentLogs:     make(map[uuid.UUID][]shared.AgentLog),
	}
}

func (s *MemoryStore) Close() error {
	return nil
}

func (s *MemoryStore) CreateProject(_ context.Context, project shared.Project) (shared.Project, error) {
	if err := project.Validate(); err != nil {
		return shared.Project{}, err
	}

	now := time.Now().UTC()
	project.ID = uuid.New()
	project.Version = 1
	project.CreatedAt = now
	project.UpdatedAt = now

	s.mu.Lock()
	defer s.mu.Unlock()
	s.projects[project.ID] = project
	s.projectOrder = append(s.projectOrder, project.ID)
	return project, nil
}

func (s *MemoryStore) ListProjects(_ context.Context) ([]shared.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]shared.Project, 0, len(s.projectOrder))
	for _, id := range s.projectOrder {
		out = append(out, s.projects[id])
	}
	return out, nil
}

func (s *MemoryStore) AppendAgentLog(_ context.Context, log shared.AgentLog) (shared.AgentLog, error) {
	if log.ProjectID == uuid.Nil {
		return shared.AgentLog{}, errors.New("project not found")
	}
	log.CreatedAt = time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[log.ProjectID]; !ok {
		return shared.AgentLog{}, errors.New("project not found")
	}
	s.agentLogs[log.ProjectID] = append([]shared.AgentLog{log}, s.agentLogs[log.ProjectID]...)
	if len(s.agentLogs[log.ProjectID]) > 64 {
		s.agentLogs[log.ProjectID] = s.agentLogs[log.ProjectID][:64]
	}
	return log, nil
}

func (s *MemoryStore) ListAgentLogs(_ context.Context, projectID uuid.UUID, limit int) ([]shared.AgentLog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, ok := s.projects[projectID]; !ok {
		return nil, errors.New("project not found")
	}
	logs := s.agentLogs[projectID]
	if limit <= 0 || limit > len(logs) {
		limit = len(logs)
	}
	out := make([]shared.AgentLog, 0, limit)
	out = append(out, logs[:limit]...)
	return out, nil
}

func (s *MemoryStore) GetProject(_ context.Context, projectID uuid.UUID) (shared.Project, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	project, ok := s.projects[projectID]
	return project, ok
}

func (s *MemoryStore) AddMember(_ context.Context, membership shared.Membership) error {
	if err := membership.Validate(); err != nil {
		return err
	}
	membership.CreatedAt = time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.projects[membership.ProjectID]; !ok {
		return errors.New("project not found")
	}
	if s.members[membership.ProjectID] == nil {
		s.members[membership.ProjectID] = make(map[string]shared.Membership)
	}
	s.members[membership.ProjectID][membership.UserID] = membership
	return nil
}

func (s *MemoryStore) ListMembers(_ context.Context, projectID uuid.UUID) ([]shared.Membership, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	set := s.members[projectID]
	out := make([]shared.Membership, 0, len(set))
	for _, membership := range set {
		out = append(out, membership)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UserID < out[j].UserID })
	return out, nil
}

func (s *MemoryStore) CreateEpic(_ context.Context, epic shared.Epic) (shared.Epic, error) {
	if err := epic.Validate(); err != nil {
		return shared.Epic{}, err
	}
	now := time.Now().UTC()
	epic.ID = uuid.New()
	epic.Version = 1
	epic.CreatedAt = now
	epic.UpdatedAt = now

	s.mu.Lock()
	defer s.mu.Unlock()
	s.epics[epic.ID] = epic
	s.epicOrder[epic.ProjectID] = append(s.epicOrder[epic.ProjectID], epic.ID)
	return epic, nil
}

func (s *MemoryStore) CreateStory(_ context.Context, story shared.Story) (shared.Story, error) {
	if err := story.Validate(); err != nil {
		return shared.Story{}, err
	}
	now := time.Now().UTC()
	story.ID = uuid.New()
	story.Version = 1
	story.CreatedAt = now
	story.UpdatedAt = now

	s.mu.Lock()
	defer s.mu.Unlock()
	s.stories[story.ID] = story
	s.storyOrder[story.ProjectID] = append(s.storyOrder[story.ProjectID], story.ID)
	return story, nil
}

func (s *MemoryStore) CreateTask(_ context.Context, task shared.Task) (shared.Task, error) {
	if task.Status == "" {
		task.Status = shared.StatusBacklog
	}
	if task.Priority == "" {
		task.Priority = shared.PriorityMedium
	}
	if task.AssigneeAgentID == "" {
		task.AssigneeAgentID = shared.AgentIdentifierUnassigned
	}
	if err := task.Validate(); err != nil {
		return shared.Task{}, err
	}

	now := time.Now().UTC()
	task.ID = uuid.New()
	task.Version = 1
	task.CreatedAt = now
	task.UpdatedAt = now

	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[task.ID] = task
	s.taskOrder[task.ProjectID] = append(s.taskOrder[task.ProjectID], task.ID)
	s.taskToProject[task.ID] = task.ProjectID
	return task, nil
}

func (s *MemoryStore) GetTask(_ context.Context, taskID uuid.UUID) (shared.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	task, ok := s.tasks[taskID]
	if !ok {
		return shared.Task{}, errors.New("task not found")
	}
	return task, nil
}

func (s *MemoryStore) ListTasks(_ context.Context, projectID uuid.UUID) ([]shared.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, ok := s.projects[projectID]; !ok {
		return nil, errors.New("project not found")
	}

	out := make([]shared.Task, 0, len(s.taskOrder[projectID]))
	for _, taskID := range s.taskOrder[projectID] {
		out = append(out, s.tasks[taskID])
	}
	return out, nil
}

func (s *MemoryStore) UpdateTask(_ context.Context, req shared.UpdateTaskRequest, actorUserID string, taskID uuid.UUID) (shared.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[taskID]
	if !ok {
		return shared.Task{}, errors.New("task not found")
	}
	if req.ExpectVersion > 0 && task.Version != req.ExpectVersion {
		return shared.Task{}, errors.New("task version mismatch")
	}

	if req.Title != nil {
		task.Title = *req.Title
	}
	if req.Description != nil {
		task.Description = *req.Description
	}
	if req.Priority != nil {
		task.Priority = *req.Priority
	}
	if req.AssigneeUserID != nil {
		task.AssigneeUserID = *req.AssigneeUserID
	}
	if req.AssigneeAgentID != nil {
		task.AssigneeAgentID = *req.AssigneeAgentID
	}
	if req.AssigneeType != nil {
		task.AssigneeType = *req.AssigneeType
	}
	if req.ClaimedByUserID != nil {
		task.ClaimedByUserID = *req.ClaimedByUserID
	}
	if req.Status != nil {
		if !validTransition(task.Status, *req.Status) {
			return shared.Task{}, errors.New("invalid task status transition")
		}
		task.Status = *req.Status
	}

	now := time.Now().UTC()
	if task.Status == shared.StatusInProgress && task.AssigneeAgentID == shared.AgentIdentifierUnassigned {
		if req.AssigneeAgentID == nil {
			return shared.Task{}, errors.New("task must be claimed before entering in_progress")
		}
	}
	if task.Status == shared.StatusInProgress && task.StartedAt == nil {
		task.StartedAt = &now
	}
	if task.Status == shared.StatusDone {
		task.CompletedAt = &now
	} else {
		task.CompletedAt = nil
	}
	task.Version++
	task.UpdatedAt = now
	if actorUserID != "" && task.ClaimedByUserID == "" {
		task.ClaimedByUserID = actorUserID
	}
	if err := task.Validate(); err != nil {
		return shared.Task{}, err
	}

	s.tasks[task.ID] = task
	return task, nil
}

func (s *MemoryStore) ClaimTask(_ context.Context, req shared.ClaimTaskRequest) (shared.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[req.TaskID]
	if !ok {
		return shared.Task{}, errors.New("task not found")
	}
	if req.ExpectVersion > 0 && task.Version != req.ExpectVersion {
		return shared.Task{}, errors.New("task version mismatch")
	}

	task.AssigneeAgentID = req.AgentID
	task.ClaimedByUserID = req.ClaimedBy
	task.Version++
	task.UpdatedAt = time.Now().UTC()
	s.tasks[task.ID] = task
	return task, nil
}

func (s *MemoryStore) UpdateTaskStatus(_ context.Context, req shared.UpdateTaskStatusRequest) (shared.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task, ok := s.tasks[req.TaskID]
	if !ok {
		return shared.Task{}, errors.New("task not found")
	}
	if req.ExpectVersion > 0 && task.Version != req.ExpectVersion {
		return shared.Task{}, errors.New("task version mismatch")
	}
	if !validTransition(task.Status, req.Status) {
		return shared.Task{}, errors.New("invalid task status transition")
	}

	now := time.Now().UTC()
	task.Status = req.Status
	task.Version++
	task.UpdatedAt = now
	switch req.Status {
	case shared.StatusInProgress:
		if task.AssigneeAgentID == shared.AgentIdentifierUnassigned {
			return shared.Task{}, errors.New("task must be claimed before entering in_progress")
		}
		task.StartedAt = &now
		task.CompletedAt = nil
	case shared.StatusDone:
		task.CompletedAt = &now
	case shared.StatusReady, shared.StatusBlocked, shared.StatusBacklog, shared.StatusReview:
		task.CompletedAt = nil
	}
	if err := task.Validate(); err != nil {
		return shared.Task{}, err
	}

	s.tasks[task.ID] = task
	return task, nil
}

func (s *MemoryStore) AddTaskDependency(_ context.Context, dep shared.TaskDependency) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.dependencies[dep.TaskID] = append(s.dependencies[dep.TaskID], dep)
	task, ok := s.tasks[dep.TaskID]
	if ok {
		task.DependencyReady = false
		if task.Status == shared.StatusReady {
			task.Status = shared.StatusBlocked
		}
		task.Version++
		task.UpdatedAt = time.Now().UTC()
		s.tasks[task.ID] = task
	}
	return nil
}

func (s *MemoryStore) ListTaskDependencies(_ context.Context, projectID uuid.UUID) ([]shared.TaskDependency, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var out []shared.TaskDependency
	for taskID, deps := range s.dependencies {
		if s.taskToProject[taskID] != projectID {
			continue
		}
		out = append(out, deps...)
	}
	return out, nil
}

type PostgresStore struct {
	store db.Store
}

func NewPostgresStore(dataSourceName string) (*PostgresStore, error) {
	store, err := db.Open(dataSourceName)
	if err != nil {
		return nil, err
	}
	return &PostgresStore{store: store}, nil
}

func (s *PostgresStore) Close() error {
	return s.store.Close()
}

func (s *PostgresStore) CreateProject(ctx context.Context, project shared.Project) (shared.Project, error) {
	return s.store.CreateProject(ctx, project)
}

func (s *PostgresStore) ListProjects(ctx context.Context) ([]shared.Project, error) {
	return s.store.ListProjects(ctx)
}

func (s *PostgresStore) GetBoard(ctx context.Context, projectID uuid.UUID) (shared.BoardSnapshot, error) {
	return s.store.GetBoard(ctx, projectID)
}

func (s *PostgresStore) AppendAgentLog(ctx context.Context, log shared.AgentLog) (shared.AgentLog, error) {
	return s.store.AppendAgentLog(ctx, log)
}

func (s *PostgresStore) ListAgentLogs(ctx context.Context, projectID uuid.UUID, limit int) ([]shared.AgentLog, error) {
	return s.store.ListAgentLogs(ctx, projectID, limit)
}

func (s *PostgresStore) AddMember(ctx context.Context, membership shared.Membership) error {
	_, err := s.store.UpsertMembership(ctx, membership)
	return err
}

func (s *PostgresStore) ListMembers(ctx context.Context, projectID uuid.UUID) ([]shared.Membership, error) {
	return s.store.ListMemberships(ctx, projectID)
}

func (s *PostgresStore) CreateEpic(ctx context.Context, epic shared.Epic) (shared.Epic, error) {
	return s.store.CreateEpic(ctx, epic)
}

func (s *PostgresStore) CreateStory(ctx context.Context, story shared.Story) (shared.Story, error) {
	return s.store.CreateStory(ctx, story)
}

func (s *PostgresStore) CreateTask(ctx context.Context, task shared.Task) (shared.Task, error) {
	return s.store.CreateTask(ctx, task)
}

func (s *PostgresStore) GetTask(ctx context.Context, taskID uuid.UUID) (shared.Task, error) {
	return s.store.GetTask(ctx, taskID)
}

func (s *PostgresStore) ListTasks(ctx context.Context, projectID uuid.UUID) ([]shared.Task, error) {
	return s.store.ListTasks(ctx, shared.Filter{ProjectID: projectID})
}

func (s *PostgresStore) UpdateTask(ctx context.Context, req shared.UpdateTaskRequest, actorUserID string, taskID uuid.UUID) (shared.Task, error) {
	return s.store.UpdateTask(ctx, req, actorUserID, taskID)
}

func (s *PostgresStore) ClaimTask(ctx context.Context, req shared.ClaimTaskRequest) (shared.Task, error) {
	return s.store.ClaimTask(ctx, req)
}

func (s *PostgresStore) UpdateTaskStatus(ctx context.Context, req shared.UpdateTaskStatusRequest) (shared.Task, error) {
	return s.store.UpdateTaskStatus(ctx, req)
}

func (s *PostgresStore) AddTaskDependency(ctx context.Context, dep shared.TaskDependency) error {
	return s.store.AddTaskDependency(ctx, dep)
}

func (s *PostgresStore) ListTaskDependencies(ctx context.Context, projectID uuid.UUID) ([]shared.TaskDependency, error) {
	tasks, err := s.store.ListTasks(ctx, shared.Filter{ProjectID: projectID})
	if err != nil {
		return nil, err
	}

	out := make([]shared.TaskDependency, 0)
	for _, task := range tasks {
		deps, err := s.store.ListTaskDependencies(ctx, task.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, deps...)
	}
	return out, nil
}

func (s *MemoryStore) GetBoard(_ context.Context, projectID uuid.UUID) (shared.BoardSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	project, ok := s.projects[projectID]
	if !ok {
		return shared.BoardSnapshot{}, errors.New("project not found")
	}

	s.refreshDependencyStateLocked(projectID)

	board := shared.BoardSnapshot{
		Project:   project,
		Epics:     make([]shared.Epic, 0, len(s.epicOrder[projectID])),
		Stories:   make([]shared.Story, 0, len(s.storyOrder[projectID])),
		Tasks:     make([]shared.Task, 0, len(s.taskOrder[projectID])),
		Members:   make([]shared.Membership, 0, len(s.members[projectID])),
		Generated: time.Now().UTC(),
	}

	for _, id := range s.epicOrder[projectID] {
		board.Epics = append(board.Epics, s.epics[id])
	}
	for _, id := range s.storyOrder[projectID] {
		board.Stories = append(board.Stories, s.stories[id])
	}
	for _, id := range s.taskOrder[projectID] {
		board.Tasks = append(board.Tasks, s.tasks[id])
	}
	for _, member := range s.members[projectID] {
		board.Members = append(board.Members, member)
	}
	sort.Slice(board.Members, func(i, j int) bool { return board.Members[i].UserID < board.Members[j].UserID })

	return board, nil
}

func (s *MemoryStore) refreshDependencyStateLocked(projectID uuid.UUID) {
	for _, taskID := range s.taskOrder[projectID] {
		task := s.tasks[taskID]
		deps := s.dependencies[taskID]
		if len(deps) == 0 {
			task.DependencyReady = true
			if task.Status == shared.StatusBacklog {
				task.Status = shared.StatusReady
			}
			s.tasks[taskID] = task
			continue
		}

		ready := true
		for _, dep := range deps {
			depTask := s.tasks[dep.DependsOnTaskID]
			if depTask.Status != shared.StatusDone {
				ready = false
				break
			}
		}

		task.DependencyReady = ready
		if ready && task.Status == shared.StatusBlocked {
			task.Status = shared.StatusReady
		}
		if !ready && task.Status == shared.StatusReady {
			task.Status = shared.StatusBlocked
		}
		s.tasks[taskID] = task
	}
}

func validTransition(from, to string) bool {
	if from == to {
		return true
	}

	allowed := map[string]map[string]bool{
		shared.StatusBacklog: {
			shared.StatusReady:      true,
			shared.StatusInProgress: true,
			shared.StatusBlocked:    true,
			shared.StatusReview:     true,
			shared.StatusDone:       true,
		},
		shared.StatusReady: {
			shared.StatusInProgress: true,
			shared.StatusReview:     true,
			shared.StatusDone:       true,
			shared.StatusBlocked:    true,
		},
		shared.StatusInProgress: {
			shared.StatusBlocked: true,
			shared.StatusReview:  true,
			shared.StatusDone:    true,
		},
		shared.StatusReview: {
			shared.StatusInProgress: true,
			shared.StatusDone:       true,
			shared.StatusBlocked:    true,
		},
		shared.StatusBlocked: {
			shared.StatusReady:      true,
			shared.StatusInProgress: true,
			shared.StatusReview:     true,
		},
		shared.StatusDone: {shared.StatusReview: true},
	}

	return allowed[from][to]
}
