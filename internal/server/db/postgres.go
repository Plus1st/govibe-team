package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/0xtonytr/gopro/internal/shared"
)

type PostgresStore struct {
	db *sql.DB
}

func Open(dataSourceName string) (*PostgresStore, error) {
	db, err := sql.Open("pgx", dataSourceName)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}

	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetMaxIdleConns(4)
	db.SetMaxOpenConns(8)

	return &PostgresStore{db: db}, nil
}

func (s *PostgresStore) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *PostgresStore) Close() error {
	return s.db.Close()
}

func (s *PostgresStore) CreateProject(ctx context.Context, project shared.Project) (shared.Project, error) {
	if project.ID == uuid.Nil {
		project.ID = uuid.New()
	}
	if project.Version == 0 {
		project.Version = 1
	}
	if err := project.Validate(); err != nil {
		return shared.Project{}, err
	}

	const query = `
		INSERT INTO projects (id, key, name, description, version)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at, updated_at
	`
	if err := s.db.QueryRowContext(ctx, query, project.ID, project.Key, project.Name, project.Description, project.Version).
		Scan(&project.CreatedAt, &project.UpdatedAt); err != nil {
		return shared.Project{}, fmt.Errorf("create project: %w", err)
	}

	return project, nil
}

func (s *PostgresStore) GetProject(ctx context.Context, projectID uuid.UUID) (shared.Project, error) {
	const query = `
		SELECT id, key, name, description, version, created_at, updated_at
		FROM projects
		WHERE id = $1
	`

	project, err := scanProject(s.db.QueryRowContext(ctx, query, projectID))
	if err != nil {
		return shared.Project{}, fmt.Errorf("get project: %w", err)
	}
	return project, nil
}

func (s *PostgresStore) ListProjects(ctx context.Context) ([]shared.Project, error) {
	const query = `
		SELECT id, key, name, description, version, created_at, updated_at
		FROM projects
		ORDER BY created_at, id
	`

	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()

	var projects []shared.Project
	for rows.Next() {
		project, err := scanProject(rows)
		if err != nil {
			return nil, fmt.Errorf("list projects scan: %w", err)
		}
		projects = append(projects, project)
	}

	return projects, rows.Err()
}

func (s *PostgresStore) UpsertMembership(ctx context.Context, membership shared.Membership) (shared.Membership, error) {
	if err := membership.Validate(); err != nil {
		return shared.Membership{}, err
	}
	if strings.TrimSpace(membership.DisplayName) == "" {
		membership.DisplayName = membership.UserID
	}
	if membership.LastActiveAt.IsZero() {
		membership.LastActiveAt = time.Now().UTC()
	}

	const query = `
		INSERT INTO project_members (project_id, user_id, role, display_name, last_active_at)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (project_id, user_id)
		DO UPDATE SET role = EXCLUDED.role,
		              display_name = EXCLUDED.display_name,
		              last_active_at = EXCLUDED.last_active_at
		RETURNING created_at, display_name, last_active_at
	`
	if err := s.db.QueryRowContext(ctx, query, membership.ProjectID, membership.UserID, membership.Role, membership.DisplayName, membership.LastActiveAt).
		Scan(&membership.CreatedAt, &membership.DisplayName, &membership.LastActiveAt); err != nil {
		return shared.Membership{}, fmt.Errorf("upsert membership: %w", err)
	}

	return membership, nil
}

func (s *PostgresStore) ListMemberships(ctx context.Context, projectID uuid.UUID) ([]shared.Membership, error) {
	const query = `
		SELECT project_id, user_id, display_name, role, created_at, last_active_at
		FROM project_members
		WHERE project_id = $1
		ORDER BY user_id
	`
	rows, err := s.db.QueryContext(ctx, query, projectID)
	if err != nil {
		return nil, fmt.Errorf("list memberships: %w", err)
	}
	defer rows.Close()

	var memberships []shared.Membership
	for rows.Next() {
		var membership shared.Membership
		if err := rows.Scan(&membership.ProjectID, &membership.UserID, &membership.DisplayName, &membership.Role, &membership.CreatedAt, &membership.LastActiveAt); err != nil {
			return nil, fmt.Errorf("scan membership: %w", err)
		}
		memberships = append(memberships, membership)
	}
	return memberships, rows.Err()
}

