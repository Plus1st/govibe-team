package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xtonytr/gopro/internal/cli/client"
	serverapi "github.com/0xtonytr/gopro/internal/server/api"
	"github.com/0xtonytr/gopro/internal/shared"
)

func TestCLIClientProjectLifecycleAgainstServerApp(t *testing.T) {
	t.Parallel()

	app := serverapi.NewDefaultApp(shared.DefaultServerConfig())
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: app.Handler()}}

	createResp, err := httpClient.Do(newJSONRequest(t, http.MethodPost, "http://example.test/api/projects", `{"key":"INT","name":"Integration","description":"test"}`))
	if err != nil {
		t.Fatalf("create project request error = %v", err)
	}
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("create project status = %d", createResp.StatusCode)
	}
	_ = createResp.Body.Close()

	discovery := client.NewAPIClient("http://example.test", "", "sam-dev", "Sam", shared.RolePM, nil, httpClient)
	project, err := discovery.CloneProject(context.Background(), "INT")
	if err != nil {
		t.Fatalf("CloneProject() error = %v", err)
	}

	pmClient := client.NewAPIClient("http://example.test", project.ID, "sam-dev", "Sam", shared.RolePM, nil, httpClient)
	if err := pmClient.Ingest(context.Background(), "# Payments\n## Checkout\n- Build API\n- Test API depends on Build API"); err != nil {
		t.Fatalf("Ingest() error = %v", err)
	}

	tasks, err := pmClient.Tasks(context.Background())
	if err != nil {
		t.Fatalf("Tasks() error = %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(tasks))
	}

	task, err := pmClient.Pick(context.Background())
	if err != nil {
		t.Fatalf("Pick() error = %v", err)
	}
	if task.Status != client.TaskStatusReady {
		t.Fatalf("Pick() returned status %q", task.Status)
	}

	if err := pmClient.Done(context.Background(), task.ID); err != nil {
		t.Fatalf("Done() error = %v", err)
	}

	status, err := pmClient.Status(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("Status() error = %v", err)
	}
	if status.Project.ID != project.ID {
		t.Fatalf("status.Project.ID = %q, want %q", status.Project.ID, project.ID)
	}
	if status.DoneTasks != 1 {
		t.Fatalf("DoneTasks = %d, want 1", status.DoneTasks)
	}
}

func TestViewerClientCannotMutateServerState(t *testing.T) {
	t.Parallel()

	app := serverapi.NewDefaultApp(shared.DefaultServerConfig())
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: app.Handler()}}

	createResp, err := httpClient.Do(newJSONRequest(t, http.MethodPost, "http://example.test/api/projects", `{"key":"RBAC","name":"RBAC","description":"test"}`))
	if err != nil {
		t.Fatalf("create project request error = %v", err)
	}
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("create project status = %d", createResp.StatusCode)
	}
	_ = createResp.Body.Close()

	discovery := client.NewAPIClient("http://example.test", "", "sam-dev", "Sam", shared.RolePM, nil, httpClient)
	project, err := discovery.CloneProject(context.Background(), "RBAC")
	if err != nil {
		t.Fatalf("CloneProject() error = %v", err)
	}

	viewerClient := client.NewAPIClient("http://example.test", project.ID, "taylor-viewer", "Taylor", shared.RoleViewer, nil, httpClient)
	err = viewerClient.Ingest(context.Background(), "# Ops\n## Workflow\n- Create board")
	if err == nil {
		t.Fatal("Ingest() error = nil, want non-nil")
	}
	if !strings.Contains(err.Error(), "403") {
		t.Fatalf("Ingest() error = %v, want 403", err)
	}
}

