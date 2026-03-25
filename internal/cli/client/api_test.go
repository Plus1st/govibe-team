package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	serverapi "github.com/0xtonytr/gopro/internal/server/api"
	"github.com/0xtonytr/gopro/internal/shared"
)

func TestAPIClientTasks(t *testing.T) {
	t.Parallel()

	httpClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/projects/project-1/tasks" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		raw, err := json.Marshal([]shared.Task{{
			ID:        mustParseTaskID(t, "11111111-1111-1111-1111-111111111111"),
			ProjectID: mustParseTaskID(t, "22222222-2222-2222-2222-222222222222"),
			Title:     "First",
			Status:    shared.StatusBacklog,
			Priority:  shared.PriorityMedium,
		}})
		if err != nil {
			t.Fatalf("Marshal() error = %v", err)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(string(raw))),
			Header:     make(http.Header),
		}, nil
	})}

	api := NewAPIClient("http://example.test", "project-1", "sam-dev", "Sam", shared.RoleDeveloper, StaticToken("abc"), httpClient)
	tasks, err := api.Tasks(context.Background())
	if err != nil {
		t.Fatalf("Tasks() error = %v", err)
	}
	if len(tasks) != 1 || tasks[0].ID != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("Tasks() = %#v", tasks)
	}
}

type stubService struct {
	tasks    []Task
	status   Status
	topology shared.SystemTopologyResponse
	err      error
}

func (s stubService) CloneProject(context.Context, string) (Project, error) { return Project{}, s.err }
func (s stubService) Ingest(context.Context, string) error                  { return s.err }
func (s stubService) Tasks(context.Context) ([]Task, error)                 { return s.tasks, s.err }
func (s stubService) Pick(context.Context) (Task, error)                    { return Task{}, s.err }
func (s stubService) Status(context.Context, string) (Status, error)        { return s.status, s.err }
func (s stubService) Topology(context.Context) (shared.SystemTopologyResponse, error) {
	return s.topology, s.err
}
func (s stubService) Done(context.Context, string) error    { return s.err }
func (s stubService) AddAgent(context.Context, Agent) error { return s.err }

func TestOfflineServiceFallsBackToCache(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cache := NewCache(dir)
	queue := NewQueue(filepath.Join(dir, "queue.json"))
	want := []Task{{ID: "cached", Title: "Cached", Status: TaskStatusBacklog}}
	if err := cache.Save("tasks", want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	service := NewOfflineService(stubService{err: ErrOffline}, cache, queue)
	got, err := service.Tasks(context.Background())
	if err != nil {
		t.Fatalf("Tasks() error = %v", err)
	}
	if len(got) != 1 || got[0].ID != "cached" {
		t.Fatalf("Tasks() = %#v", got)
	}
}

func TestAPIClientAgainstServerApp(t *testing.T) {
	t.Parallel()

	app := serverapi.NewDefaultApp(shared.DefaultServerConfig())
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: app.Handler()}}

	resp, err := httpClient.Do(newJSONRequest(t, http.MethodPost, "http://example.test/api/projects", `{"key":"OPS","name":"Ops Board","description":"test"}`))
	if err != nil {
		t.Fatalf("create project request error = %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project status = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	discovery := NewAPIClient("http://example.test", "", "sam-dev", "Sam", shared.RolePM, nil, httpClient)
	project, err := discovery.CloneProject(context.Background(), "OPS")
	if err != nil {
		t.Fatalf("CloneProject() error = %v", err)
	}

	pmAPI := NewAPIClient("http://example.test", project.ID, "sam-dev", "Sam", shared.RolePM, nil, httpClient)
	if err := pmAPI.Ingest(context.Background(), "# Payments\n## Checkout\n- Build API\n- Test API depends on Build API"); err != nil {
		t.Fatalf("Ingest() error = %v", err)
	}

	api := NewAPIClient("http://example.test", project.ID, "sam-dev", "Sam", shared.RolePM, nil, httpClient)
	tasks, err := api.Tasks(context.Background())
	if err != nil {
		t.Fatalf("Tasks() error = %v", err)
	}
	if len(tasks) == 0 {
		t.Fatal("expected ingested tasks")
	}
	readyCount := 0
	for _, task := range tasks {
		if task.Status == TaskStatusReady {
			readyCount++
		}
	}
	if readyCount == 0 {
		t.Fatalf("expected at least one ready task after ingest, got %#v", tasks)
	}

	task, err := api.Pick(context.Background())
	if err != nil {
		t.Fatalf("Pick() error = %v", err)
	}
	if task.Status == TaskStatusBlocked || task.Status == TaskStatusDone {
		t.Fatalf("Pick() returned non-actionable task %#v", task)
	}

	if err := api.Done(context.Background(), task.ID); err != nil {
		t.Fatalf("Done() error = %v", err)
	}

	status, err := api.Status(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("Status() error = %v", err)
	}
	if status.Project.ID != project.ID {
		t.Fatalf("status.Project.ID = %q, want %q", status.Project.ID, project.ID)
	}
	if status.LastSyncUTC == "" {
		t.Fatal("expected LastSyncUTC for task status lookup")
	}
}

func TestPickPrefersReadyTaskWithHigherPriority(t *testing.T) {
	t.Parallel()

	httpClient := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		raw, err := json.Marshal([]shared.Task{
			{
				ID:        mustParseTaskID(t, "11111111-1111-1111-1111-111111111111"),
				ProjectID: mustParseTaskID(t, "22222222-2222-2222-2222-222222222222"),
				Title:     "Backlog item",
				Status:    shared.StatusBacklog,
				Priority:  shared.PriorityUrgent,
			},
			{
				ID:        mustParseTaskID(t, "33333333-3333-3333-3333-333333333333"),
				ProjectID: mustParseTaskID(t, "22222222-2222-2222-2222-222222222222"),
				Title:     "Ready medium",
				Status:    shared.StatusReady,
				Priority:  shared.PriorityMedium,
			},
			{
				ID:        mustParseTaskID(t, "44444444-4444-4444-4444-444444444444"),
				ProjectID: mustParseTaskID(t, "22222222-2222-2222-2222-222222222222"),
				Title:     "Ready high",
				Status:    shared.StatusReady,
				Priority:  shared.PriorityHigh,
			},
		})
		if err != nil {
			t.Fatalf("Marshal() error = %v", err)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(string(raw))),
			Header:     make(http.Header),
		}, nil
	})}

	api := NewAPIClient("http://example.test", "project-1", "sam-dev", "Sam", shared.RoleDeveloper, StaticToken("abc"), httpClient)
	task, err := api.Pick(context.Background())
	if err != nil {
		t.Fatalf("Pick() error = %v", err)
	}
	if task.ID != "44444444-4444-4444-4444-444444444444" {
		t.Fatalf("Pick() task.ID = %q", task.ID)
	}
}