func (s *PostgresStore) CreateEpic(ctx context.Context, epic shared.Epic) (shared.Epic, error) {
	if epic.ID == uuid.Nil {
		epic.ID = uuid.New()
	}
	if epic.Version == 0 {
		epic.Version = 1
	}
	if epic.Status == "" {
		epic.Status = shared.StatusBacklog
	}
	if err := epic.Validate(); err != nil {
		return shared.Epic{}, err
	}

	const query = `
		INSERT INTO epics (id, project_id, key, title, description, status, rank, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING created_at, updated_at
	`
	if err := s.db.QueryRowContext(ctx, query, epic.ID, epic.ProjectID, epic.Key, epic.Title, epic.Description, epic.Status, epic.Rank, epic.Version).
		Scan(&epic.CreatedAt, &epic.UpdatedAt); err != nil {
		return shared.Epic{}, fmt.Errorf("create epic: %w", err)
	}

	return epic, nil
}

func (s *PostgresStore) ListEpicsByProject(ctx context.Context, projectID uuid.UUID) ([]shared.Epic, error) {
	const query = `
		SELECT id, project_id, key, title, description, status, rank, version, created_at, updated_at
		FROM epics
		WHERE project_id = $1
		ORDER BY rank, created_at, id
	`
	rows, err := s.db.QueryContext(ctx, query, projectID)
	if err != nil {
		return nil, fmt.Errorf("list epics: %w", err)
	}
	defer rows.Close()

	var epics []shared.Epic
	for rows.Next() {
		epic, err := scanEpic(rows)
		if err != nil {
			return nil, fmt.Errorf("scan epic: %w", err)
		}
		epics = append(epics, epic)
	}
	return epics, rows.Err()
}

func (s *PostgresStore) CreateStory(ctx context.Context, story shared.Story) (shared.Story, error) {
	if story.ID == uuid.Nil {
		story.ID = uuid.New()
	}
	if story.Version == 0 {
		story.Version = 1
	}
	if story.Status == "" {
		story.Status = shared.StatusBacklog
	}
	if err := story.Validate(); err != nil {
		return shared.Story{}, err
	}

	const query = `
		INSERT INTO stories (id, project_id, epic_id, key, title, description, status, rank, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING created_at, updated_at
	`
	if err := s.db.QueryRowContext(ctx, query, story.ID, story.ProjectID, story.EpicID, story.Key, story.Title, story.Description, story.Status, story.Rank, story.Version).
		Scan(&story.CreatedAt, &story.UpdatedAt); err != nil {
		return shared.Story{}, fmt.Errorf("create story: %w", err)
	}

	return story, nil
}

func (s *PostgresStore) ListStoriesByProject(ctx context.Context, projectID uuid.UUID) ([]shared.Story, error) {
	const query = `
		SELECT id, project_id, epic_id, key, title, description, status, rank, version, created_at, updated_at
		FROM stories
		WHERE project_id = $1
		ORDER BY rank, created_at, id
	`
	rows, err := s.db.QueryContext(ctx, query, projectID)
	if err != nil {
		return nil, fmt.Errorf("list stories: %w", err)
	}
	defer rows.Close()

	var stories []shared.Story
	for rows.Next() {
		story, err := scanStory(rows)
		if err != nil {
			return nil, fmt.Errorf("scan story: %w", err)
		}
		stories = append(stories, story)
	}
	return stories, rows.Err()
}

