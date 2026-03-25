package shared

const (
	RoleOwner     = "owner"
	RolePM        = "pm"
	RoleDeveloper = "developer"
	RoleAdmin     = "admin"
	RoleManager   = "manager"
	RoleMember    = "member"
	RoleViewer    = "viewer"

	StatusBacklog    = "backlog"
	StatusPlanned    = "planned"
	StatusReady      = "ready"
	StatusBlocked    = "blocked"
	StatusInProgress = "in_progress"
	StatusReview     = "review"
	StatusDone       = "done"
	StatusArchived   = "archived"

	PriorityLow    = "low"
	PriorityMedium = "medium"
	PriorityHigh   = "high"
	PriorityUrgent = "urgent"

	AgentTypeCodex      = "codex"
	AgentTypeClaudeCode = "claude-code"
	AgentTypeManual     = "manual"
	AgentTypeCustom     = "custom"

	AgentIdentifierUnassigned = "unassigned"

	WebSocketEventBoardSnapshot  = "board.snapshot"
	WebSocketEventTaskUpdated    = "task.updated"
	WebSocketEventTaskClaimed    = "task.claimed"
	WebSocketEventTaskCreated    = "task.created"
	WebSocketEventBoardRefresh   = "board.refresh"
	WebSocketEventPresenceUpdate = "presence.update"
	WebSocketEventAgentLog       = "agent.log"
)

var (
	ValidRoles = []string{
		RoleOwner,
		RolePM,
		RoleDeveloper,
		RoleViewer,
	}

	BoardStatuses = []string{
		StatusBacklog,
		StatusReady,
		StatusInProgress,
		StatusReview,
		StatusDone,
		StatusBlocked,
	}

	ValidStatuses = []string{
		StatusBacklog,
		StatusReady,
		StatusBlocked,
		StatusInProgress,
		StatusReview,
		StatusDone,
	}

	ValidPriorities = []string{
		PriorityLow,
		PriorityMedium,
		PriorityHigh,
		PriorityUrgent,
	}

	ValidAgentTypes = []string{
		AgentTypeCodex,
		AgentTypeClaudeCode,
		AgentTypeManual,
		AgentTypeCustom,
	}
)
