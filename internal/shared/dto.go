package shared

import "github.com/google/uuid"

type CreateProjectRequest struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type CreateEpicRequest struct {
	ProjectID   uuid.UUID `json:"project_id"`
	Key         string    `json:"key"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
}

type CreateStoryRequest struct {
	ProjectID   uuid.UUID  `json:"project_id"`
	EpicID      *uuid.UUID `json:"epic_id,omitempty"`
	Key         string     `json:"key"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
}

type CreateTaskRequest struct {
	ProjectID   uuid.UUID  `json:"project_id"`
	EpicID      *uuid.UUID `json:"epic_id,omitempty"`
	StoryID     *uuid.UUID `json:"story_id,omitempty"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Status      string     `json:"status,omitempty"`
	Priority    string     `json:"priority"`
}

type ClaimTaskRequest struct {
	TaskID        uuid.UUID `json:"task_id"`
	AgentID       string    `json:"agent_id"`
	ClaimedBy     string    `json:"claimed_by"`
	ExpectVersion int64     `json:"expect_version"`
}

type UpdateTaskStatusRequest struct {
	TaskID        uuid.UUID `json:"task_id"`
	Status        string    `json:"status"`
	ActorID       string    `json:"actor_id"`
	ActorType     string    `json:"actor_type"`
	ExpectVersion int64     `json:"expect_version"`
}

type UpdateTaskRequest struct {
	Title           *string `json:"title,omitempty"`
	Description     *string `json:"description,omitempty"`
	Status          *string `json:"status,omitempty"`
	Priority        *string `json:"priority,omitempty"`
	AssigneeUserID  *string `json:"assignee_user_id,omitempty"`
	AssigneeAgentID *string `json:"assignee_agent_id,omitempty"`
	AssigneeType    *string `json:"assignee_type,omitempty"`
	ClaimedByUserID *string `json:"claimed_by_user_id,omitempty"`
	ExpectVersion   int64   `json:"expect_version"`
}

type ProjectListResponse struct {
	Projects []Project `json:"projects"`
}

type BoardResponse struct {
	Snapshot BoardSnapshot `json:"snapshot"`
}

type TaskResponse struct {
	Task Task `json:"task"`
}

type PresenceResponse struct {
	Presence []Presence `json:"presence"`
}

type AgentLogResponse struct {
	Logs []AgentLog `json:"logs"`
}

type SystemTopologyResponse struct {
	ProjectID     uuid.UUID            `json:"project_id"`
	GeneratedAt   int64                `json:"generated_at_unix"`
	Orchestrator  OrchestratorTopology `json:"orchestrator"`
	Agents        []AgentTopology      `json:"agents"`
	UnassignedIDs []uuid.UUID          `json:"unassigned_task_ids,omitempty"`
}

type OrchestratorTopology struct {
	PendingActions  []OrchestratorAction `json:"pending_actions,omitempty"`
	AutoReadyCount  int                  `json:"auto_ready_count"`
	OverdueCount    int                  `json:"overdue_count"`
	EscalationCount int                  `json:"escalation_count"`
}

type OrchestratorAction struct {
	Type        string    `json:"type"`
	TaskID      uuid.UUID `json:"task_id,omitempty"`
	Description string    `json:"description"`
}

type AgentTopology struct {
	ID            string             `json:"id"`
	Type          string             `json:"type"`
	UserID        string             `json:"user_id,omitempty"`
	DisplayName   string             `json:"display_name,omitempty"`
	Role          string             `json:"role,omitempty"`
	Online        bool               `json:"online"`
	TaskIDs       []uuid.UUID        `json:"task_ids,omitempty"`
	ActiveTaskIDs []uuid.UUID        `json:"active_task_ids,omitempty"`
	RecentLogs    []AgentLog         `json:"recent_logs,omitempty"`
	SubAgents     []SubAgentTopology `json:"sub_agents,omitempty"`
}

type SubAgentTopology struct {
	ID              string     `json:"id"`
	ParentAgentID   string     `json:"parent_agent_id"`
	TaskID          uuid.UUID  `json:"task_id"`
	StoryID         *uuid.UUID `json:"story_id,omitempty"`
	Title           string     `json:"title"`
	Status          string     `json:"status"`
	Priority        string     `json:"priority"`
	DependencyReady bool       `json:"dependency_ready"`
}

type TaskCreatedEvent struct {
	ProjectID uuid.UUID `json:"project_id"`
	Task      Task      `json:"task"`
}

type TaskUpdatedEvent struct {
	ProjectID uuid.UUID `json:"project_id"`
	Task      Task      `json:"task"`
}

type BoardRefreshEvent struct {
	ProjectID uuid.UUID     `json:"project_id"`
	Snapshot  BoardSnapshot `json:"snapshot"`
}

type PresenceUpdateEvent struct {
	ProjectID uuid.UUID  `json:"project_id"`
	Presence  []Presence `json:"presence"`
}

type AgentLogEvent struct {
	ProjectID uuid.UUID `json:"project_id"`
	Log       AgentLog  `json:"log"`
}