func (s *PostgresStore) CreateTask(ctx context.Context, task shared.Task) (shared.Task, error) {
	if task.ID == uuid.Nil {
		task.ID = uuid.New()
	}
	if task.Version == 0 {
		task.Version = 1
	}
	if task.Status == "" {
		task.Status = shared.StatusBacklog
	}
	if task.Status == shared.StatusPlanned || task.Status == "" {
		task.Status = shared.StatusBacklog
	}
	if task.Priority == "" {
		task.Priority = shared.PriorityMedium
	}
	task.AssigneeUserID = strings.TrimSpace(task.AssigneeUserID)
	task.AssigneeType = strings.TrimSpace(task.AssigneeType)
	if task.AssigneeAgentID == "" {
		task.AssigneeAgentID = shared.AgentIdentifierUnassigned
	}
	if err := task.Validate(); err != nil {
		return shared.Task{}, err
	}

	const query = `
		INSERT INTO tasks (
			id, project_id, epic_id, story_id, title, description, status, priority,
			assignee_user_id, assignee_agent_id, assignee_type, claimed_by_user_id, dependency_ready, rank, version
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		RETURNING started_at, completed_at, created_at, updated_at
	`
	if err := s.db.QueryRowContext(ctx, query,
		task.ID, task.ProjectID, task.EpicID, task.StoryID, task.Title, task.Description, task.Status,
		task.Priority, task.AssigneeUserID, task.AssigneeAgentID, task.AssigneeType, task.ClaimedByUserID, task.DependencyReady, task.Rank, task.Version,
	).Scan(&task.StartedAt, &task.CompletedAt, &task.CreatedAt, &task.UpdatedAt); err != nil {
		return shared.Task{}, fmt.Errorf("create task: %w", err)
	}

	return task, nil
}

func (s *PostgresStore) GetTask(ctx context.Context, taskID uuid.UUID) (shared.Task, error) {
	const query = `
		SELECT id, project_id, epic_id, story_id, title, description, status, priority,
		       assignee_user_id, assignee_agent_id, assignee_type, claimed_by_user_id, dependency_ready, rank, version,
		       started_at, completed_at, created_at, updated_at
		FROM tasks
		WHERE id = $1
	`

	task, err := scanTask(s.db.QueryRowContext(ctx, query, taskID))
	if err != nil {
		return shared.Task{}, fmt.Errorf("get task: %w", err)
	}
	return task, nil
}

func (s *PostgresStore) UpdateTask(ctx context.Context, request shared.UpdateTaskRequest, actorUserID string, taskID uuid.UUID) (shared.Task, error) {
	if request.Status != nil && *request.Status == shared.StatusPlanned {
		status := shared.StatusBacklog
		request.Status = &status
	}

	var updated shared.Task
	err := withTx(ctx, s.db, func(tx *sql.Tx) error {
		task, err := getTaskForUpdate(ctx, tx, taskID)
		if err != nil {
			return err
		}
		if request.ExpectVersion > 0 && task.Version != request.ExpectVersion {
			return ErrVersionConflict
		}

		next := task
		changed := false

		if request.Title != nil {
			next.Title = strings.TrimSpace(*request.Title)
			changed = true
		}
		if request.Description != nil {
			next.Description = strings.TrimSpace(*request.Description)
			changed = true
		}
		if request.Priority != nil {
			next.Priority = strings.TrimSpace(*request.Priority)
			changed = true
		}
		if request.AssigneeAgentID != nil {
			next.AssigneeAgentID = strings.TrimSpace(*request.AssigneeAgentID)
			changed = true
		}
		if request.AssigneeUserID != nil {
			next.AssigneeUserID = strings.TrimSpace(*request.AssigneeUserID)
			changed = true
		}
		if request.AssigneeType != nil {
			next.AssigneeType = strings.TrimSpace(*request.AssigneeType)
			changed = true
		}
		if request.ClaimedByUserID != nil {
			next.ClaimedByUserID = strings.TrimSpace(*request.ClaimedByUserID)
			changed = true
		}
		if request.Status != nil {
			if !validTaskTransition(task.Status, *request.Status) {
				return errors.New("invalid task status transition")
			}
			next.Status = *request.Status
			changed = true
		}
		if !changed {
			updated = task
			return nil
		}

		now := time.Now().UTC()
		if request.Status != nil && !task.DependencyReady && next.Status != shared.StatusBlocked {
			return ErrTaskBlocked
		}
		switch {
		case request.Status != nil && next.Status == shared.StatusInProgress:
			if next.AssigneeAgentID == shared.AgentIdentifierUnassigned {
				return errors.New("task must be claimed before entering in_progress")
			}
			if next.StartedAt == nil {
				next.StartedAt = &now
			}
			next.CompletedAt = nil
		case request.Status != nil && next.Status == shared.StatusDone:
			next.CompletedAt = &now
		case request.Status != nil:
			next.CompletedAt = nil
		}

		if err := next.Validate(); err != nil {
			return err
		}

		const query = `
			UPDATE tasks
			SET title = $2,
			    description = $3,
			    status = $4,
			    priority = $5,
			    assignee_user_id = $6,
			    assignee_agent_id = $7,
			    assignee_type = $8,
			    claimed_by_user_id = $9,
			    dependency_ready = $10,
			    started_at = $11,
			    completed_at = $12,
			    updated_at = NOW(),
			    version = version + 1
			WHERE id = $1
			RETURNING id, project_id, epic_id, story_id, title, description, status, priority,
			          assignee_user_id, assignee_agent_id, assignee_type, claimed_by_user_id, dependency_ready, rank, version,
			          started_at, completed_at, created_at, updated_at
		`
		row := tx.QueryRowContext(ctx, query,
			taskID,
			next.Title,
			next.Description,
			next.Status,
			next.Priority,
			next.AssigneeUserID,
			next.AssigneeAgentID,
			next.AssigneeType,
			next.ClaimedByUserID,
			next.DependencyReady,
			next.StartedAt,
			next.CompletedAt,
		)
		task, err = scanTask(row)
		if err != nil {
			return fmt.Errorf("update task: %w", err)
		}

		payload, _ := json.Marshal(task)
		if err := appendTaskEvent(ctx, tx, shared.TaskEvent{
			TaskID:    task.ID,
			ProjectID: task.ProjectID,
			Type:      "task.updated",
			ActorType: actorTypeForUser(actorUserID),
			ActorID:   actorUserID,
			Payload:   payload,
		}); err != nil {
			return err
		}

		updated = task
		return nil
	})
	if err != nil {
		return shared.Task{}, err
	}

	return updated, nil
}

