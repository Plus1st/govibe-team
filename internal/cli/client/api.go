package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/0xtonytr/gopro/internal/shared"
)

var ErrOffline = errors.New("offline")

type TokenProvider interface {
	Token(ctx context.Context) (string, error)
}

type StaticToken string

func (s StaticToken) Token(context.Context) (string, error) {
	return string(s), nil
}

type APIClient struct {
	baseURL   string
	projectID string
	userID    string
	userName  string
	role      string
	http      *http.Client
	token     TokenProvider
}

func NewAPIClient(baseURL, projectID, userID, userName, role string, token TokenProvider, httpClient *http.Client) *APIClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &APIClient{
		baseURL:   strings.TrimRight(baseURL, "/"),
		projectID: projectID,
		userID:    userID,
		userName:  userName,
		role:      role,
		http:      httpClient,
		token:     token,
	}
}

func (c *APIClient) CloneProject(ctx context.Context, projectID string) (Project, error) {
	var out shared.ProjectListResponse
	if err := c.do(ctx, http.MethodGet, "/api/projects", nil, &out); err != nil {
		return Project{}, err
	}
	for _, project := range out.Projects {
		if project.ID.String() == projectID || strings.EqualFold(project.Key, projectID) || strings.EqualFold(project.Name, projectID) {
			return Project{
				ID:      project.ID.String(),
				Name:    project.Name,
				RepoURL: "",
			}, nil
		}
	}
	return Project{}, fmt.Errorf("project %s not found", projectID)
}

func (c *APIClient) Ingest(ctx context.Context, source string) error {
	projectID, err := c.requireProjectID()
	if err != nil {
		return err
	}
	_, description, err := ingestPayload(source)
	if err != nil {
		return err
	}
	var draft struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodPost, "/api/projects/"+projectID+"/ingest/markdown/drafts", map[string]string{
		"markdown": description,
	}, &draft); err != nil {
		return err
	}
	if err := c.do(ctx, http.MethodPost, "/api/projects/"+projectID+"/ingest/markdown/drafts/"+draft.ID+"/approve", nil, nil); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/api/projects/"+projectID+"/orchestrator/run", nil, nil)
}

func (c *APIClient) Tasks(ctx context.Context) ([]Task, error) {
	projectID, err := c.requireProjectID()
	if err != nil {
		return nil, err
	}
	var out []shared.Task
	if err := c.do(ctx, http.MethodGet, "/api/projects/"+projectID+"/tasks", nil, &out); err != nil {
		return nil, err
	}
	tasks := make([]Task, 0, len(out))
	for _, task := range out {
		tasks = append(tasks, fromSharedTask(task))
	}
	return tasks, nil
}

func (c *APIClient) Pick(ctx context.Context) (Task, error) {
	tasks, err := c.Tasks(ctx)
	if err != nil {
		return Task{}, err
	}
	if len(tasks) == 0 {
		return Task{}, errors.New("no tasks available")
	}
	slices.SortStableFunc(tasks, compareTasksForPick)
	for _, task := range tasks {
		if task.Status == TaskStatusReady {
			return task, nil
		}
	}
	return Task{}, errors.New("no ready tasks available")
}

func (c *APIClient) Status(ctx context.Context, taskID string) (Status, error) {
	board, err := c.board(ctx)
	if err != nil {
		return Status{}, err
	}
	status := Status{
		Project: Project{
			ID:   board.Snapshot.Project.ID.String(),
			Name: board.Snapshot.Project.Name,
		},
		TotalTasks: len(board.Snapshot.Tasks),
	}
	for _, task := range board.Snapshot.Tasks {
		if task.Status == shared.StatusDone {
			status.DoneTasks++
		}
	}
	if taskID != "" {
		task, err := c.taskByID(ctx, taskID)
		if err != nil {
			return Status{}, err
		}
		status.LastSyncUTC = task.UpdatedAt.UTC().Format(time.RFC3339)
	}
	return status, nil
}

func (c *APIClient) Topology(ctx context.Context) (shared.SystemTopologyResponse, error) {
	projectID, err := c.requireProjectID()
	if err != nil {
		return shared.SystemTopologyResponse{}, err
	}
	var out shared.SystemTopologyResponse
	err = c.do(ctx, http.MethodGet, "/api/projects/"+projectID+"/topology", nil, &out)
	return out, err
}

