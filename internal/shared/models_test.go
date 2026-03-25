package shared

import (
	"testing"

	"github.com/google/uuid"
)

func TestProjectValidate(t *testing.T) {
	t.Parallel()

	project := Project{Key: "PROJ", Name: "Project"}
	if err := project.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}

	project.Key = ""
	if err := project.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestMembershipValidate(t *testing.T) {
	t.Parallel()

	membership := Membership{ProjectID: uuid.New(), UserID: "u1", Role: RoleDeveloper}
	if err := membership.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}

	membership.Role = "invalid"
	if err := membership.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestMembershipValidateRejectsLegacyRole(t *testing.T) {
	t.Parallel()

	membership := Membership{ProjectID: uuid.New(), UserID: "u1", Role: RoleMember}
	if err := membership.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestEpicValidate(t *testing.T) {
	t.Parallel()

	epic := Epic{ProjectID: uuid.New(), Key: "E-1", Title: "Epic", Status: StatusReady}
	if err := epic.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}

	epic.Status = "invalid"
	if err := epic.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestEpicValidateRejectsLegacyStatus(t *testing.T) {
	t.Parallel()

	epic := Epic{ProjectID: uuid.New(), Key: "E-1", Title: "Epic", Status: StatusPlanned}
	if err := epic.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestStoryValidate(t *testing.T) {
	t.Parallel()

	story := Story{ProjectID: uuid.New(), Key: "S-1", Title: "Story", Status: StatusReady}
	if err := story.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}

	story.Title = ""
	if err := story.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestTaskValidate(t *testing.T) {
	t.Parallel()

	task := Task{
		ProjectID:       uuid.New(),
		Title:           "Task",
		Status:          StatusReady,
		Priority:        PriorityMedium,
		AssigneeAgentID: AgentIdentifierUnassigned,
	}
	if err := task.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestTaskValidateRejectsLegacyStatus(t *testing.T) {
	t.Parallel()

	task := Task{
		ProjectID:       uuid.New(),
		Title:           "Task",
		Status:          StatusArchived,
		Priority:        PriorityMedium,
		AssigneeAgentID: AgentIdentifierUnassigned,
	}
	if err := task.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestTaskValidateRequiresAgentWhenInProgress(t *testing.T) {
	t.Parallel()

	task := Task{
		ProjectID:       uuid.New(),
		Title:           "Task",
		Status:          StatusInProgress,
		Priority:        PriorityMedium,
		AssigneeAgentID: AgentIdentifierUnassigned,
	}
	if err := task.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}

func TestTaskValidateRejectsInvalidAssigneeType(t *testing.T) {
	t.Parallel()

	task := Task{
		ProjectID:       uuid.New(),
		Title:           "Task",
		Status:          StatusReady,
		Priority:        PriorityMedium,
		AssigneeAgentID: AgentIdentifierUnassigned,
		AssigneeType:    "robot",
	}
	if err := task.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want non-nil")
	}
}