func (s *PostgresStore) GetBoard(ctx context.Context, projectID uuid.UUID) (shared.BoardSnapshot, error) {
	project, err := s.GetProject(ctx, projectID)
	if err != nil {
		return shared.BoardSnapshot{}, err
	}

	epics, err := s.ListEpicsByProject(ctx, projectID)
	if err != nil {
		return shared.BoardSnapshot{}, err
	}

	stories, err := s.ListStoriesByProject(ctx, projectID)
	if err != nil {
		return shared.BoardSnapshot{}, err
	}

	tasks, err := s.ListTasks(ctx, shared.Filter{ProjectID: projectID})
	if err != nil {
		return shared.BoardSnapshot{}, err
	}

	members, err := s.ListMemberships(ctx, projectID)
	if err != nil {
		return shared.BoardSnapshot{}, err
	}

	return shared.BoardSnapshot{
		Project:   project,
		Epics:     epics,
		Stories:   stories,
		Tasks:     tasks,
		Members:   members,
		Generated: time.Now().UTC(),
	}, nil
}

func (s *PostgresStore) ListTasks(ctx context.Context, filter shared.Filter) ([]shared.Task, error) {
	query := `
		SELECT id, project_id, epic_id, story_id, title, description, status, priority,
		       assignee_user_id, assignee_agent_id, assignee_type, claimed_by_user_id, dependency_ready, rank, version,
		       started_at, completed_at, created_at, updated_at
		FROM tasks
		WHERE project_id = $1
	`

	args := []any{filter.ProjectID}
	argIndex := 2

	if filter.EpicID != nil {
		query += fmt.Sprintf(" AND epic_id = $%d", argIndex)
		args = append(args, *filter.EpicID)
		argIndex++
	}
	if filter.StoryID != nil {
		query += fmt.Sprintf(" AND story_id = $%d", argIndex)
		args = append(args, *filter.StoryID)
		argIndex++
	}
	if len(filter.Status) > 0 {
		query += fmt.Sprintf(" AND status = ANY($%d)", argIndex)
		args = append(args, filter.Status)
		argIndex++
	}
	if len(filter.AssigneeAgentIDs) > 0 {
		query += fmt.Sprintf(" AND assignee_agent_id = ANY($%d)", argIndex)
		args = append(args, filter.AssigneeAgentIDs)
		argIndex++
	}
	if len(filter.AssigneeUserIDs) > 0 {
		query += fmt.Sprintf(" AND assignee_user_id = ANY($%d)", argIndex)
		args = append(args, filter.AssigneeUserIDs)
		argIndex++
	}
	if strings.TrimSpace(filter.Query) != "" {
		query += fmt.Sprintf(" AND title ILIKE $%d", argIndex)
		args = append(args, "%"+strings.TrimSpace(filter.Query)+"%")
		argIndex++
	}

	query += " ORDER BY rank, created_at, id"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	defer rows.Close()

	var tasks []shared.Task
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("scan task: %w", err)
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

func (s *PostgresStore) AddTaskDependency(ctx context.Context, dependency shared.TaskDependency) error {
	if dependency.TaskID == uuid.Nil || dependency.DependsOnTaskID == uuid.Nil {
		return ErrInvalidDependency
	}
	if dependency.TaskID == dependency.DependsOnTaskID {
		return ErrDependencyCycle
	}

	return withTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := ensureTaskExists(ctx, tx, dependency.TaskID); err != nil {
			return err
		}
		if err := ensureTaskExists(ctx, tx, dependency.DependsOnTaskID); err != nil {
			return err
		}

		cycle, err := dependencyCycleExists(ctx, tx, dependency.TaskID, dependency.DependsOnTaskID)
		if err != nil {
			return err
		}
		if cycle {
			return ErrDependencyCycle
		}

		const insertQuery = `
			INSERT INTO task_dependencies (task_id, depends_on_task_id)
			VALUES ($1, $2)
			ON CONFLICT DO NOTHING
		`
		if _, err := tx.ExecContext(ctx, insertQuery, dependency.TaskID, dependency.DependsOnTaskID); err != nil {
			return fmt.Errorf("insert task dependency: %w", err)
		}

		if err := reevaluateTaskDependencyState(ctx, tx, dependency.TaskID); err != nil {
			return err
		}
		return nil
	})
}

