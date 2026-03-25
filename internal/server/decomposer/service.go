package decomposer

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/0xtonytr/gopro/internal/shared"
)

type DraftStatus string

const (
	DraftStatusPending  DraftStatus = "pending_review"
	DraftStatusApproved DraftStatus = "approved"
)

type Draft struct {
	ID        uuid.UUID   `json:"id"`
	ProjectID uuid.UUID   `json:"project_id"`
	Status    DraftStatus `json:"status"`
	Prompt    string      `json:"prompt"`
	Spec      DraftSpec   `json:"spec"`
	CreatedBy string      `json:"created_by"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

type DraftSpec struct {
	Epics []EpicDraft `json:"epics"`
}

type EpicDraft struct {
	TempID      string       `json:"temp_id"`
	Key         string       `json:"key"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Stories     []StoryDraft `json:"stories"`
}

type StoryDraft struct {
	TempID      string      `json:"temp_id"`
	Key         string      `json:"key"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Tasks       []TaskDraft `json:"tasks"`
}

type TaskDraft struct {
	TempID      string   `json:"temp_id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Priority    string   `json:"priority"`
	DependsOn   []string `json:"depends_on,omitempty"`
}

type DraftRequest struct {
	Markdown string `json:"markdown"`
}

type LLMAdapter interface {
	Generate(ctx context.Context, prompt string, markdown string) (DraftSpec, error)
}

type CommitStore interface {
	CreateEpic(ctx context.Context, epic shared.Epic) (shared.Epic, error)
	CreateStory(ctx context.Context, story shared.Story) (shared.Story, error)
	CreateTask(ctx context.Context, task shared.Task) (shared.Task, error)
	AddTaskDependency(ctx context.Context, dep shared.TaskDependency) error
}

type Service struct {
	adapter LLMAdapter
	store   CommitStore

	mu     sync.RWMutex
	drafts map[uuid.UUID]Draft
}

func NewService(adapter LLMAdapter, store CommitStore) *Service {
	return &Service{
		adapter: adapter,
		store:   store,
		drafts:  make(map[uuid.UUID]Draft),
	}
}

func (s *Service) BuildPrompt(projectID uuid.UUID, markdown string) string {
	return strings.TrimSpace(fmt.Sprintf(`
You are a decomposition planner for project %s.
Extract epics, stories, tasks, priorities, and explicit dependencies from the markdown below.
Return a reviewable draft before anything is persisted.

Markdown:
%s
`, projectID, markdown))
}

func (s *Service) CreateDraft(ctx context.Context, projectID uuid.UUID, author string, markdown string) (Draft, error) {
	if strings.TrimSpace(markdown) == "" {
		return Draft{}, errors.New("markdown is required")
	}

	prompt := s.BuildPrompt(projectID, markdown)
	spec, err := s.adapter.Generate(ctx, prompt, markdown)
	if err != nil {
		return Draft{}, err
	}

	now := time.Now().UTC()
	draft := Draft{
		ID:        uuid.New(),
		ProjectID: projectID,
		Status:    DraftStatusPending,
		Prompt:    prompt,
		Spec:      spec,
		CreatedBy: author,
		CreatedAt: now,
		UpdatedAt: now,
	}

	s.mu.Lock()
	s.drafts[draft.ID] = draft
	s.mu.Unlock()

	return draft, nil
}

func (s *Service) GetDraft(_ context.Context, draftID uuid.UUID) (Draft, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	draft, ok := s.drafts[draftID]
	return draft, ok
}

func (s *Service) ApproveDraft(ctx context.Context, draftID uuid.UUID) (Draft, error) {
	s.mu.Lock()
	draft, ok := s.drafts[draftID]
	if !ok {
		s.mu.Unlock()
		return Draft{}, errors.New("draft not found")
	}
	if draft.Status == DraftStatusApproved {
		s.mu.Unlock()
		return draft, nil
	}
	s.mu.Unlock()

	taskMap := make(map[string]uuid.UUID)

	for epicIndex, epicDraft := range draft.Spec.Epics {
		epic, err := s.store.CreateEpic(ctx, shared.Epic{
			ProjectID:   draft.ProjectID,
			Key:         epicDraft.Key,
			Title:       epicDraft.Title,
			Description: epicDraft.Description,
			Status:      shared.StatusBacklog,
			Rank:        epicIndex + 1,
		})
		if err != nil {
			return Draft{}, err
		}

		for storyIndex, storyDraft := range epicDraft.Stories {
			epicID := epic.ID
			story, err := s.store.CreateStory(ctx, shared.Story{
				ProjectID:   draft.ProjectID,
				EpicID:      &epicID,
				Key:         storyDraft.Key,
				Title:       storyDraft.Title,
				Description: storyDraft.Description,
				Status:      shared.StatusBacklog,
				Rank:        storyIndex + 1,
			})
			if err != nil {
				return Draft{}, err
			}

			for taskIndex, taskDraft := range storyDraft.Tasks {
				storyID := story.ID
				task, err := s.store.CreateTask(ctx, shared.Task{
					ProjectID:       draft.ProjectID,
					EpicID:          &epicID,
					StoryID:         &storyID,
					Title:           taskDraft.Title,
					Description:     taskDraft.Description,
					Status:          shared.StatusBacklog,
					Priority:        normalizePriority(taskDraft.Priority),
					AssigneeAgentID: shared.AgentIdentifierUnassigned,
					DependencyReady: len(taskDraft.DependsOn) == 0,
					Rank:            taskIndex + 1,
				})
				if err != nil {
					return Draft{}, err
				}
				taskMap[taskDraft.TempID] = task.ID
			}
		}
	}

	for _, epicDraft := range draft.Spec.Epics {
		for _, storyDraft := range epicDraft.Stories {
			for _, taskDraft := range storyDraft.Tasks {
				taskID := taskMap[taskDraft.TempID]
				for _, depRef := range taskDraft.DependsOn {
					depID, ok := taskMap[depRef]
					if !ok {
						continue
					}
					if err := s.store.AddTaskDependency(ctx, shared.TaskDependency{
						TaskID:          taskID,
						DependsOnTaskID: depID,
						CreatedAt:       time.Now().UTC(),
					}); err != nil {
						return Draft{}, err
					}
				}
			}
		}
	}

	s.mu.Lock()
	draft.Status = DraftStatusApproved
	draft.UpdatedAt = time.Now().UTC()
	s.drafts[draft.ID] = draft
	s.mu.Unlock()

	return draft, nil
}

