package client

import "time"

type TaskStatus string

const (
	TaskStatusBacklog    TaskStatus = "backlog"
	TaskStatusReady      TaskStatus = "ready"
	TaskStatusInProgress TaskStatus = "in_progress"
	TaskStatusReview     TaskStatus = "review"
	TaskStatusBlocked    TaskStatus = "blocked"
	TaskStatusDone       TaskStatus = "done"
)

type Task struct {
	ID           string     `json:"id"`
	Title        string     `json:"title"`
	Description  string     `json:"description,omitempty"`
	Status       TaskStatus `json:"status"`
	Priority     string     `json:"priority,omitempty"`
	Assignee     string     `json:"assignee,omitempty"`
	Branch       string     `json:"branch,omitempty"`
	ProjectID    string     `json:"project_id,omitempty"`
	Dependencies []string   `json:"dependencies,omitempty"`
	Version      int64      `json:"version,omitempty"`
	UpdatedAt    time.Time  `json:"updated_at,omitempty"`
}

type Project struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	RepoURL string `json:"repo_url,omitempty"`
}

type Agent struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Command  string `json:"command"`
	Template string `json:"template,omitempty"`
}

type Status struct {
	Project     Project `json:"project"`
	TotalTasks  int     `json:"total_tasks"`
	DoneTasks   int     `json:"done_tasks"`
	QueuedOps   int     `json:"queued_ops"`
	LastSyncUTC string  `json:"last_sync_utc,omitempty"`
}

type QueuedMutation struct {
	ID        string         `json:"id"`
	Kind      string         `json:"kind"`
	Payload   map[string]any `json:"payload"`
	CreatedAt time.Time      `json:"created_at"`
}
