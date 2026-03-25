package commands

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/0xtonytr/gopro/internal/cli/agent"
	"github.com/0xtonytr/gopro/internal/cli/client"
	"github.com/0xtonytr/gopro/internal/cli/config"
	"github.com/0xtonytr/gopro/internal/cli/tui"
	"github.com/0xtonytr/gopro/internal/shared"
	tea "github.com/charmbracelet/bubbletea"
)

type fakeService struct {
	tasks     []client.Task
	status    client.Status
	topology  shared.SystemTopologyResponse
	picked    client.Task
	added     []client.Agent
	pickQueue []client.Task
	pickErrs  []error
	doneIDs   []string
}

func (f *fakeService) CloneProject(context.Context, string) (client.Project, error) {
	return client.Project{ID: "proj-1"}, nil
}
func (f *fakeService) Ingest(context.Context, string) error         { return nil }
func (f *fakeService) Tasks(context.Context) ([]client.Task, error) { return f.tasks, nil }
func (f *fakeService) Pick(context.Context) (client.Task, error) {
	if len(f.pickQueue) > 0 {
		task := f.pickQueue[0]
		f.pickQueue = f.pickQueue[1:]
		return task, nil
	}
	if len(f.pickErrs) > 0 {
		err := f.pickErrs[0]
		f.pickErrs = f.pickErrs[1:]
		return client.Task{}, err
	}
	return f.picked, nil
}
func (f *fakeService) Status(context.Context, string) (client.Status, error) {
	return f.status, nil
}
func (f *fakeService) Topology(context.Context) (shared.SystemTopologyResponse, error) {
	return f.topology, nil
}
func (f *fakeService) Done(_ context.Context, taskID string) error {
	f.doneIDs = append(f.doneIDs, taskID)
	return nil
}
func (f *fakeService) AddAgent(_ context.Context, agent client.Agent) error {
	f.added = append(f.added, agent)
	return nil
}