func TestOfflineServiceUsesCachedStatusAndQueuedOpsAfterLiveSync(t *testing.T) {
	t.Parallel()

	app := serverapi.NewDefaultApp(shared.DefaultServerConfig())
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: app.Handler()}}

	createResp, err := httpClient.Do(newJSONRequest(t, http.MethodPost, "http://example.test/api/projects", `{"key":"CACHE","name":"Cache","description":"test"}`))
	if err != nil {
		t.Fatalf("create project request error = %v", err)
	}
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("create project status = %d", createResp.StatusCode)
	}
	_ = createResp.Body.Close()

	discovery := client.NewAPIClient("http://example.test", "", "sam-dev", "Sam", shared.RolePM, nil, httpClient)
	project, err := discovery.CloneProject(context.Background(), "CACHE")
	if err != nil {
		t.Fatalf("CloneProject() error = %v", err)
	}

	pmClient := client.NewAPIClient("http://example.test", project.ID, "sam-dev", "Sam", shared.RolePM, nil, httpClient)
	if err := pmClient.Ingest(context.Background(), "# Platform\n## Auth\n- Build API"); err != nil {
		t.Fatalf("Ingest() error = %v", err)
	}

	cache := client.NewCache(filepath.Join(t.TempDir(), "cache"))
	queue := client.NewQueue(filepath.Join(t.TempDir(), "queue", "queue.json"))
	offline := client.NewOfflineService(pmClient, cache, queue)

	liveStatus, err := offline.Status(context.Background(), "")
	if err != nil {
		t.Fatalf("Status() live error = %v", err)
	}
	if liveStatus.Project.ID != project.ID {
		t.Fatalf("liveStatus.Project.ID = %q, want %q", liveStatus.Project.ID, project.ID)
	}

	if _, err := queue.Enqueue("done", map[string]any{"task_id": "task-1"}); err != nil {
		t.Fatalf("Enqueue() error = %v", err)
	}

	fallback := client.NewOfflineService(errStatusService{err: client.ErrOffline}, cache, queue)
	cachedStatus, err := fallback.Status(context.Background(), "")
	if err != nil {
		t.Fatalf("Status() cached error = %v", err)
	}
	if cachedStatus.Project.ID != project.ID {
		t.Fatalf("cachedStatus.Project.ID = %q, want %q", cachedStatus.Project.ID, project.ID)
	}
	if cachedStatus.QueuedOps != 1 {
		t.Fatalf("QueuedOps = %d, want 1", cachedStatus.QueuedOps)
	}
}

func TestClientEventParsesServerEnvelopeShape(t *testing.T) {
	t.Parallel()

	raw, err := json.Marshal(map[string]any{
		"type":       shared.WebSocketEventTaskUpdated,
		"timestamp":  time.Now().UTC(),
		"project_id": "project-1",
		"payload": map[string]any{
			"id":    "task-1",
			"title": "Ship API",
		},
	})
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}

	var event client.Event
	if err := json.Unmarshal(raw, &event); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if event.Type != shared.WebSocketEventTaskUpdated {
		t.Fatalf("event.Type = %q", event.Type)
	}
	if string(event.Data) != `{"id":"task-1","title":"Ship API"}` {
		t.Fatalf("event.Data = %s", string(event.Data))
	}
}

func TestCLIClientTopologyAgainstServerApp(t *testing.T) {
	t.Parallel()

	app := serverapi.NewDefaultApp(shared.DefaultServerConfig())
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: app.Handler()}}

	createResp, err := httpClient.Do(newJSONRequest(t, http.MethodPost, "http://example.test/api/projects", `{"key":"GRAPH","name":"Graph","description":"test"}`))
	if err != nil {
		t.Fatalf("create project request error = %v", err)
	}
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("create project status = %d", createResp.StatusCode)
	}
	_ = createResp.Body.Close()

	discovery := client.NewAPIClient("http://example.test", "", "sam-dev", "Sam", shared.RolePM, nil, httpClient)
	project, err := discovery.CloneProject(context.Background(), "GRAPH")
	if err != nil {
		t.Fatalf("CloneProject() error = %v", err)
	}

	pmClient := client.NewAPIClient("http://example.test", project.ID, "sam-dev", "Sam", shared.RolePM, nil, httpClient)
	if err := pmClient.Ingest(context.Background(), "# Control\n## Agents\n- Build topology endpoint"); err != nil {
		t.Fatalf("Ingest() error = %v", err)
	}

	topology, err := pmClient.Topology(context.Background())
	if err != nil {
		t.Fatalf("Topology() error = %v", err)
	}
	if topology.ProjectID.String() != project.ID {
		t.Fatalf("topology.ProjectID = %q, want %q", topology.ProjectID, project.ID)
	}
	if len(topology.Agents) == 0 && len(topology.UnassignedIDs) == 0 {
		t.Fatalf("expected topology graph data, got %#v", topology)
	}
}

type errStatusService struct {
	err error
}

func (s errStatusService) CloneProject(context.Context, string) (client.Project, error) {
	return client.Project{}, s.err
}
func (s errStatusService) Ingest(context.Context, string) error         { return s.err }
func (s errStatusService) Tasks(context.Context) ([]client.Task, error) { return nil, s.err }
func (s errStatusService) Pick(context.Context) (client.Task, error)    { return client.Task{}, s.err }
func (s errStatusService) Status(context.Context, string) (client.Status, error) {
	return client.Status{}, s.err
}
func (s errStatusService) Topology(context.Context) (shared.SystemTopologyResponse, error) {
	return shared.SystemTopologyResponse{}, s.err
}
func (s errStatusService) Done(context.Context, string) error { return s.err }
func (s errStatusService) AddAgent(context.Context, client.Agent) error {
	return s.err
}

var _ client.Service = errStatusService{err: errors.New("offline")}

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
