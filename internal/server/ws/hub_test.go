package ws

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/0xtonytr/gopro/internal/server/auth"
)

func TestHubPublishIncludesPayloadAndData(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	projectID := uuid.New()
	hub := &Hub{
		bus:      NewMemoryBus(),
		clients:  make(map[uuid.UUID]map[*client]struct{}),
		presence: make(map[uuid.UUID]map[string]struct{}),
	}
	hub.mu.Lock()
	c := &client{projectID: projectID, userID: "alice", send: make(chan []byte, 1)}
	hub.clients[projectID] = map[*client]struct{}{c: {}}
	hub.mu.Unlock()

	go hub.fanout(ctx)
	time.Sleep(50 * time.Millisecond)

	payload := map[string]any{"id": "T-1"}
	if err := hub.Publish(ctx, projectID, "task.updated", payload); err != nil {
		t.Fatalf("Publish() error = %v", err)
	}

	select {
	case raw := <-c.send:
		var envelope map[string]any
		if err := json.Unmarshal(raw, &envelope); err != nil {
			t.Fatalf("Unmarshal() error = %v", err)
		}
		if envelope["type"] != "task.updated" {
			t.Fatalf("type = %#v", envelope["type"])
		}
		if envelope["data"] == nil || envelope["payload"] == nil {
			t.Fatalf("expected both data and payload fields, got %#v", envelope)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fanout")
	}
}

func TestServeHTTPRejectsUnauthenticatedRequest(t *testing.T) {
	t.Parallel()

	hub := NewHub(context.Background(), NewMemoryBus())
	req := httptest.NewRequest(http.MethodGet, "/ws?project_id="+uuid.NewString(), nil)
	rec := httptest.NewRecorder()

	hub.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected unauthorized, got %d", rec.Code)
	}
}

func TestServeHTTPRejectsInvalidProjectID(t *testing.T) {
	t.Parallel()

	hub := NewHub(context.Background(), NewMemoryBus())
	req := httptest.NewRequest(http.MethodGet, "/ws?project_id=bad-id", nil)
	req = req.WithContext(auth.ContextWithPrincipal(req.Context(), auth.Principal{
		UserID:        "alice",
		Role:          "viewer",
		Authenticated: true,
	}))
	rec := httptest.NewRecorder()

	hub.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected bad request, got %d", rec.Code)
	}
}

func TestHookCallbacksReceivePresenceTransitions(t *testing.T) {
	t.Parallel()

	projectID := uuid.New()
	hub := &Hub{
		bus:      NewMemoryBus(),
		clients:  make(map[uuid.UUID]map[*client]struct{}),
		presence: make(map[uuid.UUID]map[string]struct{}),
	}

	var connectedUser string
	var disconnectedUser string
	var snapshots [][]string

	hub.SetHooks(
		func(_ context.Context, gotProjectID uuid.UUID, userID string) {
			if gotProjectID != projectID {
				t.Fatalf("unexpected projectID %s", gotProjectID)
			}
			connectedUser = userID
		},
		func(_ context.Context, gotProjectID uuid.UUID, userID string) {
			if gotProjectID != projectID {
				t.Fatalf("unexpected projectID %s", gotProjectID)
			}
			disconnectedUser = userID
		},
		func(_ context.Context, gotProjectID uuid.UUID, onlineUsers []string) {
			if gotProjectID != projectID {
				t.Fatalf("unexpected projectID %s", gotProjectID)
			}
			snapshots = append(snapshots, append([]string(nil), onlineUsers...))
		},
	)

	client := &client{projectID: projectID, userID: "alice", send: make(chan []byte, 1)}
	hub.addClient(client)
	hub.removeClient(client)

	if connectedUser != "alice" {
		t.Fatalf("connectedUser = %q", connectedUser)
	}
	if disconnectedUser != "alice" {
		t.Fatalf("disconnectedUser = %q", disconnectedUser)
	}
	if len(snapshots) != 2 {
		t.Fatalf("expected 2 snapshots, got %d", len(snapshots))
	}
	if !containsString(snapshots[0], "alice") {
		t.Fatalf("expected alice in first snapshot, got %#v", snapshots[0])
	}
	if len(snapshots[1]) != 0 {
		t.Fatalf("expected empty snapshot after disconnect, got %#v", snapshots[1])
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