func (s *PostgresStore) ListTaskDependencies(ctx context.Context, taskID uuid.UUID) ([]shared.TaskDependency, error) {
	const query = `
		SELECT task_id, depends_on_task_id, created_at
		FROM task_dependencies
		WHERE task_id = $1
		ORDER BY created_at, depends_on_task_id
	`
	rows, err := s.db.QueryContext(ctx, query, taskID)
	if err != nil {
		return nil, fmt.Errorf("list task dependencies: %w", err)
	}
	defer rows.Close()

	var deps []shared.TaskDependency
	for rows.Next() {
		var dep shared.TaskDependency
		if err := rows.Scan(&dep.TaskID, &dep.DependsOnTaskID, &dep.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan task dependency: %w", err)
		}
		deps = append(deps, dep)
	}
	return deps, rows.Err()
}

func (s *PostgresStore) ClaimTask(ctx context.Context, request shared.ClaimTaskRequest) (shared.Task, error) {
	if request.AgentID == "" || request.ClaimedBy == "" {
		return shared.Task{}, ErrInvalidDependency
	}

	var claimed shared.Task
	err := withTx(ctx, s.db, func(tx *sql.Tx) error {
		task, err := getTaskForUpdate(ctx, tx, request.TaskID)
		if err != nil {
			return err
		}
		if task.Version != request.ExpectVersion {
			return ErrVersionConflict
		}
		if !task.DependencyReady || task.Status == shared.StatusBlocked {
			return ErrTaskBlocked
		}
		if task.AssigneeAgentID != "" && task.AssigneeAgentID != shared.AgentIdentifierUnassigned && task.AssigneeAgentID != request.AgentID {
			return ErrAlreadyClaimed
		}

		const query = `
			UPDATE tasks
			SET assignee_agent_id = $2,
			    assignee_type = CASE
			        WHEN $2 = 'unassigned' THEN ''
			        WHEN assignee_type = '' THEN 'manual'
			        ELSE assignee_type
			    END,
			    claimed_by_user_id = $3,
			    status = $4,
			    started_at = COALESCE(started_at, NOW()),
			    updated_at = NOW(),
			    version = version + 1
			WHERE id = $1
			RETURNING id, project_id, epic_id, story_id, title, description, status, priority,
			          assignee_user_id, assignee_agent_id, assignee_type, claimed_by_user_id, dependency_ready, rank, version,
			          started_at, completed_at, created_at, updated_at
		`

		task, err = scanTask(tx.QueryRowContext(ctx, query, request.TaskID, request.AgentID, request.ClaimedBy, shared.StatusInProgress))
		if err != nil {
			return fmt.Errorf("claim task update: %w", err)
		}

		payload, _ := json.Marshal(map[string]any{
			"agent_id":   request.AgentID,
			"claimed_by": request.ClaimedBy,
		})
		if err := appendTaskEvent(ctx, tx, shared.TaskEvent{
			TaskID:    task.ID,
			ProjectID: task.ProjectID,
			Type:      "task.claimed",
			ActorType: "user",
			ActorID:   request.ClaimedBy,
			Payload:   payload,
		}); err != nil {
			return err
		}

		claimed = task
		return nil
	})
	if err != nil {
		return shared.Task{}, err
	}

	return claimed, nil
}

