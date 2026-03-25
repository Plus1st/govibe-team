package decomposer_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/0xtonytr/gopro/internal/server/decomposer"
	"github.com/0xtonytr/gopro/internal/shared"
)

type memoryCommitStore struct {
	epics []shared.Epic
	tasks []shared.Task
}

func (m *memoryCommitStore) CreateEpic(_ context.Context, epic shared.Epic) (shared.Epic, error) {
	epic.ID = uuid.New()
	epic.CreatedAt = time.Now().UTC()
	epic.UpdatedAt = epic.CreatedAt
	m.epics = append(m.epics, epic)
	return epic, nil
}

func (m *memoryCommitStore) CreateStory(_ context.Context, story shared.Story) (shared.Story, error) {
	story.ID = uuid.New()
	story.CreatedAt = time.Now().UTC()
	story.UpdatedAt = story.CreatedAt
	return story, nil
}

func (m *memoryCommitStore) CreateTask(_ context.Context, task shared.Task) (shared.Task, error) {
	task.ID = uuid.New()
	task.CreatedAt = time.Now().UTC()
	task.UpdatedAt = task.CreatedAt
	m.tasks = append(m.tasks, task)
	return task, nil
}

func (m *memoryCommitStore) AddTaskDependency(_ context.Context, _ shared.TaskDependency) error {
	return nil
}

func TestHeuristicDraftLifecycle(t *testing.T) {
	t.Parallel()

	store := &memoryCommitStore{}
	service := decomposer.NewService(decomposer.HeuristicAdapter{}, store)

	draft, err := service.CreateDraft(context.Background(), uuid.New(), "alice", "# Platform\n## Auth\n- Create session service\n- Add callback handler depends on Create session service")
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	if len(draft.Spec.Epics) != 1 {
		t.Fatalf("expected 1 epic, got %d", len(draft.Spec.Epics))
	}

	approved, err := service.ApproveDraft(context.Background(), draft.ID)
	if err != nil {
		t.Fatalf("approve draft: %v", err)
	}
	if approved.Status != decomposer.DraftStatusApproved {
		t.Fatalf("expected approved status, got %s", approved.Status)
	}
	if len(store.tasks) != 2 {
		t.Fatalf("expected 2 committed tasks, got %d", len(store.tasks))
	}
	for _, task := range store.tasks {
		if task.Status != shared.StatusBacklog {
			t.Fatalf("expected backlog task status, got %s", task.Status)
		}
	}
}

func TestCreateDraftRejectsEmptyMarkdown(t *testing.T) {
	t.Parallel()

	service := decomposer.NewService(decomposer.HeuristicAdapter{}, &memoryCommitStore{})
	if _, err := service.CreateDraft(context.Background(), uuid.New(), "alice", "   "); err == nil {
		t.Fatal("CreateDraft() error = nil, want non-nil")
	}
}

func TestHeuristicAdapterCreatesImplicitContainersAndRewritesDependencies(t *testing.T) {
	t.Parallel()

	spec, err := (decomposer.HeuristicAdapter{}).Generate(context.Background(), "", "- Build API\n- Test API depends on Build API")
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if len(spec.Epics) != 1 {
		t.Fatalf("expected 1 epic, got %d", len(spec.Epics))
	}
	if len(spec.Epics[0].Stories) != 1 {
		t.Fatalf("expected 1 story, got %d", len(spec.Epics[0].Stories))
	}
	tasks := spec.Epics[0].Stories[0].Tasks
	if len(tasks) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(tasks))
	}
	if len(tasks[1].DependsOn) != 1 || tasks[1].DependsOn[0] != tasks[0].TempID {
		t.Fatalf("expected dependency rewrite to %q, got %#v", tasks[0].TempID, tasks[1].DependsOn)
	}
}
