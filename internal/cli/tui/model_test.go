package tui

import (
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/google/uuid"

	"github.com/0xtonytr/gopro/internal/cli/client"
	"github.com/0xtonytr/gopro/internal/shared"
)

func TestModelViewAndReconnect(t *testing.T) {
	t.Parallel()
	model := NewModel([]client.Task{{ID: "1", Title: "Board task", Status: client.TaskStatusBacklog}})
	updated, _ := model.Update(ConnectionLostMsg{})
	m := updated.(Model)
	if !m.Reconnect {
		t.Fatal("Reconnect = false")
	}
	if !strings.Contains(m.View(), "Board task") {
		t.Fatalf("View() = %q", m.View())
	}
}

func TestModelReconnectedClearsReconnectFlag(t *testing.T) {
	t.Parallel()

	model := NewModel(nil)
	updated, _ := model.Update(ConnectionLostMsg{})
	model = updated.(Model)
	updated, _ = model.Update(ReconnectedMsg{})
	model = updated.(Model)
	if model.Reconnect {
		t.Fatal("Reconnect = true")
	}
	if model.LastMessage != "reconnected" {
		t.Fatalf("LastMessage = %q", model.LastMessage)
	}
}

func TestModelAppliesTaskEvent(t *testing.T) {
	t.Parallel()
	model := NewModel(nil)
	payload, _ := json.Marshal(shared.Task{ID: uuid.New(), Title: "Updated", Status: shared.StatusInProgress})
	updated, _ := model.Update(EventMsg(client.Event{Type: "task.updated", Data: payload}))
	m := updated.(Model)
	if len(m.Tasks) != 1 || m.Tasks[0].Title != "Updated" {
		t.Fatalf("Tasks = %#v", m.Tasks)
	}
}

func TestModelNavigation(t *testing.T) {
	t.Parallel()
	model := NewModel([]client.Task{
		{ID: "1", Title: "One", Status: client.TaskStatusBacklog},
		{ID: "2", Title: "Two", Status: client.TaskStatusBacklog},
	})
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	m := updated.(Model)
	if m.Selected != 1 {
		t.Fatalf("Selected = %d", m.Selected)
	}
}

func TestModelAppliesBoardRefresh(t *testing.T) {
	t.Parallel()
	model := NewModel(nil)
	taskID := uuid.New()
	board := shared.BoardSnapshot{
		Tasks: []shared.Task{{ID: taskID, Title: "Refreshed", Status: shared.StatusReady}},
	}
	payload, _ := json.Marshal(board)
	updated, _ := model.Update(EventMsg(client.Event{Type: "board.refresh", Data: payload}))
	m := updated.(Model)
	if len(m.Tasks) != 1 || m.Tasks[0].ID != taskID.String() {
		t.Fatalf("Tasks = %#v", m.Tasks)
	}
}

func TestModelAppliesTasksUpdatedEvent(t *testing.T) {
	t.Parallel()

	model := NewModel(nil)
	payload, _ := json.Marshal([]client.Task{{ID: "1", Title: "Queued", Status: client.TaskStatusReady}})
	updated, _ := model.Update(EventMsg(client.Event{Type: "tasks.updated", Data: payload}))
	model = updated.(Model)
	if len(model.Tasks) != 1 || model.Tasks[0].Title != "Queued" {
		t.Fatalf("Tasks = %#v", model.Tasks)
	}
}

func TestModelFilteredMatchesDescription(t *testing.T) {
	t.Parallel()

	model := NewModel([]client.Task{
		{ID: "1", Title: "Alpha", Description: "first item", Status: client.TaskStatusBacklog},
		{ID: "2", Title: "Beta", Description: "needs database migration", Status: client.TaskStatusBacklog},
	})
	model.Filter = "migration"
	filtered := model.filtered()
	if len(filtered) != 1 || filtered[0].ID != "2" {
		t.Fatalf("filtered = %#v", filtered)
	}
}