func (c *APIClient) Done(ctx context.Context, taskID string) error {
	projectID, err := c.requireProjectID()
	if err != nil {
		return err
	}
	current, err := c.taskByID(ctx, taskID)
	if err != nil {
		return err
	}
	if current.Assignee == "" {
		var claimed shared.TaskResponse
		if err := c.do(ctx, http.MethodPost, "/api/projects/"+projectID+"/tasks/"+taskID+"/claim", shared.ClaimTaskRequest{
			AgentID:       "ko-cli",
			ClaimedBy:     firstNonEmpty(c.userID, "ko"),
			ExpectVersion: current.Version,
		}, &claimed); err != nil {
			return err
		}
		current = fromSharedTask(claimed.Task)
	}
	if current.Status != TaskStatusInProgress {
		var progressed shared.TaskResponse
		if err := c.do(ctx, http.MethodPost, "/api/projects/"+projectID+"/tasks/"+taskID+"/status", shared.UpdateTaskStatusRequest{
			Status:        shared.StatusInProgress,
			ActorID:       firstNonEmpty(c.userID, "ko"),
			ActorType:     "user",
			ExpectVersion: current.Version,
		}, &progressed); err != nil {
			return err
		}
		current = fromSharedTask(progressed.Task)
	}
	return c.do(ctx, http.MethodPost, "/api/projects/"+projectID+"/tasks/"+taskID+"/status", shared.UpdateTaskStatusRequest{
		Status:        shared.StatusDone,
		ActorID:       firstNonEmpty(c.userID, "ko"),
		ActorType:     "user",
		ExpectVersion: current.Version,
	}, nil)
}

func (c *APIClient) AddAgent(ctx context.Context, agent Agent) error {
	return nil
}