func (s *PostgresStore) UpdateTaskStatus(ctx context.Context, request shared.UpdateTaskStatusRequest) (shared.Task, error) {
	if request.Status == shared.StatusPlanned {
		request.Status = shared.StatusBacklog
	}
	if err := shared.RequireOneOf("task.status", request.Status, shared.ValidStatuses); err != nil {
		return shared.Task{}, err
	}

	var updated shared.Task
	err := withTx(ctx, s.db, func(tx *sql.Tx) error {
		task, err := getTaskForUpdate(ctx, tx, request.TaskID)
		if err != nil {
			return err
		}
		if task.Version != request.ExpectVersion {
			return ErrVersionConflict
		}
		if !task.DependencyReady && request.Status != shared.StatusBlocked {
			return ErrTaskBlocked
		}

		const query = `
			UPDATE tasks
			SET status = $2,
			    completed_at = CASE WHEN $2 = 'done' THEN NOW() ELSE NULL END,
			    updated_at = NOW(),
			    version = version + 1
			WHERE id = $1
			RETURNING id, project_id, epic_id, story_id, title, description, status, priority,
			          assignee_user_id, assignee_agent_id, assignee_type, claimed_by_user_id, dependency_ready, rank, version,
			          started_at, completed_at, created_at, updated_at
		`
		task, err = scanTask(tx.QueryRowContext(ctx, query, request.TaskID, request.Status))
		if err != nil {
			return fmt.Errorf("update task status: %w", err)
		}

		payload, _ := json.Marshal(map[string]any{
			"status": request.Status,
		})
		if err := appendTaskEvent(ctx, tx, shared.TaskEvent{
			TaskID:    task.ID,
			ProjectID: task.ProjectID,
			Type:      "task.status_updated",
			ActorType: request.ActorType,
			ActorID:   request.ActorID,
			Payload:   payload,
		}); err != nil {
			return err
		}

		if err := reevaluateDependents(ctx, tx, task.ID); err != nil {
			return err
		}

		updated = task
		return nil
	})
	if err != nil {
		return shared.Task{}, err
	}

	return updated, nil
}

func (s *PostgresStore) ListTaskEvents(ctx context.Context, taskID uuid.UUID) ([]shared.TaskEvent, error) {
	const query = `
		SELECT id, task_id, project_id, event_type, actor_type, actor_id, payload, created_at
		FROM task_events
		WHERE task_id = $1
		ORDER BY created_at, id
	`
	rows, err := s.db.QueryContext(ctx, query, taskID)
	if err != nil {
		return nil, fmt.Errorf("list task events: %w", err)
	}
	defer rows.Close()

	var events []shared.TaskEvent
	for rows.Next() {
		var event shared.TaskEvent
		if err := rows.Scan(&event.ID, &event.TaskID, &event.ProjectID, &event.Type, &event.ActorType, &event.ActorID, &event.Payload, &event.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan task event: %w", err)
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *PostgresStore) AppendAgentLog(ctx context.Context, log shared.AgentLog) (shared.AgentLog, error) {
	if log.ProjectID == uuid.Nil {
		return shared.AgentLog{}, ErrNotFound
	}
	if strings.TrimSpace(log.AgentType) == "" {
		log.AgentType = shared.AgentTypeManual
	}

	const query = `
		INSERT INTO agent_logs (project_id, task_id, agent_id, agent_type, message)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at
	`
	if err := s.db.QueryRowContext(ctx, query, log.ProjectID, log.TaskID, log.AgentID, log.AgentType, log.Message).
		Scan(&log.CreatedAt); err != nil {
		if strings.Contains(err.Error(), "violates foreign key constraint") {
			return shared.AgentLog{}, ErrNotFound
		}
		return shared.AgentLog{}, fmt.Errorf("append agent log: %w", err)
	}
	return log, nil
}

func (s *PostgresStore) ListAgentLogs(ctx context.Context, projectID uuid.UUID, limit int) ([]shared.AgentLog, error) {
	if limit <= 0 {
		limit = 32
	}

	const query = `
		SELECT project_id, task_id, agent_id, agent_type, message, created_at
		FROM agent_logs
		WHERE project_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2
	`
	rows, err := s.db.QueryContext(ctx, query, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("list agent logs: %w", err)
	}
	defer rows.Close()

	logs := make([]shared.AgentLog, 0, limit)
	for rows.Next() {
		var (
			log    shared.AgentLog
			taskID sql.Null[uuid.UUID]
		)
		if err := rows.Scan(&log.ProjectID, &taskID, &log.AgentID, &log.AgentType, &log.Message, &log.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan agent log: %w", err)
		}
		if taskID.Valid {
			log.TaskID = &taskID.V
		}
		logs = append(logs, log)
	}
	return logs, rows.Err()
}

func withTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}

	if err := fn(tx); err != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			return errors.Join(err, fmt.Errorf("rollback tx: %w", rollbackErr))
		}
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

