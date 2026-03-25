package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/0xtonytr/gopro/internal/server/auth"
	"github.com/0xtonytr/gopro/internal/server/decomposer"
	"github.com/0xtonytr/gopro/internal/server/orchestrator"
	"github.com/0xtonytr/gopro/internal/server/ws"
	"github.com/0xtonytr/gopro/internal/serverui"
	"github.com/0xtonytr/gopro/internal/shared"
)

type App struct {
	config       shared.ServerConfig
	store        Store
	authn        *auth.Middleware
	github       *auth.GitHubBroker
	wsHub        *ws.Hub
	orchestrator *orchestrator.Service
	decomposer   *decomposer.Service
	static       fs.FS
	handler      http.Handler
}

func NewApp(cfg shared.ServerConfig) (*App, error) {
	var store Store
	if cfg.DatabaseURL != "" {
		postgresStore, err := NewPostgresStore(cfg.DatabaseURL)
		if err != nil {
			return nil, err
		}
		store = postgresStore
	} else {
		store = NewMemoryStore()
	}

	app := newApp(cfg, store)
	if cfg.DatabaseURL == "" {
		app.seedDefaultProject()
	}
	return app, nil
}

func NewDefaultApp(cfg shared.ServerConfig) *App {
	store := NewMemoryStore()
	app := newApp(cfg, store)
	app.seedDefaultProject()
	return app
}

func newApp(cfg shared.ServerConfig, store Store) *App {
	sessions := auth.NewMemorySessionManager()
	hub := ws.NewHub(context.Background(), ws.NewMemoryBus())
	app := &App{
		config:       cfg,
		store:        store,
		authn:        auth.NewMiddleware(sessions),
		github:       auth.NewGitHubBroker(sessions),
		wsHub:        hub,
		orchestrator: orchestrator.NewService(),
		decomposer:   decomposer.NewService(decomposer.HeuristicAdapter{}, store),
		static:       serverui.Assets(),
	}
	hub.SetHooks(app.onWSConnect, app.onWSDisconnect, app.onWSPresenceChange)
	app.handler = app.routes()
	return app
}

func (a *App) Handler() http.Handler {
	return withCORS(a.handler)
}

func (a *App) Close() error {
	if a.store == nil {
		return nil
	}
	return a.store.Close()
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.handleHealth)
	mux.HandleFunc("POST /auth/github/device/start", a.github.StartDeviceFlow)
	mux.HandleFunc("POST /auth/github/device/complete", a.github.CompleteDeviceFlow)
	mux.HandleFunc("GET /auth/github/callback", a.github.HandleCallback)
	mux.Handle("/ws", a.authn.Authenticate(a.authn.RequireRoles(a.wsHub, "viewer")))

	mux.HandleFunc("GET /api/projects", a.listProjects)
	mux.Handle("POST /api/projects", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.createProject), "pm")))
	mux.Handle("GET /api/projects/{projectID}/board", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.getBoard), "viewer")))
	mux.Handle("GET /api/projects/{projectID}/topology", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.getTopology), "viewer")))
	mux.Handle("GET /api/projects/{projectID}/presence", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.getPresence), "viewer")))
	mux.HandleFunc("GET /api/projects/{projectID}/agent-logs", a.getAgentLogs)
	mux.Handle("GET /api/projects/{projectID}/ws", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.projectWS), "viewer")))
	mux.Handle("GET /api/projects/{projectID}/members", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.listMembers), "viewer")))
	mux.Handle("POST /api/projects/{projectID}/members", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.addMember), "pm")))
	mux.Handle("GET /api/projects/{projectID}/tasks", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.listTasks), "viewer")))
	mux.Handle("POST /api/projects/{projectID}/tasks", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.createTask), "developer")))
	mux.Handle("GET /api/projects/{projectID}/tasks/{taskID}", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.getTask), "viewer")))
	mux.Handle("PATCH /api/projects/{projectID}/tasks/{taskID}", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.patchTask), "developer")))
	mux.Handle("POST /api/projects/{projectID}/tasks/{taskID}/claim", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.claimTask), "developer")))
	mux.Handle("POST /api/projects/{projectID}/tasks/{taskID}/status", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.updateTaskStatus), "developer")))
	mux.Handle("POST /api/tasks/{taskID}/claim", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.claimTask), "developer")))
	mux.Handle("POST /api/tasks/{taskID}/status", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.updateTaskStatus), "developer")))
	mux.Handle("GET /api/projects/{projectID}/orchestrator/actions", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.getOrchestratorActions), "viewer")))
	mux.Handle("POST /api/projects/{projectID}/orchestrator/run", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.runOrchestrator), "pm")))
	mux.Handle("POST /api/projects/{projectID}/ingest/markdown/drafts", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.createDraft), "pm")))
	mux.Handle("GET /api/projects/{projectID}/ingest/markdown/drafts/{draftID}", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.getDraft), "viewer")))
	mux.Handle("POST /api/projects/{projectID}/ingest/markdown/drafts/{draftID}/approve", a.authn.Authenticate(a.authn.RequireRoles(http.HandlerFunc(a.approveDraft), "pm")))
	mux.Handle("/", a.serveStatic())
	return mux
}

