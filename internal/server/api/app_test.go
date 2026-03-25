package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"github.com/0xtonytr/gopro/internal/server/orchestrator"
	"github.com/0xtonytr/gopro/internal/shared"
)

func TestProjectTaskLifecycle(t *testing.T) {
	t.Parallel()

	app := NewDefaultApp(shared.DefaultServerConfig())

	project := createProject(t, app, `{"key":"OPS","name":"Ops Board","description":"test"}`)
	task := createTask(t, app, project.ID, `{"title":"Ship API","description":"critical","priority":"high"}`)

	resp := authedRequest(t, app, http.MethodPost, "/api/tasks/"+task.ID.String()+"/status", `{"status":"in_progress","actor_id":"alice","actor_type":"user","expect_version":1}`)
	if resp.Code != http.StatusConflict {
		t.Fatalf("expected conflict before claim, got %d", resp.Code)
	}

	resp = authedRequest(t, app, http.MethodPost, "/api/tasks/"+task.ID.String()+"/claim", `{"agent_id":"agent-c","claimed_by":"alice","expect_version":1}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("claim task: unexpected status %d", resp.Code)
	}

	resp = authedRequest(t, app, http.MethodPost, "/api/tasks/"+task.ID.String()+"/status", `{"status":"in_progress","actor_id":"alice","actor_type":"user","expect_version":2}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("start task: unexpected status %d", resp.Code)
	}

	getResp := authedRequest(t, app, http.MethodGet, "/api/projects/"+project.ID.String()+"/tasks/"+task.ID.String(), "")
	if getResp.Code != http.StatusOK {
		t.Fatalf("get task: unexpected status %d", getResp.Code)
	}
	var taskResp shared.TaskResponse
	decodeJSONBody(t, getResp.Body, &taskResp)
	if taskResp.Task.Status != shared.StatusInProgress {
		t.Fatalf("task status = %q, want %q", taskResp.Task.Status, shared.StatusInProgress)
	}
	if taskResp.Task.Version != 3 {
		t.Fatalf("task version = %d, want 3", taskResp.Task.Version)
	}
	if taskResp.Task.AssigneeAgentID != "agent-c" {
		t.Fatalf("task assignee_agent_id = %q, want %q", taskResp.Task.AssigneeAgentID, "agent-c")
	}
}

func TestProjectScopedTaskLifecycle(t *testing.T) {
	t.Parallel()

	app := NewDefaultApp(shared.DefaultServerConfig())
	project := createProject(t, app, `{"key":"OPS2","name":"Ops Board 2","description":"test"}`)
	task := createTask(t, app, project.ID, `{"title":"Ship UI","description":"critical","priority":"high"}`)

	resp := authedRequest(t, app, http.MethodPost, "/api/projects/"+project.ID.String()+"/tasks/"+task.ID.String()+"/claim", `{"agent_id":"agent-web","claimed_by":"alice","expect_version":1}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("claim task: unexpected status %d", resp.Code)
	}

	resp = authedRequest(t, app, http.MethodPost, "/api/projects/"+project.ID.String()+"/tasks/"+task.ID.String()+"/status", `{"status":"in_progress","actor_id":"alice","actor_type":"user","expect_version":2}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("start task: unexpected status %d", resp.Code)
	}

	resp = authedRequest(t, app, http.MethodGet, "/api/projects/"+project.ID.String()+"/tasks/"+task.ID.String(), "")
	if resp.Code != http.StatusOK {
		t.Fatalf("get task: unexpected status %d", resp.Code)
	}

	var taskResp shared.TaskResponse
	decodeJSONBody(t, resp.Body, &taskResp)
	if taskResp.Task.Status != shared.StatusInProgress {
		t.Fatalf("task status = %q, want %q", taskResp.Task.Status, shared.StatusInProgress)
	}
	if taskResp.Task.Version != 3 {
		t.Fatalf("task version = %d, want 3", taskResp.Task.Version)
	}
}

