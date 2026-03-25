package agent

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/0xtonytr/gopro/internal/cli/client"
	"github.com/0xtonytr/gopro/internal/cli/config"
)

type Event struct {
	Kind    string
	Message string
}

type Result struct {
	Branch    string
	ExitCode  int
	Summary   string
	Stdout    string
	Stderr    string
	Succeeded bool
}

type Runner struct {
	Git Git
}

func NewRunner() *Runner {
	return &Runner{Git: LocalGit{}}
}

func (r *Runner) Run(ctx context.Context, workspace string, agent config.AgentProfile, task client.Task, projectContext string, emit func(Event)) (Result, error) {
	branch := task.Branch
	var err error
	if branch == "" && r.Git != nil {
		branch, err = r.Git.EnsureBranch(ctx, workspace, task)
		if err != nil {
			return Result{}, fmt.Errorf("ensure branch: %w", err)
		}
		if emit != nil {
			emit(Event{Kind: "branch", Message: branch})
		}
	}

	prompt, err := RenderPrompt(agent.Template, PromptData{
		Task:           task,
		Branch:         branch,
		ProjectContext: projectContext,
	})
	if err != nil {
		return Result{}, fmt.Errorf("render prompt: %w", err)
	}
	command := strings.ReplaceAll(agent.Command, "{{prompt}}", shellQuote(prompt))
	command = strings.ReplaceAll(command, "{{branch}}", shellQuote(branch))
	command = strings.ReplaceAll(command, "{{task_id}}", shellQuote(task.ID))

	cmd := exec.CommandContext(ctx, "/bin/sh", "-lc", command)
	cmd.Dir = workspace
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	exitCode := 0
	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			return Result{}, fmt.Errorf("run command: %w", runErr)
		}
	}

	result := Result{
		Branch:    branch,
		ExitCode:  exitCode,
		Stdout:    stdout.String(),
		Stderr:    stderr.String(),
		Summary:   SummarizeOutput(stdout.String(), stderr.String()),
		Succeeded: exitCode == 0,
	}
	if emit != nil {
		emit(Event{Kind: "summary", Message: result.Summary})
	}
	return result, nil
}

func SummarizeOutput(stdout, stderr string) string {
	lines := []string{}
	for _, chunk := range []string{stdout, stderr} {
		for _, line := range strings.Split(strings.TrimSpace(chunk), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				lines = append(lines, line)
			}
		}
	}
	if len(lines) == 0 {
		return "no output"
	}
	if len(lines) > 6 {
		lines = lines[len(lines)-6:]
	}
	return strings.Join(lines, " | ")
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