func getTaskForUpdate(ctx context.Context, tx *sql.Tx, taskID uuid.UUID) (shared.Task, error) {
	const query = `
		SELECT id, project_id, epic_id, story_id, title, description, status, priority,
		       assignee_user_id, assignee_agent_id, assignee_type, claimed_by_user_id, dependency_ready, rank, version,
		       started_at, completed_at, created_at, updated_at
		FROM tasks
		WHERE id = $1
		FOR UPDATE
	`
	task, err := scanTask(tx.QueryRowContext(ctx, query, taskID))
	if err != nil {
		return shared.Task{}, err
	}
	return task, nil
}

func ensureTaskExists(ctx context.Context, tx *sql.Tx, taskID uuid.UUID) error {
	const query = `SELECT 1 FROM tasks WHERE id = $1`
	var exists int
	if err := tx.QueryRowContext(ctx, query, taskID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("ensure task exists: %w", err)
	}
	return nil
}

func dependencyCycleExists(ctx context.Context, tx *sql.Tx, taskID, dependsOnTaskID uuid.UUID) (bool, error) {
	const query = `
		WITH RECURSIVE graph(task_id, depends_on_task_id) AS (
			SELECT task_id, depends_on_task_id
			FROM task_dependencies
			WHERE task_id = $1
			UNION
			SELECT td.task_id, td.depends_on_task_id
			FROM task_dependencies td
			INNER JOIN graph g ON td.task_id = g.depends_on_task_id
		)
		SELECT EXISTS (
			SELECT 1
			FROM graph
			WHERE depends_on_task_id = $2
		)
	`
	var cycle bool
	if err := tx.QueryRowContext(ctx, query, dependsOnTaskID, taskID).Scan(&cycle); err != nil {
		return false, fmt.Errorf("check dependency cycle: %w", err)
	}
	return cycle, nil
}