func (a *App) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *App) listProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := a.store.ListProjects(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, shared.ProjectListResponse{Projects: projects})
}

func (a *App) createProject(w http.ResponseWriter, r *http.Request) {
	var req shared.CreateProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	project, err := a.store.CreateProject(r.Context(), shared.Project{
		Key:         req.Key,
		Name:        req.Name,
		Description: req.Description,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	principal := auth.PrincipalFromContext(r.Context())
	_ = a.store.AddMember(r.Context(), shared.Membership{
		ProjectID:    project.ID,
		UserID:       principal.UserID,
		DisplayName:  principal.UserID,
		Role:         shared.RoleOwner,
		LastActiveAt: project.CreatedAt,
	})

	writeJSON(w, http.StatusCreated, project)
}

func (a *App) getBoard(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	board, err := a.store.GetBoard(r.Context(), projectID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, shared.BoardResponse{Snapshot: a.decorateBoard(r.Context(), board, auth.PrincipalFromContext(r.Context()))})
}

func (a *App) getTopology(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	topology, err := a.buildTopology(r.Context(), projectID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, topology)
}

func (a *App) listMembers(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	members, err := a.store.ListMembers(r.Context(), projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, members)
}

func (a *App) getPresence(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, shared.PresenceResponse{Presence: a.presenceForProject(r.Context(), projectID)})
}

func (a *App) getAgentLogs(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	logs, err := a.store.ListAgentLogs(r.Context(), projectID, 32)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, shared.AgentLogResponse{Logs: logs})
}

func (a *App) projectWS(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	query.Set("project_id", projectID.String())
	r.URL.RawQuery = query.Encode()
	a.wsHub.ServeHTTP(w, r)
}

func (a *App) addMember(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	var membership shared.Membership
	if err := json.NewDecoder(r.Body).Decode(&membership); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	membership.ProjectID = projectID
	if membership.DisplayName == "" {
		membership.DisplayName = membership.UserID
	}
	if err := a.store.AddMember(r.Context(), membership); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, membership)
}

func (a *App) listTasks(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	board, err := a.store.GetBoard(r.Context(), projectID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, board.Tasks)
}