type HeuristicAdapter struct{}

func (HeuristicAdapter) Generate(_ context.Context, _ string, markdown string) (DraftSpec, error) {
	lines := strings.Split(markdown, "\n")

	spec := DraftSpec{}
	var currentEpic *EpicDraft
	var currentStory *StoryDraft
	taskIndex := 0
	dependencyPattern := regexp.MustCompile(`(?i)depends on ([a-z0-9\-_ ]+)`)

	flushStory := func() {
		if currentEpic == nil || currentStory == nil {
			return
		}
		currentEpic.Stories = append(currentEpic.Stories, *currentStory)
		currentStory = nil
	}
	flushEpic := func() {
		if currentEpic == nil {
			return
		}
		flushStory()
		spec.Epics = append(spec.Epics, *currentEpic)
		currentEpic = nil
	}

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}

		switch {
		case strings.HasPrefix(line, "# "):
			flushEpic()
			title := strings.TrimSpace(strings.TrimPrefix(line, "# "))
			currentEpic = &EpicDraft{
				TempID:      slugID("epic", title),
				Key:         slugKey("EPIC", title),
				Title:       title,
				Description: title,
			}
		case strings.HasPrefix(line, "## "):
			if currentEpic == nil {
				currentEpic = &EpicDraft{
					TempID:      "epic-import",
					Key:         "EPIC-IMPORT",
					Title:       "Imported Epic",
					Description: "Implicit epic created from markdown import",
				}
			}
			flushStory()
			title := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			currentStory = &StoryDraft{
				TempID:      slugID("story", title),
				Key:         slugKey("STORY", title),
				Title:       title,
				Description: title,
			}
		case strings.HasPrefix(line, "- "), strings.HasPrefix(line, "* "):
			if currentEpic == nil {
				currentEpic = &EpicDraft{
					TempID:      "epic-import",
					Key:         "EPIC-IMPORT",
					Title:       "Imported Epic",
					Description: "Implicit epic created from markdown import",
				}
			}
			if currentStory == nil {
				currentStory = &StoryDraft{
					TempID:      "story-import",
					Key:         "STORY-IMPORT",
					Title:       "Imported Story",
					Description: "Implicit story created from markdown import",
				}
			}

			taskIndex++
			title := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "- "), "* "))
			task := TaskDraft{
				TempID:      fmt.Sprintf("task-%d", taskIndex),
				Title:       title,
				Description: title,
				Priority:    inferPriority(title),
			}

			if matches := dependencyPattern.FindStringSubmatch(title); len(matches) == 2 {
				task.DependsOn = []string{strings.ToLower(strings.TrimSpace(matches[1]))}
			}
			currentStory.Tasks = append(currentStory.Tasks, task)
		}
	}

	flushEpic()

	if len(spec.Epics) == 0 {
		return DraftSpec{}, errors.New("markdown did not produce any decomposition items")
	}

	for i := range spec.Epics {
		for j := range spec.Epics[i].Stories {
			for k := range spec.Epics[i].Stories[j].Tasks {
				spec.Epics[i].Stories[j].Tasks[k].DependsOn = rewriteDependencyRefs(spec.Epics[i].Stories[j].Tasks, spec.Epics[i].Stories[j].Tasks[k].DependsOn)
			}
		}
	}

	return spec, nil
}

func rewriteDependencyRefs(tasks []TaskDraft, refs []string) []string {
	if len(refs) == 0 {
		return nil
	}
	index := make(map[string]string, len(tasks))
	for _, task := range tasks {
		index[strings.ToLower(task.Title)] = task.TempID
		index[strings.ToLower(task.TempID)] = task.TempID
	}

	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		if mapped, ok := index[strings.ToLower(ref)]; ok {
			out = append(out, mapped)
		}
	}
	return out
}

func slugID(prefix, title string) string {
	return strings.ToLower(prefix + "-" + strings.ReplaceAll(strings.ReplaceAll(title, " ", "-"), "/", "-"))
}

func slugKey(prefix, title string) string {
	clean := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(title, " ", "-"), "/", "-"))
	if len(clean) > 24 {
		clean = clean[:24]
	}
	return prefix + "-" + clean
}

func inferPriority(text string) string {
	text = strings.ToLower(text)
	switch {
	case strings.Contains(text, "urgent"), strings.Contains(text, "critical"):
		return shared.PriorityUrgent
	case strings.Contains(text, "high"):
		return shared.PriorityHigh
	case strings.Contains(text, "low"):
		return shared.PriorityLow
	default:
		return shared.PriorityMedium
	}
}

func normalizePriority(priority string) string {
	switch priority {
	case shared.PriorityLow, shared.PriorityMedium, shared.PriorityHigh, shared.PriorityUrgent:
		return priority
	default:
		return shared.PriorityMedium
	}
}