func TestInitAndConfigShow(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var out bytes.Buffer
	deps := Dependencies{
		Config:  config.NewManager(filepath.Join(dir, "config.json")),
		Secrets: config.NewFileSecretStore(filepath.Join(dir, "secrets.json")),
		Service: &fakeService{},
		Runner:  agent.NewRunner(),
		Stdout:  &out,
		Stderr:  &out,
	}
	cmd := NewRootCommand(deps)
	cmd.SetArgs([]string{"init", "--server", "http://localhost:9999", "--token", "abc"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute(init) error = %v", err)
	}
	cmd = NewRootCommand(deps)
	out.Reset()
	cmd.SetArgs([]string{"config", "show"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute(config show) error = %v", err)
	}
	if !strings.Contains(out.String(), "http://localhost:9999") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestTasksAndRun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := config.NewManager(filepath.Join(dir, "config.json"))
	if err := cfg.UpsertProfile(config.Profile{
		Name:      "default",
		ServerURL: "http://localhost",
		Workspace: dir,
		Agents: []config.AgentProfile{{
			Name:    "echo",
			Command: "printf 'task:%s' {{task_id}}",
		}},
	}, true); err != nil {
		t.Fatalf("UpsertProfile() error = %v", err)
	}
	var out bytes.Buffer
	deps := Dependencies{
		Config:  cfg,
		Secrets: config.NewFileSecretStore(filepath.Join(dir, "secrets.json")),
		Service: &fakeService{tasks: []client.Task{{ID: "T-1", Title: "Test", Status: client.TaskStatusBacklog}}},
		Runner:  &agent.Runner{Git: fakeGit{branch: "ko/T-1-test"}},
		Stdout:  &out,
		Stderr:  &out,
	}
	cmd := NewRootCommand(deps)
	cmd.SetArgs([]string{"tasks"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute(tasks) error = %v", err)
	}
	if !strings.Contains(out.String(), "T-1") {
		t.Fatalf("output = %q", out.String())
	}
	out.Reset()
	cmd = NewRootCommand(deps)
	cmd.SetArgs([]string{"run", "T-1"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute(run) error = %v", err)
	}
	if !strings.Contains(out.String(), "success=true") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestAgentAddIsLocalOnly(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cfg := config.NewManager(filepath.Join(dir, "config.json"))
	if err := cfg.UpsertProfile(config.Profile{Name: "default", ServerURL: "http://localhost"}, true); err != nil {
		t.Fatalf("UpsertProfile() error = %v", err)
	}

	service := &fakeService{}
	var out bytes.Buffer
	deps := Dependencies{
		Config:  cfg,
		Secrets: config.NewFileSecretStore(filepath.Join(dir, "secrets.json")),
		Service: service,
		Runner:  agent.NewRunner(),
		Stdout:  &out,
		Stderr:  &out,
	}

	cmd := NewRootCommand(deps)
	cmd.SetArgs([]string{"agent", "add", "codex", "--command", "codex exec {{prompt}}"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute(agent add) error = %v", err)
	}
	if len(service.added) != 0 {
		t.Fatalf("expected no remote AddAgent calls, got %#v", service.added)
	}
	profile, err := cfg.CurrentProfile()
	if err != nil {
		t.Fatalf("CurrentProfile() error = %v", err)
	}
	if len(profile.Agents) != 1 || profile.Agents[0].Name != "codex" {
		t.Fatalf("Agents = %#v", profile.Agents)
	}
}

func TestTopologyCommandPrintsAgentHierarchy(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cfg := config.NewManager(filepath.Join(dir, "config.json"))
	if err := cfg.UpsertProfile(config.Profile{Name: "default", ServerURL: "http://localhost"}, true); err != nil {
		t.Fatalf("UpsertProfile() error = %v", err)
	}

	projectID := uuid.New()
	taskID := uuid.New()
	service := &fakeService{
		topology: shared.SystemTopologyResponse{
			ProjectID: projectID,
			Orchestrator: shared.OrchestratorTopology{
				PendingActions: []shared.OrchestratorAction{{
					Type:        "auto_ready",
					TaskID:      taskID,
					Description: "task can move to ready because dependencies are clear",
				}},
			},
			Agents: []shared.AgentTopology{{
				ID:      "agent-c",
				Type:    shared.AgentTypeCodex,
				Online:  true,
				TaskIDs: []uuid.UUID{taskID},
				SubAgents: []shared.SubAgentTopology{{
					ID:            taskID.String(),
					ParentAgentID: "agent-c",
					TaskID:        taskID,
					Title:         "Ship topology endpoint",
					Status:        shared.StatusInProgress,
					Priority:      shared.PriorityHigh,
				}},
			}},
		},
	}

	var out bytes.Buffer
	deps := Dependencies{
		Config:  cfg,
		Secrets: config.NewFileSecretStore(filepath.Join(dir, "secrets.json")),
		Service: service,
		Runner:  agent.NewRunner(),
		Stdout:  &out,
		Stderr:  &out,
	}

	cmd := NewRootCommand(deps)
	cmd.SetArgs([]string{"topology"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute(topology) error = %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "agent agent-c") {
		t.Fatalf("output missing agent node: %q", got)
	}
	if !strings.Contains(got, "sub-agent "+taskID.String()) {
		t.Fatalf("output missing sub-agent node: %q", got)
	}
	if !strings.Contains(got, "orchestrator auto_ready") {
		t.Fatalf("output missing orchestrator action: %q", got)
	}
}

func TestConfigSetUnsupportedKey(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cfg := config.NewManager(filepath.Join(dir, "config.json"))
	if err := cfg.UpsertProfile(config.Profile{Name: "default", ServerURL: "http://localhost"}, true); err != nil {
		t.Fatalf("UpsertProfile() error = %v", err)
	}
	deps := Dependencies{
		Config:  cfg,
		Secrets: config.NewFileSecretStore(filepath.Join(dir, "secrets.json")),
		Service: &fakeService{},
		Runner:  agent.NewRunner(),
		Stdout:  &bytes.Buffer{},
		Stderr:  &bytes.Buffer{},
	}
	cmd := NewRootCommand(deps)
	cmd.SetArgs([]string{"config", "set", "unknown", "value"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("Execute(config set) error = nil, want non-nil")
	}
}

func TestConfigTokenRequiresEnv(t *testing.T) {
	dir := t.TempDir()
	cfg := config.NewManager(filepath.Join(dir, "config.json"))
	if err := cfg.UpsertProfile(config.Profile{
		Name:          "default",
		ServerURL:     "http://localhost",
		SecretService: "ko",
		SecretAccount: "default@token",
	}, true); err != nil {
		t.Fatalf("UpsertProfile() error = %v", err)
	}
	t.Setenv("KO_TOKEN", "")
	deps := Dependencies{
		Config:  cfg,
		Secrets: config.NewFileSecretStore(filepath.Join(dir, "secrets.json")),
		Service: &fakeService{},
		Runner:  agent.NewRunner(),
		Stdout:  &bytes.Buffer{},
		Stderr:  &bytes.Buffer{},
	}
	cmd := NewRootCommand(deps)
	cmd.SetArgs([]string{"config", "token"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("Execute(config token) error = nil, want non-nil")
	}
}

func TestAgentAddPersistsProfileOnly(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	cfg := config.NewManager(filepath.Join(dir, "config.json"))
	if err := cfg.UpsertProfile(config.Profile{Name: "default", ServerURL: "http://localhost"}, true); err != nil {
		t.Fatalf("UpsertProfile() error = %v", err)
	}
	service := &fakeService{}
	deps := Dependencies{
		Config:  cfg,
		Secrets: config.NewFileSecretStore(filepath.Join(dir, "secrets.json")),
		Service: service,
		Runner:  agent.NewRunner(),
		Stdout:  &bytes.Buffer{},
		Stderr:  &bytes.Buffer{},
	}
	cmd := NewRootCommand(deps)
	cmd.SetArgs([]string{"agent", "add", "codex-a", "--type", "codex", "--command", "codex exec"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute(agent add) error = %v", err)
	}

	profile, err := cfg.CurrentProfile()
	if err != nil {
		t.Fatalf("CurrentProfile() error = %v", err)
	}
	if len(profile.Agents) != 1 || profile.Agents[0].Name != "codex-a" {
		t.Fatalf("Agents = %#v", profile.Agents)
	}
	if len(service.added) != 0 {
		t.Fatalf("expected no remote add calls, got %#v", service.added)
	}
}

func TestSelectAgentUsesDefaultRunner(t *testing.T) {
	t.Parallel()

	profile := config.Profile{
		DefaultRunner: "runner-b",
		Agents: []config.AgentProfile{
			{Name: "runner-a"},
			{Name: "runner-b"},
		},
	}
	agentCfg, err := selectAgent(profile, "")
	if err != nil {
		t.Fatalf("selectAgent() error = %v", err)
	}
	if agentCfg.Name != "runner-b" {
		t.Fatalf("agentCfg.Name = %q", agentCfg.Name)
	}
}

func TestSelectAgentErrorsWhenNamedAgentMissing(t *testing.T) {
	t.Parallel()

	_, err := selectAgent(config.Profile{Agents: []config.AgentProfile{{Name: "runner-a"}}}, "runner-b")
	if err == nil || !strings.Contains(err.Error(), "runner-b") {
		t.Fatalf("selectAgent() error = %v", err)
	}
}

func TestStreamBoardEventsSendsRefreshAndRealtimeMessages(t *testing.T) {
	t.Parallel()

	previousFactory := newBoardEventConnector
	defer func() { newBoardEventConnector = previousFactory }()

	events := make(chan client.Event, 1)
	errs := make(chan error, 1)
	connector := &fakeBoardConnector{
		events: events,
		errs:   errs,
	}
	newBoardEventConnector = func(serverURL, projectID, token, userID, role string) boardEventConnector {
		if projectID != "proj-1" {
			t.Fatalf("projectID = %q", projectID)
		}
		if userID != "sam-dev" {
			t.Fatalf("userID = %q", userID)
		}
		return connector
	}

	service := &fakeService{
		tasks: []client.Task{{ID: "T-1", Title: "Initial", Status: client.TaskStatusReady}},
	}
	program := &fakeBoardProgram{msgs: make(chan tea.Msg, 8)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		defer close(done)
		streamBoardEvents(ctx, Dependencies{Service: service}, config.Profile{
			ServerURL: "http://localhost:8080",
			ProjectID: "proj-1",
			UserID:    "sam-dev",
			Role:      "developer",
		}, program)
	}()

	msg := waitForMsg(t, program.msgs)
	if _, ok := msg.(tui.ReconnectedMsg); !ok {
		t.Fatalf("first msg = %#v, want ReconnectedMsg", msg)
	}

	msg = waitForMsg(t, program.msgs)
	loaded, ok := msg.(tui.TasksLoadedMsg)
	if !ok {
		t.Fatalf("second msg = %#v, want TasksLoadedMsg", msg)
	}
	if len(loaded) != 1 || loaded[0].ID != "T-1" {
		t.Fatalf("TasksLoadedMsg = %#v", loaded)
	}

	events <- client.Event{Type: "task.updated", Data: []byte(`{"id":"T-2","title":"Live","status":"ready","project_id":"proj-1"}`)}
	msg = waitForMsg(t, program.msgs)
	if eventMsg, ok := msg.(tui.EventMsg); !ok || client.Event(eventMsg).Type != "task.updated" {
		t.Fatalf("event msg = %#v", msg)
	}

	errs <- errors.New("socket closed")
	msg = waitForMsg(t, program.msgs)
	if _, ok := msg.(tui.ConnectionLostMsg); !ok {
		t.Fatalf("disconnect msg = %#v, want ConnectionLostMsg", msg)
	}

	cancel()
	<-done
}

func TestAutopilotProcessesReadyTasksUntilExhausted(t *testing.T) {
	t.Parallel()

	service := &fakeService{
		pickQueue: []client.Task{
			{ID: "T-1", Title: "First", Status: client.TaskStatusReady},
			{ID: "T-2", Title: "Second", Status: client.TaskStatusReady},
		},
		pickErrs: []error{errors.New("no ready tasks available")},
	}
	runner := &fakeAutopilotRunner{
		results: []agent.Result{
			{Succeeded: true, ExitCode: 0},
			{Succeeded: true, ExitCode: 0},
		},
	}
	var out bytes.Buffer

	err := runAutopilot(context.Background(), Dependencies{
		Service: service,
		Stdout:  &out,
	}, runner, config.Profile{ProjectID: "proj-1", Workspace: t.TempDir()}, config.AgentProfile{Name: "codex"}, 0)
	if err != nil {
		t.Fatalf("runAutopilot() error = %v", err)
	}
	if len(service.doneIDs) != 2 || service.doneIDs[0] != "T-1" || service.doneIDs[1] != "T-2" {
		t.Fatalf("doneIDs = %#v", service.doneIDs)
	}
	if len(runner.tasks) != 2 || runner.tasks[0].ID != "T-1" || runner.tasks[1].ID != "T-2" {
		t.Fatalf("runner.tasks = %#v", runner.tasks)
	}
	if !strings.Contains(out.String(), "autopilot complete: 2 task(s) processed") {
		t.Fatalf("output = %q", out.String())
	}
}

func TestAutopilotStopsOnRunnerFailure(t *testing.T) {
	t.Parallel()

	service := &fakeService{
		pickQueue: []client.Task{{ID: "T-1", Title: "First", Status: client.TaskStatusReady}},
	}
	runner := &fakeAutopilotRunner{
		results: []agent.Result{{Succeeded: false, ExitCode: 7}},
	}

	err := runAutopilot(context.Background(), Dependencies{
		Service: service,
		Stdout:  &bytes.Buffer{},
	}, runner, config.Profile{ProjectID: "proj-1", Workspace: t.TempDir()}, config.AgentProfile{Name: "codex"}, 0)
	if err == nil || !strings.Contains(err.Error(), "failed with exit code 7") {
		t.Fatalf("runAutopilot() error = %v", err)
	}
	if len(service.doneIDs) != 0 {
		t.Fatalf("doneIDs = %#v", service.doneIDs)
	}
}

func TestAutopilotHonorsMaxTasks(t *testing.T) {
	t.Parallel()

	service := &fakeService{
		pickQueue: []client.Task{
			{ID: "T-1", Title: "First", Status: client.TaskStatusReady},
			{ID: "T-2", Title: "Second", Status: client.TaskStatusReady},
		},
	}
	runner := &fakeAutopilotRunner{
		results: []agent.Result{
			{Succeeded: true, ExitCode: 0},
			{Succeeded: true, ExitCode: 0},
		},
	}
	var out bytes.Buffer

	err := runAutopilot(context.Background(), Dependencies{
		Service: service,
		Stdout:  &out,
	}, runner, config.Profile{ProjectID: "proj-1", Workspace: t.TempDir()}, config.AgentProfile{Name: "codex"}, 1)
	if err != nil {
		t.Fatalf("runAutopilot() error = %v", err)
	}
	if len(service.doneIDs) != 1 || service.doneIDs[0] != "T-1" {
		t.Fatalf("doneIDs = %#v", service.doneIDs)
	}
	if !strings.Contains(out.String(), "autopilot limit reached: 1 task(s)") {
		t.Fatalf("output = %q", out.String())
	}
}

func waitForMsg(t *testing.T, ch <-chan tea.Msg) tea.Msg {
	t.Helper()
	select {
	case msg := <-ch:
		return msg
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for message")
		return nil
	}
}

type fakeBoardProgram struct {
	msgs chan tea.Msg
}

func (f *fakeBoardProgram) Send(msg tea.Msg) {
	f.msgs <- msg
}

type fakeBoardConnector struct {
	events <-chan client.Event
	errs   <-chan error
	closed int
}

func (f *fakeBoardConnector) Connect(context.Context) (<-chan client.Event, <-chan error, func() error, error) {
	return f.events, f.errs, func() error {
		f.closed++
		return nil
	}, nil
}

type fakeAutopilotRunner struct {
	tasks   []client.Task
	results []agent.Result
}

func (f *fakeAutopilotRunner) Run(_ context.Context, _ string, _ config.AgentProfile, task client.Task, _ string, _ func(agent.Event)) (agent.Result, error) {
	f.tasks = append(f.tasks, task)
	if len(f.results) == 0 {
		return agent.Result{Succeeded: true, ExitCode: 0}, nil
	}
	result := f.results[0]
	f.results = f.results[1:]
	return result, nil
}

type fakeGit struct {
	branch string
}

func (g fakeGit) EnsureBranch(context.Context, string, client.Task) (string, error) {
	return g.branch, nil
}