func (c *APIClient) do(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode body: %w", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.userID != "" {
		req.Header.Set("X-User-ID", c.userID)
	}
	if c.role != "" {
		req.Header.Set("X-Role", c.role)
	}
	if c.token != nil {
		token, err := c.token.Token(ctx)
		if err != nil {
			return fmt.Errorf("resolve token: %w", err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if isOfflineError(err) {
			return ErrOffline
		}
		return fmt.Errorf("send request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		return fmt.Errorf("api %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func isOfflineError(err error) bool {
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr)
}

func (c *APIClient) board(ctx context.Context) (shared.BoardResponse, error) {
	projectID, err := c.requireProjectID()
	if err != nil {
		return shared.BoardResponse{}, err
	}
	var out shared.BoardResponse
	err = c.do(ctx, http.MethodGet, "/api/projects/"+projectID+"/board", nil, &out)
	return out, err
}

func (c *APIClient) requireProjectID() (string, error) {
	if strings.TrimSpace(c.projectID) == "" {
		return "", errors.New("project_id is not configured")
	}
	return c.projectID, nil
}

func (c *APIClient) taskByID(ctx context.Context, taskID string) (Task, error) {
	tasks, err := c.Tasks(ctx)
	if err != nil {
		return Task{}, err
	}
	for _, task := range tasks {
		if task.ID == taskID {
			return task, nil
		}
	}
	return Task{}, fmt.Errorf("task %s not found", taskID)
}

func fromSharedTask(task shared.Task) Task {
	return Task{
		ID:          task.ID.String(),
		Title:       task.Title,
		Description: task.Description,
		Status:      TaskStatus(task.Status),
		Priority:    task.Priority,
		Assignee:    task.AssigneeUserID,
		ProjectID:   task.ProjectID.String(),
		Version:     task.Version,
		UpdatedAt:   task.UpdatedAt,
	}
}

func compareTasksForPick(a, b Task) int {
	if priority := taskPriorityRank(a.Priority) - taskPriorityRank(b.Priority); priority != 0 {
		return priority
	}
	if !a.UpdatedAt.Equal(b.UpdatedAt) {
		if a.UpdatedAt.Before(b.UpdatedAt) {
			return -1
		}
		return 1
	}
	return strings.Compare(a.ID, b.ID)
}

func taskPriorityRank(priority string) int {
	switch priority {
	case shared.PriorityUrgent:
		return 0
	case shared.PriorityHigh:
		return 1
	case shared.PriorityMedium:
		return 2
	case shared.PriorityLow:
		return 3
	default:
		return 4
	}
}

func ingestPayload(source string) (string, string, error) {
	if info, err := os.Stat(source); err == nil && !info.IsDir() {
		raw, err := os.ReadFile(source)
		if err != nil {
			return "", "", fmt.Errorf("read source: %w", err)
		}
		title := strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
		title = strings.TrimSpace(strings.ReplaceAll(title, "_", " "))
		if title == "" {
			title = "Ingested task"
		}
		return title, string(raw), nil
	}
	return source, source, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

type Service interface {
	CloneProject(ctx context.Context, projectID string) (Project, error)
	Ingest(ctx context.Context, source string) error
	Tasks(ctx context.Context) ([]Task, error)
	Pick(ctx context.Context) (Task, error)
	Status(ctx context.Context, taskID string) (Status, error)
	Topology(ctx context.Context) (shared.SystemTopologyResponse, error)
	Done(ctx context.Context, taskID string) error
	AddAgent(ctx context.Context, agent Agent) error
}

type OfflineService struct {
	remote Service
	cache  *Cache
	queue  *Queue
}

func NewOfflineService(remote Service, cache *Cache, queue *Queue) *OfflineService {
	return &OfflineService{remote: remote, cache: cache, queue: queue}
}

func (s *OfflineService) CloneProject(ctx context.Context, projectID string) (Project, error) {
	project, err := s.remote.CloneProject(ctx, projectID)
	if err != nil {
		if errors.Is(err, ErrOffline) {
			if s.queue != nil {
				_, _ = s.queue.Enqueue("clone_project", map[string]any{"project_id": projectID})
			}
			var cached Project
			if s.cache != nil && s.cache.Load("project", &cached) == nil {
				return cached, nil
			}
		}
		return Project{}, err
	}
	if s.cache != nil {
		_ = s.cache.Save("project", project)
	}
	return project, nil
}

func (s *OfflineService) Ingest(ctx context.Context, source string) error {
	err := s.remote.Ingest(ctx, source)
	if errors.Is(err, ErrOffline) && s.queue != nil {
		_, qErr := s.queue.Enqueue("ingest", map[string]any{"source": source})
		return qErr
	}
	return err
}

func (s *OfflineService) Tasks(ctx context.Context) ([]Task, error) {
	tasks, err := s.remote.Tasks(ctx)
	if err != nil {
		if errors.Is(err, ErrOffline) && s.cache != nil {
			var cached []Task
			if cErr := s.cache.Load("tasks", &cached); cErr == nil {
				return cached, nil
			}
		}
		return nil, err
	}
	if s.cache != nil {
		_ = s.cache.Save("tasks", tasks)
	}
	return tasks, nil
}

func (s *OfflineService) Pick(ctx context.Context) (Task, error) {
	task, err := s.remote.Pick(ctx)
	if errors.Is(err, ErrOffline) && s.queue != nil {
		_, _ = s.queue.Enqueue("pick", map[string]any{})
	}
	return task, err
}

func (s *OfflineService) Status(ctx context.Context, taskID string) (Status, error) {
	status, err := s.remote.Status(ctx, taskID)
	if err != nil {
		if errors.Is(err, ErrOffline) && s.cache != nil {
			var cached Status
			if cErr := s.cache.Load("status", &cached); cErr == nil {
				if s.queue != nil {
					items, _ := s.queue.All()
					cached.QueuedOps = len(items)
				}
				return cached, nil
			}
		}
		return Status{}, err
	}
	if s.cache != nil {
		_ = s.cache.Save("status", status)
	}
	return status, nil
}

func (s *OfflineService) Topology(ctx context.Context) (shared.SystemTopologyResponse, error) {
	return s.remote.Topology(ctx)
}

func (s *OfflineService) Done(ctx context.Context, taskID string) error {
	err := s.remote.Done(ctx, taskID)
	if errors.Is(err, ErrOffline) && s.queue != nil {
		_, qErr := s.queue.Enqueue("done", map[string]any{"task_id": taskID})
		return qErr
	}
	return err
}

func (s *OfflineService) AddAgent(ctx context.Context, agent Agent) error {
	err := s.remote.AddAgent(ctx, agent)
	if errors.Is(err, ErrOffline) && s.queue != nil {
		_, qErr := s.queue.Enqueue("add_agent", map[string]any{
			"name":     agent.Name,
			"type":     agent.Type,
			"command":  agent.Command,
			"template": agent.Template,
		})
		return qErr
	}
	return err
}