func TestDraftApprovalPersistsBoard(t *testing.T) {
	t.Parallel()

	app := NewDefaultApp(shared.DefaultServerConfig())
	project := createProject(t, app, `{"key":"DEC","name":"Decompose","description":"test"}`)

	draftResp := authedRequest(t, app, http.MethodPost, "/api/projects/"+project.ID.String()+"/ingest/markdown/drafts", `{"markdown":"# Payments\n## Checkout\n- Build API\n- Test API depends on Build API"}`)
	if draftResp.Code != http.StatusCreated {
		t.Fatalf("create draft: unexpected status %d", draftResp.Code)
	}

	var draft struct {
		ID uuid.UUID `json:"id"`
	}
	decodeJSONBody(t, draftResp.Body, &draft)

	approveResp := authedRequest(t, app, http.MethodPost, "/api/projects/"+project.ID.String()+"/ingest/markdown/drafts/"+draft.ID.String()+"/approve", "")
	if approveResp.Code != http.StatusOK {
		t.Fatalf("approve draft: unexpected status %d", approveResp.Code)
	}

	boardResp := authedRequest(t, app, http.MethodGet, "/api/projects/"+project.ID.String()+"/board", "")
	if boardResp.Code != http.StatusOK {
		t.Fatalf("board fetch: unexpected status %d", boardResp.Code)
	}

	var board shared.BoardResponse
	decodeJSONBody(t, boardResp.Body, &board)
	if len(board.Snapshot.Tasks) != 2 {
		t.Fatalf("expected 2 tasks after draft approval, got %d", len(board.Snapshot.Tasks))
	}
}

func TestOrchestratorRunAppliesAutoReady(t *testing.T) {
	t.Parallel()

	app := NewDefaultApp(shared.DefaultServerConfig())
	project := createProject(t, app, `{"key":"RUN","name":"Runner","description":"test"}`)

	unblocker := createTask(t, app, project.ID, `{"title":"Build API","description":"foundation","priority":"high"}`)
	blocked := createTask(t, app, project.ID, `{"title":"Integrate UI","description":"depends on API","priority":"high"}`)

	if err := app.store.AddTaskDependency(context.Background(), shared.TaskDependency{
		TaskID:          blocked.ID,
		DependsOnTaskID: unblocker.ID,
	}); err != nil {
		t.Fatalf("AddTaskDependency() error = %v", err)
	}

	claimed, err := app.store.ClaimTask(context.Background(), shared.ClaimTaskRequest{
		TaskID:        unblocker.ID,
		AgentID:       "agent-a",
		ClaimedBy:     "alice",
		ExpectVersion: 1,
	})
	if err != nil {
		t.Fatalf("ClaimTask() error = %v", err)
	}
	claimed, err = app.store.UpdateTaskStatus(context.Background(), shared.UpdateTaskStatusRequest{
		TaskID:        claimed.ID,
		Status:        shared.StatusInProgress,
		ActorID:       "alice",
		ActorType:     "user",
		ExpectVersion: claimed.Version,
	})
	if err != nil {
		t.Fatalf("UpdateTaskStatus(in_progress) error = %v", err)
	}
	if _, err := app.store.UpdateTaskStatus(context.Background(), shared.UpdateTaskStatusRequest{
		TaskID:        claimed.ID,
		Status:        shared.StatusDone,
		ActorID:       "alice",
		ActorType:     "user",
		ExpectVersion: claimed.Version,
	}); err != nil {
		t.Fatalf("UpdateTaskStatus(done) error = %v", err)
	}

	runResp := authedRequest(t, app, http.MethodPost, "/api/projects/"+project.ID.String()+"/orchestrator/run", "")
	if runResp.Code != http.StatusOK {
		t.Fatalf("orchestrator run: unexpected status %d", runResp.Code)
	}

	var report orchestrator.Report
	decodeJSONBody(t, runResp.Body, &report)
	if len(report.Applied) == 0 || !report.Applied[0].Applied {
		t.Fatalf("expected at least one applied action, got %#v", report.Applied)
	}

	boardResp := authedRequest(t, app, http.MethodGet, "/api/projects/"+project.ID.String()+"/board", "")
	if boardResp.Code != http.StatusOK {
		t.Fatalf("board fetch: unexpected status %d", boardResp.Code)
	}
	var board shared.BoardResponse
	decodeJSONBody(t, boardResp.Body, &board)
	for _, task := range board.Snapshot.Tasks {
		if task.ID == blocked.ID && task.Status != shared.StatusReady {
			t.Fatalf("expected blocked task to become ready, got %s", task.Status)
		}
	}
}

