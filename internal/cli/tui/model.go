package tui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/0xtonytr/gopro/internal/cli/client"
	"github.com/0xtonytr/gopro/internal/shared"
)

type Model struct {
	Tasks       []client.Task
	Filter      string
	Selected    int
	Reconnect   bool
	LastMessage string
}

type TasksLoadedMsg []client.Task
type ConnectionLostMsg struct{}
type ReconnectedMsg struct{}
type EventMsg client.Event

func NewModel(tasks []client.Task) Model {
	return Model{Tasks: tasks}
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "j", "down":
			if m.Selected < len(m.filtered())-1 {
				m.Selected++
			}
		case "k", "up":
			if m.Selected > 0 {
				m.Selected--
			}
		case "/":
			m.LastMessage = "type filter externally"
		}
	case TasksLoadedMsg:
		m.Tasks = []client.Task(msg)
	case ConnectionLostMsg:
		m.Reconnect = true
		m.LastMessage = "connection lost"
	case ReconnectedMsg:
		m.Reconnect = false
		m.LastMessage = "reconnected"
	case EventMsg:
		m = applyEvent(m, client.Event(msg))
	}
	return m, nil
}

func (m Model) View() string {
	cols := []struct {
		title  string
		status client.TaskStatus
	}{
		{"Backlog", client.TaskStatusBacklog},
		{"Ready", client.TaskStatusReady},
		{"In Progress", client.TaskStatusInProgress},
		{"Review", client.TaskStatusReview},
		{"Blocked", client.TaskStatusBlocked},
		{"Done", client.TaskStatusDone},
	}
	var b strings.Builder
	if m.Reconnect {
		b.WriteString("[offline, reconnecting]\n")
	}
	if m.Filter != "" {
		b.WriteString(fmt.Sprintf("filter: %s\n", m.Filter))
	}
	filtered := m.filtered()
	for _, col := range cols {
		b.WriteString(col.title + ":\n")
		for _, task := range filtered {
			if task.Status != col.status {
				continue
			}
			cursor := " "
			if slices.IndexFunc(filtered, func(t client.Task) bool { return t.ID == task.ID }) == m.Selected {
				cursor = ">"
			}
			b.WriteString(fmt.Sprintf("%s [%s] %s\n", cursor, task.ID, task.Title))
		}
	}
	if m.LastMessage != "" {
		b.WriteString("\n" + m.LastMessage)
	}
	return strings.TrimSpace(b.String())
}

func (m Model) filtered() []client.Task {
	if m.Filter == "" {
		return append([]client.Task(nil), m.Tasks...)
	}
	out := make([]client.Task, 0, len(m.Tasks))
	for _, task := range m.Tasks {
		if strings.Contains(strings.ToLower(task.Title), strings.ToLower(m.Filter)) ||
			strings.Contains(strings.ToLower(task.Description), strings.ToLower(m.Filter)) {
			out = append(out, task)
		}
	}
	return out
}

func applyEvent(m Model, event client.Event) Model {
	switch event.Type {
	case "board.refresh", "board.snapshot":
		var snapshot shared.BoardSnapshot
		if err := json.Unmarshal(event.Data, &snapshot); err == nil {
			m.Tasks = convertTasks(snapshot.Tasks)
			m.LastMessage = "board refreshed"
		}
	case "task.created", "task.updated", "task.claimed":
		var task shared.Task
		if err := json.Unmarshal(event.Data, &task); err == nil {
			updated := convertTask(task)
			for i, existing := range m.Tasks {
				if existing.ID == updated.ID {
					m.Tasks[i] = updated
					m.LastMessage = event.Type
					return m
				}
			}
			m.Tasks = append(m.Tasks, updated)
			m.LastMessage = event.Type
		}
	case "presence.update":
		m.LastMessage = "presence updated"
	default:
		if event.Type == "tasks.updated" {
			var tasks []client.Task
			if err := json.Unmarshal(event.Data, &tasks); err == nil {
				m.Tasks = tasks
			}
		}
	}
	return m
}

func convertTasks(tasks []shared.Task) []client.Task {
	out := make([]client.Task, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, convertTask(task))
	}
	return out
}

func convertTask(task shared.Task) client.Task {
	return client.Task{
		ID:          task.ID.String(),
		Title:       task.Title,
		Description: task.Description,
		Status:      client.TaskStatus(task.Status),
		Priority:    task.Priority,
		Assignee:    task.AssigneeUserID,
		ProjectID:   task.ProjectID.String(),
		Version:     task.Version,
		UpdatedAt:   task.UpdatedAt,
	}
}