func reevaluateDependents(ctx context.Context, tx *sql.Tx, completedTaskID uuid.UUID) error {
	const query = `
		SELECT task_id
		FROM task_dependencies
		WHERE depends_on_task_id = $1
	`
	rows, err := tx.QueryContext(ctx, query, completedTaskID)
	if err != nil {
		return fmt.Errorf("list dependents: %w", err)
	}
	defer rows.Close()

	var dependents []uuid.UUID
	for rows.Next() {
		var dependent uuid.UUID
		if err := rows.Scan(&dependent); err != nil {
			return fmt.Errorf("scan dependent task: %w", err)
		}
		dependents = append(dependents, dependent)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, dependent := range dependents {
		if err := reevaluateTaskDependencyState(ctx, tx, dependent); err != nil {
			return err
		}
	}
	return nil
}

func reevaluateTaskDependencyState(ctx context.Context, tx *sql.Tx, taskID uuid.UUID) error {
	const unresolvedQuery = `
		SELECT COUNT(1)
		FROM task_dependencies td
		INNER JOIN tasks dep ON dep.id = td.depends_on_task_id
		WHERE td.task_id = $1
		  AND dep.status <> 'done'
	`
	var unresolved int
	if err := tx.QueryRowContext(ctx, unresolvedQuery, taskID).Scan(&unresolved); err != nil {
		return fmt.Errorf("count unresolved dependencies: %w", err)
	}

	const updateQuery = `
		UPDATE tasks
		SET dependency_ready = $2,
		    status = CASE
		        WHEN $2 = false AND status IN ('backlog', 'ready') THEN 'blocked'
		        WHEN $2 = true AND status = 'blocked' THEN 'ready'
		        ELSE status
		    END,
		    updated_at = NOW(),
		    version = version + 1
		WHERE id = $1
	`
	if _, err := tx.ExecContext(ctx, updateQuery, taskID, unresolved == 0); err != nil {
		return fmt.Errorf("reevaluate task dependency state: %w", err)
	}
	return nil
}

func appendTaskEvent(ctx context.Context, tx *sql.Tx, event shared.TaskEvent) error {
	const query = `
		INSERT INTO task_events (task_id, project_id, event_type, actor_type, actor_id, payload)
		VALUES ($1, $2, $3, $4, $5, $6)
	`
	if _, err := tx.ExecContext(ctx, query, event.TaskID, event.ProjectID, event.Type, event.ActorType, event.ActorID, event.Payload); err != nil {
		return fmt.Errorf("append task event: %w", err)
	}
	return nil
}

func validTaskTransition(from, to string) bool {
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
		shared.StatusDone: {
			shared.StatusReview: true,
		},
	}

	return allowed[from][to]
}

func actorTypeForUser(actorUserID string) string {
	if strings.TrimSpace(actorUserID) == "" {
		return "system"
	}
	return "user"
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanProject(scanner rowScanner) (shared.Project, error) {
	var project shared.Project
	if err := scanner.Scan(&project.ID, &project.Key, &project.Name, &project.Description, &project.Version, &project.CreatedAt, &project.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return shared.Project{}, ErrNotFound
		}
		return shared.Project{}, err
	}
	return project, nil
}

func scanEpic(scanner rowScanner) (shared.Epic, error) {
	var epic shared.Epic
	if err := scanner.Scan(&epic.ID, &epic.ProjectID, &epic.Key, &epic.Title, &epic.Description, &epic.Status, &epic.Rank, &epic.Version, &epic.CreatedAt, &epic.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return shared.Epic{}, ErrNotFound
		}
		return shared.Epic{}, err
	}
	return epic, nil
}

func scanStory(scanner rowScanner) (shared.Story, error) {
	var (
		story  shared.Story
		epicID sql.Null[uuid.UUID]
	)
	if err := scanner.Scan(&story.ID, &story.ProjectID, &epicID, &story.Key, &story.Title, &story.Description, &story.Status, &story.Rank, &story.Version, &story.CreatedAt, &story.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return shared.Story{}, ErrNotFound
		}
		return shared.Story{}, err
	}
	if epicID.Valid {
		story.EpicID = &epicID.V
	}
	return story, nil
}

func scanTask(scanner rowScanner) (shared.Task, error) {
	var (
		task         shared.Task
		epicID       sql.Null[uuid.UUID]
		storyID      sql.Null[uuid.UUID]
		assigneeType sql.Null[string]
		startedAt    sql.Null[time.Time]
		completedAt  sql.Null[time.Time]
	)
	if err := scanner.Scan(
		&task.ID, &task.ProjectID, &epicID, &storyID, &task.Title, &task.Description,
		&task.Status, &task.Priority, &task.AssigneeUserID, &task.AssigneeAgentID, &assigneeType, &task.ClaimedByUserID, &task.DependencyReady,
		&task.Rank, &task.Version, &startedAt, &completedAt, &task.CreatedAt, &task.UpdatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return shared.Task{}, ErrNotFound
		}
		return shared.Task{}, err
	}

	if epicID.Valid {
		task.EpicID = &epicID.V
	}
	if storyID.Valid {
		task.StoryID = &storyID.V
	}
	if assigneeType.Valid {
		task.AssigneeType = assigneeType.V
	}
	if startedAt.Valid {
		task.StartedAt = &startedAt.V
	}
	if completedAt.Valid {
		task.CompletedAt = &completedAt.V
	}
	return task, nil
}