func TestCreateProjectRequiresPMRole(t *testing.T) {
	t.Parallel()

	app := NewDefaultApp(shared.DefaultServerConfig())
	resp := requestWithAuth(t, app, http.MethodPost, "/api/projects", `{"key":"OPS","name":"Ops Board","description":"test"}`, "alice", "viewer")
	if resp.Code != http.StatusForbidden {
		t.Fatalf("expected forbidden, got %d", resp.Code)
	}
}

func TestProjectsListIsAvailableWithoutAuthentication(t *testing.T) {
	t.Parallel()

	app := NewDefaultApp(shared.DefaultServerConfig())
	req := httptest.NewRequest(http.MethodGet, "/api/projects", nil)
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected ok, got %d", rec.Code)
	}

	var projects shared.ProjectListResponse
	decodeJSONBody(t, rec.Body, &projects)
	if len(projects.Projects) == 0 {
		t.Fatal("expected at least one project")
	}
}

func TestStaticBoardServesEmbeddedApp(t *testing.T) {
	t.Parallel()

	app := NewDefaultApp(shared.DefaultServerConfig())
	req := httptest.NewRequest(http.MethodGet, "/board", nil)
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected ok, got %d", rec.Code)
	}
	if got := rec.Body.String(); !bytes.Contains([]byte(got), []byte(`<div id="root"></div>`)) {
		t.Fatalf("expected embedded app shell, got %q", got)
	}
}

func TestBoardDecoratesViewerIdentity(t *testing.T) {
	t.Parallel()

	app := NewDefaultApp(shared.DefaultServerConfig())
	project := createProject(t, app, `{"key":"VIEW","name":"Viewer Board","description":"test"}`)

	resp := requestWithAuth(t, app, http.MethodGet, "/api/projects/"+project.ID.String()+"/board", "", "riley", "viewer")
	if resp.Code != http.StatusOK {
		t.Fatalf("expected ok, got %d", resp.Code)
	}

	var board shared.BoardResponse
	decodeJSONBody(t, resp.Body, &board)
	if board.Snapshot.ViewerID != "riley" {
		t.Fatalf("ViewerID = %q", board.Snapshot.ViewerID)
	}
	if board.Snapshot.ViewerRole != "viewer" {
		t.Fatalf("ViewerRole = %q", board.Snapshot.ViewerRole)
	}
}