func (a *App) createTask(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	var req shared.CreateTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	status := req.Status
	if status == "" {
		status = shared.StatusReady
	}

	task, err := a.store.CreateTask(r.Context(), shared.Task{
		ProjectID:       projectID,
		EpicID:          req.EpicID,
		StoryID:         req.StoryID,
		Title:           req.Title,
		Description:     req.Description,
		Status:          status,
		Priority:        req.Priority,
		AssigneeAgentID: shared.AgentIdentifierUnassigned,
		DependencyReady: true,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	_ = a.wsHub.Publish(r.Context(), projectID, shared.WebSocketEventTaskUpdated, task)
	_ = a.wsHub.Publish(r.Context(), projectID, shared.WebSocketEventTaskCreated, shared.TaskCreatedEvent{
		ProjectID: projectID,
		Task:      task,
	})
	a.appendLog(r.Context(), task.ProjectID, &task.ID, "web", shared.AgentTypeManual, "task created: "+task.Title)
	a.publishBoardRefresh(r.Context(), projectID)
	writeJSON(w, http.StatusCreated, shared.TaskResponse{Task: task})
}

func (a *App) getTask(w http.ResponseWriter, r *http.Request) {
	taskID, err := uuid.Parse(r.PathValue("taskID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	task, err := a.store.GetTask(r.Context(), taskID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, shared.TaskResponse{Task: task})
}

func (a *App) patchTask(w http.ResponseWriter, r *http.Request) {
	taskID, err := uuid.Parse(r.PathValue("taskID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var req shared.UpdateTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	principal := auth.PrincipalFromContext(r.Context())
	task, err := a.store.UpdateTask(r.Context(), req, principal.UserID, taskID)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}

	_ = a.wsHub.Publish(r.Context(), task.ProjectID, shared.WebSocketEventTaskUpdated, shared.TaskUpdatedEvent{
		ProjectID: task.ProjectID,
		Task:      task,
	})
	a.appendLog(r.Context(), task.ProjectID, &task.ID, principal.UserID, shared.AgentTypeManual, "task updated: "+task.Title)
	a.publishBoardRefresh(r.Context(), task.ProjectID)
	writeJSON(w, http.StatusOK, shared.TaskResponse{Task: task})
}

func (a *App) claimTask(w http.ResponseWriter, r *http.Request) {
	taskID, err := uuid.Parse(r.PathValue("taskID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var req shared.ClaimTaskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	req.TaskID = taskID

	task, err := a.store.ClaimTask(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}

	_ = a.wsHub.Publish(r.Context(), task.ProjectID, shared.WebSocketEventTaskClaimed, task)
	_ = a.wsHub.Publish(r.Context(), task.ProjectID, shared.WebSocketEventTaskUpdated, shared.TaskUpdatedEvent{
		ProjectID: task.ProjectID,
		Task:      task,
	})
	a.appendLog(r.Context(), task.ProjectID, &task.ID, req.ClaimedBy, task.AssigneeType, "task claimed: "+task.Title)
	a.publishBoardRefresh(r.Context(), task.ProjectID)
	writeJSON(w, http.StatusOK, shared.TaskResponse{Task: task})
}

func (a *App) updateTaskStatus(w http.ResponseWriter, r *http.Request) {
	taskID, err := uuid.Parse(r.PathValue("taskID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var req shared.UpdateTaskStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	req.TaskID = taskID

	task, err := a.store.UpdateTaskStatus(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}

	_ = a.wsHub.Publish(r.Context(), task.ProjectID, shared.WebSocketEventTaskUpdated, task)
	_ = a.wsHub.Publish(r.Context(), task.ProjectID, shared.WebSocketEventTaskUpdated, shared.TaskUpdatedEvent{
		ProjectID: task.ProjectID,
		Task:      task,
	})
	a.appendLog(r.Context(), task.ProjectID, &task.ID, req.ActorID, shared.AgentTypeManual, "status changed to "+task.Status)
	a.publishBoardRefresh(r.Context(), task.ProjectID)
	writeJSON(w, http.StatusOK, shared.TaskResponse{Task: task})
}

func (a *App) getOrchestratorActions(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	tasks, err := a.store.ListTasks(r.Context(), projectID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	deps, err := a.store.ListTaskDependencies(r.Context(), projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, a.orchestrator.Evaluate(shared.BoardSnapshot{Tasks: tasks}, deps))
}

func (a *App) runOrchestrator(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	principal := auth.PrincipalFromContext(r.Context())
	report, err := a.orchestrator.Execute(r.Context(), a.store, projectID, "system", principal.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	for _, applied := range report.Applied {
		if !applied.Applied || applied.Task == nil {
			continue
		}
		_ = a.wsHub.Publish(r.Context(), projectID, shared.WebSocketEventTaskUpdated, shared.TaskUpdatedEvent{
			ProjectID: projectID,
			Task:      *applied.Task,
		})
	}

	if len(report.Applied) > 0 {
		a.publishBoardRefresh(r.Context(), projectID)
	}

	writeJSON(w, http.StatusOK, report)
}

func (a *App) createDraft(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	var req decomposer.DraftRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	principal := auth.PrincipalFromContext(r.Context())
	draft, err := a.decomposer.CreateDraft(r.Context(), projectID, principal.UserID, req.Markdown)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, draft)
}

func (a *App) getDraft(w http.ResponseWriter, r *http.Request) {
	draftID, err := uuid.Parse(r.PathValue("draftID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	draft, ok := a.decomposer.GetDraft(r.Context(), draftID)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("draft not found"))
		return
	}
	writeJSON(w, http.StatusOK, draft)
}

func (a *App) approveDraft(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseProjectID(w, r)
	if !ok {
		return
	}
	draftID, err := uuid.Parse(r.PathValue("draftID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	draft, err := a.decomposer.ApproveDraft(r.Context(), draftID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	board, err := a.store.GetBoard(r.Context(), projectID)
	if err == nil {
		_ = a.wsHub.Publish(r.Context(), projectID, shared.WebSocketEventBoardSnapshot, board)
		a.publishBoardRefresh(r.Context(), projectID)
	}

	writeJSON(w, http.StatusOK, draft)
}

func (a *App) seedDefaultProject() {
	project, err := a.store.CreateProject(context.Background(), shared.Project{
		Key:         "GOPRO",
		Name:        "GoPro Delivery Board",
		Description: "Board, task lifecycle, and packaging integration surface.",
	})
	if err != nil {
		return
	}

	for _, member := range []shared.Membership{
		{ProjectID: project.ID, UserID: "alex-owner", DisplayName: "Alex", Role: shared.RoleOwner},
		{ProjectID: project.ID, UserID: "riley-pm", DisplayName: "Riley", Role: shared.RolePM},
		{ProjectID: project.ID, UserID: "sam-dev", DisplayName: "Sam", Role: shared.RoleDeveloper},
		{ProjectID: project.ID, UserID: "taylor-viewer", DisplayName: "Taylor", Role: shared.RoleViewer},
	} {
		_ = a.store.AddMember(context.Background(), member)
	}

	create := func(title, description, status, priority, assigneeUserID, assigneeAgentID, assigneeType string, dependencyReady bool) shared.Task {
		task, err := a.store.CreateTask(context.Background(), shared.Task{
			ProjectID:       project.ID,
			Title:           title,
			Description:     description,
			Status:          status,
			Priority:        priority,
			AssigneeUserID:  assigneeUserID,
			AssigneeAgentID: assigneeAgentID,
			AssigneeType:    assigneeType,
			DependencyReady: dependencyReady,
		})
		if err != nil {
			return shared.Task{}
		}
		return task
	}

	create("Freeze shared contracts", "Lock statuses, roles, agent types, and event names.", shared.StatusDone, shared.PriorityHigh, "alex-owner", "agent-a", shared.AgentTypeManual, true)
	task := create("Server board surface", "Expose board/task REST endpoints, websocket updates, and presence.", shared.StatusInProgress, shared.PriorityUrgent, "sam-dev", "agent-c", shared.AgentTypeCodex, true)
	create("React web board", "Build columns, filters, detail panel, and role-aware controls.", shared.StatusReview, shared.PriorityHigh, "riley-pm", "agent-g", shared.AgentTypeCodex, true)
	create("Embed and package assets", "Produce static output and wire embed, Docker, and CI.", shared.StatusReady, shared.PriorityHigh, "", shared.AgentIdentifierUnassigned, "", true)
	create("Lifecycle validation", "Verify claim, run, review, and blocked transitions reflect live.", shared.StatusBlocked, shared.PriorityMedium, "", shared.AgentIdentifierUnassigned, "", false)
	create("Board flow tests", "Cover filters, detail view, and websocket updates.", shared.StatusBacklog, shared.PriorityMedium, "", shared.AgentIdentifierUnassigned, "", true)

	a.appendLog(context.Background(), project.ID, &task.ID, "agent-c", shared.AgentTypeCodex, "Server board API and websocket are active.")
}

func (a *App) decorateBoard(ctx context.Context, board shared.BoardSnapshot, principal auth.Principal) shared.BoardSnapshot {
	board.ViewerID = principal.UserID
	board.ViewerName = principal.UserID
	board.ViewerRole = principal.Role
	board.Presence = a.presenceForProject(ctx, board.Project.ID)
	board.GeneratedAt = board.Generated
	return board
}

func (a *App) presenceForProject(ctx context.Context, projectID uuid.UUID) []shared.Presence {
	members, _ := a.store.ListMembers(ctx, projectID)
	online := map[string]bool{}
	for _, userID := range a.wsHub.OnlineUsers(projectID) {
		online[userID] = true
	}

	presence := make([]shared.Presence, 0, len(members))
	for _, member := range members {
		presence = append(presence, shared.Presence{
			ProjectID:   projectID,
			UserID:      member.UserID,
			DisplayName: member.DisplayName,
			Role:        member.Role,
			Connected:   online[member.UserID],
			LastSeenAt:  member.LastActiveAt,
		})
	}
	return presence
}

func (a *App) publishBoardRefresh(ctx context.Context, projectID uuid.UUID) {
	board, err := a.store.GetBoard(ctx, projectID)
	if err != nil {
		return
	}
	board = a.decorateBoard(ctx, board, auth.Principal{
		UserID:        "system",
		Role:          shared.RoleViewer,
		Authenticated: true,
	})
	_ = a.wsHub.Publish(ctx, projectID, shared.WebSocketEventBoardRefresh, shared.BoardRefreshEvent{
		ProjectID: projectID,
		Snapshot:  board,
	})
}

func (a *App) appendLog(ctx context.Context, projectID uuid.UUID, taskID *uuid.UUID, agentID, agentType, message string) {
	if strings.TrimSpace(agentType) == "" {
		agentType = shared.AgentTypeManual
	}
	entry, err := a.store.AppendAgentLog(ctx, shared.AgentLog{
		ProjectID: projectID,
		TaskID:    taskID,
		AgentID:   agentID,
		AgentType: agentType,
		Message:   message,
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		return
	}
	_ = a.wsHub.Publish(ctx, projectID, shared.WebSocketEventAgentLog, shared.AgentLogEvent{
		ProjectID: projectID,
		Log:       entry,
	})
}

func (a *App) onWSConnect(ctx context.Context, projectID uuid.UUID, userID string) {
	a.appendLog(ctx, projectID, nil, userID, shared.AgentTypeManual, "board connected")
	a.publishBoardRefresh(ctx, projectID)
}

func (a *App) onWSDisconnect(ctx context.Context, projectID uuid.UUID, userID string) {
	a.appendLog(ctx, projectID, nil, userID, shared.AgentTypeManual, "board disconnected")
}

func (a *App) onWSPresenceChange(ctx context.Context, projectID uuid.UUID, _ []string) {
	_ = a.wsHub.Publish(ctx, projectID, shared.WebSocketEventPresenceUpdate, shared.PresenceUpdateEvent{
		ProjectID: projectID,
		Presence:  a.presenceForProject(ctx, projectID),
	})
}

func parseProjectID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	projectID, err := uuid.Parse(r.PathValue("projectID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return uuid.Nil, false
	}
	return projectID, true
}

func (a *App) serveStatic() http.Handler {
	fileServer := http.FileServer(http.FS(a.static))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." || strings.HasPrefix(cleanPath, "board") {
			http.ServeFileFS(w, r, a.static, "index.html")
			return
		}
		if _, err := fs.Stat(a.static, cleanPath); err == nil {
			fileServer.ServeHTTP(w, r)
			return
		}
		http.ServeFileFS(w, r, a.static, "index.html")
	})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Session-Token, X-User-ID, X-Role, X-GoPro-User, X-GoPro-Role, X-GoPro-Name")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}