func TestNewWSClientBuildsProjectScopedURL(t *testing.T) {
	t.Parallel()

	ws := NewWSClient("https://example.test/", "project-1", "token", "sam-dev", "developer")
	if ws.url != "wss://example.test/api/projects/project-1/ws" {
		t.Fatalf("ws.url = %q", ws.url)
	}
	if got := ws.header.Get("Authorization"); got != "Bearer token" {
		t.Fatalf("Authorization header = %q", got)
	}
	if got := ws.header.Get("X-User-ID"); got != "sam-dev" {
		t.Fatalf("X-User-ID = %q", got)
	}
}

func TestAPIClientTopologyAgainstServerApp(t *testing.T) {
	t.Parallel()

	app := serverapi.NewDefaultApp(shared.DefaultServerConfig())
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: app.Handler()}}

	resp, err := httpClient.Do(newJSONRequest(t, http.MethodPost, "http://example.test/api/projects", `{"key":"TOPO","name":"Topology","description":"test"}`))
	if err != nil {
		t.Fatalf("create project request error = %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project status = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	discovery := NewAPIClient("http://example.test", "", "sam-dev", "Sam", shared.RolePM, nil, httpClient)
	project, err := discovery.CloneProject(context.Background(), "TOPO")
	if err != nil {
		t.Fatalf("CloneProject() error = %v", err)
	}

	api := NewAPIClient("http://example.test", project.ID, "sam-dev", "Sam", shared.RolePM, nil, httpClient)
	if err := api.Ingest(context.Background(), "# Topology\n## Control Plane\n- Build orchestrator endpoint"); err != nil {
		t.Fatalf("Ingest() error = %v", err)
	}

	topology, err := api.Topology(context.Background())
	if err != nil {
		t.Fatalf("Topology() error = %v", err)
	}
	if topology.ProjectID.String() != project.ID {
		t.Fatalf("topology.ProjectID = %q, want %q", topology.ProjectID, project.ID)
	}
	if len(topology.Agents) == 0 && len(topology.UnassignedIDs) == 0 {
		t.Fatalf("expected agent or unassigned topology nodes, got %#v", topology)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type handlerRoundTripper struct {
	handler http.Handler
}

func (h handlerRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, r)
	return rec.Result(), nil
}

func newJSONRequest(t *testing.T, method, url, body string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	req.Header.Set("Authorization", "Bearer sam-dev:pm")
	req.Header.Set("Content-Type", "application/json")
	return req
}

func mustParseTaskID(t *testing.T, raw string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(raw)
	if err != nil {
		t.Fatalf("uuid.Parse(%q) error = %v", raw, err)
	}
	return id
}