func TestTopologyEndpointBuildsAgentAndOrchestratorHierarchy(t *testing.T) {
	t.Parallel()

	app := NewDefaultApp(shared.DefaultServerConfig())
	project := createProject(t, app, `{"key":"TOP","name":"Topology","description":"test"}`)

	ownedTask := createTask(t, app, project.ID, `{"title":"Run worker","description":"execute work","priority":"high"}`)
	readyTask := createTask(t, app, project.ID, `{"title":"Follow-up","description":"depends on worker","priority":"medium","status":"backlog"}`)
	standbyTask := createTask(t, app, project.ID, `{"title":"Queued task","description":"blocked and still blocked on review","priority":"low","status":"blocked"}`)

	resp := requestWithAuth(t, app, http.MethodPatch, "/api/projects/"+project.ID.String()+"/tasks/"+ownedTask.ID.String(), `{"assignee_user_id":"alice","assignee_agent_id":"agent-c","assignee_type":"codex","claimed_by_user_id":"alice","status":"in_progress","expect_version":1}`, "alice", "developer")
	if resp.Code != http.StatusOK {
		t.Fatalf("patch task: unexpected status %d", resp.Code)
	}
	if err := app.store.AddTaskDependency(context.Background(), shared.TaskDependency{
		TaskID:          readyTask.ID,
		DependsOnTaskID: ownedTask.ID,
	}); err != nil {
		t.Fatalf("AddTaskDependency() error = %v", err)
	}
	if _, err := app.store.UpdateTaskStatus(context.Background(), shared.UpdateTaskStatusRequest{
		TaskID:        ownedTask.ID,
		Status:        shared.StatusDone,
		ActorID:       "alice",
		ActorType:     "user",
		ExpectVersion: 2,
	}); err != nil {
		t.Fatalf("UpdateTaskStatus(done) error = %v", err)
	}

	topologyResp := requestWithAuth(t, app, http.MethodGet, "/api/projects/"+project.ID.String()+"/topology", "", "alice", "viewer")
	if topologyResp.Code != http.StatusOK {
		t.Fatalf("topology fetch: unexpected status %d", topologyResp.Code)
	}

	var topology shared.SystemTopologyResponse
	decodeJSONBody(t, topologyResp.Body, &topology)
	if topology.ProjectID != project.ID {
		t.Fatalf("ProjectID = %s, want %s", topology.ProjectID, project.ID)
	}
	if len(topology.Orchestrator.PendingActions) == 0 {
		t.Fatalf("expected orchestrator actions, got %#v", topology.Orchestrator)
	}
	foundAction := false
	for _, action := range topology.Orchestrator.PendingActions {
		if action.TaskID == standbyTask.ID && action.Type == "repeated_blocker_suggestion" {
			foundAction = true
			break
		}
	}
	if !foundAction {
		t.Fatalf("expected repeated blocker action for standby task, got %#v", topology.Orchestrator.PendingActions)
	}
	foundAgent := false
	for _, node := range topology.Agents {
		if node.ID != "agent-c" {
			continue
		}
		foundAgent = true
		if node.Type != shared.AgentTypeCodex {
			t.Fatalf("agent type = %q", node.Type)
		}
		if len(node.SubAgents) == 0 {
			t.Fatalf("expected sub-agents for agent-c, got %#v", node)
		}
	}
	if !foundAgent {
		t.Fatalf("expected agent-c node, got %#v", topology.Agents)
	}
}

func TestTaskCreationRequiresDeveloperRole(t *testing.T) {
	t.Parallel()

	app := NewDefaultApp(shared.DefaultServerConfig())
	project := createProject(t, app, `{"key":"TASK","name":"Task Board","description":"test"}`)

	resp := requestWithAuth(t, app, http.MethodPost, "/api/projects/"+project.ID.String()+"/tasks", `{"title":"Ship API","description":"critical","priority":"high"}`, "alice", "viewer")
	if resp.Code != http.StatusForbidden {
		t.Fatalf("expected forbidden, got %d", resp.Code)
	}
}

func TestProjectWebSocketRouteRequiresAuthentication(t *testing.T) {
	t.Parallel()

	app := NewDefaultApp(shared.DefaultServerConfig())
	project := createProject(t, app, `{"key":"WS","name":"WS Board","description":"test"}`)

	req := httptest.NewRequest(http.MethodGet, "/api/projects/"+project.ID.String()+"/ws", nil)
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected unauthorized, got %d", rec.Code)
	}
}

