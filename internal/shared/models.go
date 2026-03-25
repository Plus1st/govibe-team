package shared

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

type Project struct {
	ID          uuid.UUID `json:"id"`
	Key         string    `json:"key"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (p Project) Validate() error {
	if err := RequireNonEmpty("project.key", p.Key); err != nil {
		return err
	}
	if err := RequireNonEmpty("project.name", p.Name); err != nil {
		return err
	}
	return nil
}

type Membership struct {
	ProjectID    uuid.UUID `json:"project_id"`
	UserID       string    `json:"user_id"`
	DisplayName  string    `json:"display_name,omitempty"`
	Role         string    `json:"role"`
	CreatedAt    time.Time `json:"created_at"`
	LastActiveAt time.Time `json:"last_active_at,omitempty"`
}

func (m Membership) Validate() error {
	if err := RequireNonEmpty("membership.user_id", m.UserID); err != nil {
		return err
	}
	return RequireOneOf("membership.role", m.Role, ValidRoles)
}

type Epic struct {
	ID          uuid.UUID `json:"id"`
	ProjectID   uuid.UUID `json:"project_id"`
	Key         string    `json:"key"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	Rank        int       `json:"rank"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (e Epic) Validate() error {
	if err := RequireNonEmpty("epic.key", e.Key); err != nil {
		return err
	}
	if err := RequireNonEmpty("epic.title", e.Title); err != nil {
		return err
	}
	return RequireOneOf("epic.status", e.Status, ValidStatuses)
}

type Story struct {
	ID          uuid.UUID  `json:"id"`
	ProjectID   uuid.UUID  `json:"project_id"`
	EpicID      *uuid.UUID `json:"epic_id,omitempty"`
	Key         string     `json:"key"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Status      string     `json:"status"`
	Rank        int        `json:"rank"`
	Version     int64      `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func (s Story) Validate() error {
	if err := RequireNonEmpty("story.key", s.Key); err != nil {
		return err
	}
	if err := RequireNonEmpty("story.title", s.Title); err != nil {
		return err
	}
	return RequireOneOf("story.status", s.Status, ValidStatuses)
}

type Task struct {
	ID              uuid.UUID  `json:"id"`
	ProjectID       uuid.UUID  `json:"project_id"`
	EpicID          *uuid.UUID `json:"epic_id,omitempty"`
	StoryID         *uuid.UUID `json:"story_id,omitempty"`
	Title           string     `json:"title"`
	Description     string     `json:"description"`
	Status          string     `json:"status"`
	Priority        string     `json:"priority"`
	AssigneeUserID  string     `json:"assignee_user_id,omitempty"`
	AssigneeAgentID string     `json:"assignee_agent_id"`
	AssigneeType    string     `json:"assignee_type,omitempty"`
	ClaimedByUserID string     `json:"claimed_by_user_id"`
	DependencyReady bool       `json:"dependency_ready"`
	Rank            int        `json:"rank"`
	Version         int64      `json:"version"`
	StartedAt       *time.Time `json:"started_at,omitempty"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (t Task) Validate() error {
	if err := RequireNonEmpty("task.title", t.Title); err != nil {
		return err
	}
	if err := RequireOneOf("task.status", t.Status, ValidStatuses); err != nil {
		return err
	}
	if err := RequireOneOf("task.priority", t.Priority, ValidPriorities); err != nil {
		return err
	}
	if t.AssigneeType != "" {
		if err := RequireOneOf("task.assignee_type", t.AssigneeType, ValidAgentTypes); err != nil {
			return err
		}
	}
	if t.Status == StatusInProgress && t.AssigneeAgentID == AgentIdentifierUnassigned {
		return fmt.Errorf("task.assignee_agent_id is required while task is in progress")
	}
	return nil
}

type TaskDependency struct {
	TaskID          uuid.UUID `json:"task_id"`
	DependsOnTaskID uuid.UUID `json:"depends_on_task_id"`
	CreatedAt       time.Time `json:"created_at"`
}

type TaskEvent struct {
	ID        int64     `json:"id"`
	TaskID    uuid.UUID `json:"task_id"`
	ProjectID uuid.UUID `json:"project_id"`
	Type      string    `json:"type"`
	ActorType string    `json:"actor_type"`
	ActorID   string    `json:"actor_id"`
	Payload   []byte    `json:"payload"`
	CreatedAt time.Time `json:"created_at"`
}

type Filter struct {
	ProjectID        uuid.UUID  `json:"project_id"`
	EpicID           *uuid.UUID `json:"epic_id,omitempty"`
	StoryID          *uuid.UUID `json:"story_id,omitempty"`
	Status           []string   `json:"status,omitempty"`
	AssigneeAgentIDs []string   `json:"assignee_agent_ids,omitempty"`
	AssigneeUserIDs  []string   `json:"assignee_user_ids,omitempty"`
	Query            string     `json:"query,omitempty"`
}

type Presence struct {
	ProjectID     uuid.UUID  `json:"project_id"`
	UserID        string     `json:"user_id"`
	DisplayName   string     `json:"display_name"`
	Role          string     `json:"role"`
	ActiveTaskID  *uuid.UUID `json:"active_task_id,omitempty"`
	Connected     bool       `json:"connected"`
	LastSeenAt    time.Time  `json:"last_seen_at"`
	ConnectionTag string     `json:"connection_tag,omitempty"`
}

type AgentLog struct {
	ProjectID uuid.UUID  `json:"project_id"`
	TaskID    *uuid.UUID `json:"task_id,omitempty"`
	AgentID   string     `json:"agent_id"`
	AgentType string     `json:"agent_type"`
	Message   string     `json:"message"`
	CreatedAt time.Time  `json:"created_at"`
}

type BoardSnapshot struct {
	Project     Project      `json:"project"`
	Epics       []Epic       `json:"epics,omitempty"`
	Stories     []Story      `json:"stories,omitempty"`
	Tasks       []Task       `json:"tasks"`
	Members     []Membership `json:"members"`
	Presence    []Presence   `json:"presence,omitempty"`
	ViewerID    string       `json:"viewer_id,omitempty"`
	ViewerName  string       `json:"viewer_name,omitempty"`
	ViewerRole  string       `json:"viewer_role,omitempty"`
	Generated   time.Time    `json:"generated"`
	GeneratedAt time.Time    `json:"generated_at,omitempty"`
}
