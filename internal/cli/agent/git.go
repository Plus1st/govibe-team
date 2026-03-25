package agent

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"github.com/0xtonytr/gopro/internal/cli/client"
)

type Git interface {
	EnsureBranch(ctx context.Context, workspace string, task client.Task) (string, error)
}

type LocalGit struct{}

var branchSanitizer = regexp.MustCompile(`[^a-z0-9._/-]+`)
var repeatedDashSanitizer = regexp.MustCompile(`-+`)

func BranchName(task client.Task) string {
	base := strings.ToLower(task.Title)
	base = strings.ReplaceAll(base, " ", "-")
	base = branchSanitizer.ReplaceAllString(base, "-")
	base = repeatedDashSanitizer.ReplaceAllString(base, "-")
	base = strings.Trim(base, "-/")
	if len(base) > 40 {
		base = base[:40]
	}
	if base == "" {
		base = "task"
	}
	return fmt.Sprintf("ko/%s-%s", task.ID, base)
}

func (LocalGit) EnsureBranch(ctx context.Context, workspace string, task client.Task) (string, error) {
	branch := BranchName(task)
	cmd := exec.CommandContext(ctx, "git", "switch", "-c", branch)
	cmd.Dir = workspace
	if err := cmd.Run(); err == nil {
		return branch, nil
	}
	cmd = exec.CommandContext(ctx, "git", "switch", branch)
	cmd.Dir = workspace
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return branch, nil
}