func TestProjectWebSocketPublishesBoardAndTaskLifecycleEvents(t *testing.T) {
	t.Parallel()

	app := NewDefaultApp(shared.DefaultServerConfig())
	server := newTestServerOrSkip(t, app.Handler())
	defer server.Close()

	project := createProject(t, app, `{"key":"LIVE","name":"Live Board","description":"test"}`)

	wsURL := "ws" + server.URL[len("http"):] + "/api/projects/" + project.ID.String() + "/ws"
	header := http.Header{}
	header.Set("Authorization", "Bearer alice:developer")

	conn, _, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))

	boardEvent := waitForEventType(t, conn, shared.WebSocketEventBoardRefresh)
	if boardEvent.Type != shared.WebSocketEventBoardRefresh {
		t.Fatalf("expected board.refresh, got %s", boardEvent.Type)
	}
	boardPayload, ok := boardEvent.Payload.(map[string]any)
	if !ok {
		t.Fatalf("expected map payload, got %#v", boardEvent.Payload)
	}
	snapshot, ok := boardPayload["snapshot"].(map[string]any)
	if !ok {
		t.Fatalf("expected board snapshot payload, got %#v", boardEvent.Payload)
	}
	presence, ok := snapshot["presence"].([]any)
	if !ok || len(presence) == 0 {
		t.Fatalf("expected presence on board snapshot, got %#v", snapshot["presence"])
	}

	presenceEvent := waitForEventType(t, conn, shared.WebSocketEventPresenceUpdate)
	if presenceEvent.Type != shared.WebSocketEventPresenceUpdate {
		t.Fatalf("expected presence.update, got %s", presenceEvent.Type)
	}
	presencePayload, ok := presenceEvent.Payload.(map[string]any)
	if !ok {
		t.Fatalf("expected presence payload map, got %#v", presenceEvent.Payload)
	}
	presenceItems, ok := presencePayload["presence"].([]any)
	if !ok || len(presenceItems) == 0 {
		t.Fatalf("expected presence payload, got %#v", presenceEvent.Payload)
	}
	firstPresence, ok := presenceItems[0].(map[string]any)
	if !ok {
		t.Fatalf("expected presence item map, got %#v", presenceItems[0])
	}
	if _, ok := firstPresence["display_name"]; !ok {
		t.Fatalf("expected display_name in presence item, got %#v", firstPresence)
	}
	if _, ok := firstPresence["connected"]; !ok {
		t.Fatalf("expected connected in presence item, got %#v", firstPresence)
	}

	task := createTask(t, app, project.ID, `{"title":"Ship web board","description":"live","priority":"high"}`)
	createdEvents := waitForEventTypes(t, conn, shared.WebSocketEventAgentLog, shared.WebSocketEventTaskCreated)
	createdLog := createdEvents[shared.WebSocketEventAgentLog]
	createdLogPayload, ok := createdLog.Payload.(map[string]any)
	if !ok {
		t.Fatalf("expected created agent.log payload map, got %#v", createdLog.Payload)
	}
	taskLog, ok := createdLogPayload["log"].(map[string]any)
	if !ok {
		t.Fatalf("expected created log payload, got %#v", createdLogPayload)
	}
	if taskLog["message"] != "task created: Ship web board" {
		t.Fatalf("expected task created log, got %#v", taskLog["message"])
	}
	createdEvent := createdEvents[shared.WebSocketEventTaskCreated]
	if createdEvent.Type != shared.WebSocketEventTaskCreated {
		t.Fatalf("expected task.created, got %s", createdEvent.Type)
	}

	resp := requestWithAuth(t, app, http.MethodPatch, "/api/projects/"+project.ID.String()+"/tasks/"+task.ID.String(), `{"status":"review","assignee_user_id":"alice","assignee_agent_id":"agent-g","assignee_type":"codex","claimed_by_user_id":"alice","expect_version":1}`, "alice", "developer")
	if resp.Code != http.StatusOK {
		t.Fatalf("patch task: unexpected status %d", resp.Code)
	}

	updatedEvent := waitForEventType(t, conn, shared.WebSocketEventTaskUpdated)
	payload, ok := updatedEvent.Payload.(map[string]any)
	if !ok {
		t.Fatalf("unexpected payload %#v", updatedEvent.Payload)
	}
	taskPayload, ok := payload["task"].(map[string]any)
	if !ok {
		t.Fatalf("expected task payload, got %#v", payload)
	}
	if taskPayload["status"] != "review" {
		t.Fatalf("expected review status, got %#v", taskPayload["status"])
	}

	logsResp := requestWithAuth(t, app, http.MethodGet, "/api/projects/"+project.ID.String()+"/agent-logs", "", "alice", "developer")
	if logsResp.Code != http.StatusOK {
		t.Fatalf("expected logs ok, got %d", logsResp.Code)
	}
	var logs shared.AgentLogResponse
	decodeJSONBody(t, logsResp.Body, &logs)
	if len(logs.Logs) == 0 {
		t.Fatal("expected persisted agent logs")
	}
	if logs.Logs[0].Message != "task updated: Ship web board" {
		t.Fatalf("expected newest log to be task update, got %#v", logs.Logs[0])
	}
	foundConnectLog := false
	for _, entry := range logs.Logs {
		if entry.Message == "board connected" {
			foundConnectLog = true
			break
		}
	}
	if !foundConnectLog {
		t.Fatalf("expected persisted board connected log, got %#v", logs.Logs)
	}
}

