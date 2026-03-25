package main

import (
	"context"
	"os"

	"github.com/0xtonytr/gopro/internal/cli/commands"
)

func main() {
	ctx := context.Background()
	cmd := commands.NewRootCommand(commands.DefaultDependencies())
	if err := cmd.ExecuteContext(ctx); err != nil {
		os.Exit(1)
	}
}
