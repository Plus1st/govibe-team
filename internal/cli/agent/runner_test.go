package agent

import (
	"context"
	"testing"

	"github.com/0xtonytr/gopro/internal/cli/client"
	"github.com/0xtonytr/gopro/internal/cli/config"
)

type fakeGit struct {
	branch string
}

func (g fakeGit) EnsureBranch(context.Context, string, client.Task) (string, error) {
	return g.branch, nil
}

func TestRunnerRun(t *testing.T) {
	t.Parallel()
	runner := &Runner{Git: fakeGit{branch: "ko/T-1-test"}}
	result, err := runner.Run(context.Background(), t.TempDir(), config.AgentProfile{
		Name:    "echo",
		Command: "printf 'done:%s' {{task_id}}",
	}, client.Task{ID: "T-1", Title: "Test", Status: client.TaskStatusBacklog}, "ctx", nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !result.Succeeded {
		t.Fatalf("Succeeded = false, stderr=%s", result.Stderr)
	}
	if result.Branch != "ko/T-1-test" {
		t.Fatalf("Branch = %q", result.Branch)
	}
}

func TestBranchName(t *testing.T) {
	t.Parallel()
	branch := BranchName(client.Task{ID: "42", Title: "Fix CLI & TUI"})
	if branch != "ko/42-fix-cli-tui" {
		t.Fatalf("BranchName() = %q", branch)
	}
}

func TestRunnerRunReturnsExitCodeOnFailure(t *testing.T) {
	t.Parallel()

	runner := &Runner{Git: fakeGit{branch: "ko/T-2-fail"}}
	result, err := runner.Run(context.Background(), t.TempDir(), config.AgentProfile{
		Name:    "fail",
		Command: "echo boom >&2; exit 7",
	}, client.Task{ID: "T-2", Title: "Broken", Status: client.TaskStatusBacklog}, "ctx", nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Succeeded {
		t.Fatal("Succeeded = true")
	}
	if result.ExitCode != 7 {
		t.Fatalf("ExitCode = %d", result.ExitCode)
	}
	if result.Summary == "" {
		t.Fatal("Summary = empty")
	}
}

func TestRunnerUsesExistingTaskBranchWithoutGit(t *testing.T) {
	t.Parallel()

	runner := &Runner{}
	result, err := runner.Run(context.Background(), t.TempDir(), config.AgentProfile{
		Name:    "echo",
		Command: "printf 'branch:%s' {{branch}}",
	}, client.Task{ID: "T-3", Title: "Existing", Status: client.TaskStatusBacklog, Branch: "ko/T-3-existing"}, "ctx", nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Branch != "ko/T-3-existing" {
		t.Fatalf("Branch = %q", result.Branch)
	}
	if !result.Succeeded {
		t.Fatalf("Succeeded = false, stderr=%s", result.Stderr)
	}
}