func createProject(t *testing.T, app *App, body string) shared.Project {
	t.Helper()
	resp := authedRequest(t, app, http.MethodPost, "/api/projects", body)
	if resp.Code != http.StatusCreated {
		t.Fatalf("create project: unexpected status %d", resp.Code)
	}
	var project shared.Project
	decodeJSONBody(t, resp.Body, &project)
	return project
}

func createTask(t *testing.T, app *App, projectID uuid.UUID, body string) shared.Task {
	t.Helper()
	resp := authedRequest(t, app, http.MethodPost, "/api/projects/"+projectID.String()+"/tasks", body)
	if resp.Code != http.StatusCreated {
		t.Fatalf("create task: unexpected status %d", resp.Code)
	}
	var taskResp shared.TaskResponse
	decodeJSONBody(t, resp.Body, &taskResp)
	return taskResp.Task
}

func authedRequest(t *testing.T, app *App, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return requestWithAuth(t, app, method, path, body, "alice", "pm")
}

func requestWithAuth(t *testing.T, app *App, method, path, body, userID, role string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+userID+":"+role)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)
	return rec
}

func decodeJSONBody(t *testing.T, body *bytes.Buffer, target any) {
	t.Helper()
	if err := json.NewDecoder(body).Decode(target); err != nil {
		t.Fatalf("decode json: %v", err)
	}
}

func waitForEventType(t *testing.T, conn *websocket.Conn, eventType string) shared.WebSocketEnvelope {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var event shared.WebSocketEnvelope
		if err := conn.ReadJSON(&event); err != nil {
			t.Fatalf("ReadJSON() error = %v", err)
		}
		if event.Type == eventType {
			return event
		}
	}
	t.Fatalf("timed out waiting for event %s", eventType)
	return shared.WebSocketEnvelope{}
}

func waitForEventTypes(t *testing.T, conn *websocket.Conn, eventTypes ...string) map[string]shared.WebSocketEnvelope {
	t.Helper()

	want := make(map[string]struct{}, len(eventTypes))
	found := make(map[string]shared.WebSocketEnvelope, len(eventTypes))
	for _, eventType := range eventTypes {
		want[eventType] = struct{}{}
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var event shared.WebSocketEnvelope
		if err := conn.ReadJSON(&event); err != nil {
			t.Fatalf("ReadJSON() error = %v", err)
		}
		if _, ok := want[event.Type]; !ok {
			continue
		}
		if _, ok := found[event.Type]; ok {
			continue
		}
		found[event.Type] = event
		if len(found) == len(want) {
			return found
		}
	}

	t.Fatalf("timed out waiting for events %v", eventTypes)
	return nil
}

func newTestServerOrSkip(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()

	var (
		server     *httptest.Server
		panicValue any
	)
	func() {
		defer func() {
			panicValue = recover()
		}()
		server = httptest.NewServer(handler)
	}()

	if panicValue != nil {
		message := ""
		if err, ok := panicValue.(error); ok {
			message = err.Error()
		} else if text, ok := panicValue.(string); ok {
			message = text
		}
		if strings.Contains(message, "failed to listen on a port") || strings.Contains(message, "operation not permitted") {
			t.Skip("sandbox does not permit opening local listeners for websocket integration test")
		}
		t.Fatalf("unexpected panic creating test server: %v", panicValue)
	}

	return server
}
