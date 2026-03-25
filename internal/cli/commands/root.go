package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	"github.com/0xtonytr/gopro/internal/cli/agent"
	"github.com/0xtonytr/gopro/internal/cli/client"
	"github.com/0xtonytr/gopro/internal/cli/config"
	"github.com/0xtonytr/gopro/internal/cli/tui"
	"github.com/0xtonytr/gopro/internal/shared"
)

type Dependencies struct {
	Config  *config.Manager
	Secrets config.SecretStore
	Service client.Service
	Runner  *agent.Runner
	Stdout  io.Writer
	Stderr  io.Writer
}

type boardEventProgram interface {
	Send(msg tea.Msg)
}

type agentRunner interface {
	Run(ctx context.Context, workspace string, agent config.AgentProfile, task client.Task, projectContext string, emit func(agent.Event)) (agent.Result, error)
}

type boardEventConnector interface {
	Connect(ctx context.Context) (<-chan client.Event, <-chan error, func() error, error)
}

var newBoardEventConnector = func(serverURL, projectID, token, userID, role string) boardEventConnector {
	return client.NewWSClient(serverURL, projectID, token, userID, role)
}

func DefaultDependencies() Dependencies {
	cfg := config.NewManager("")
	cacheDir := filepath.Join(filepath.Dir(cfg.Path()), "cache")
	queuePath := filepath.Join(filepath.Dir(cfg.Path()), "queue.json")
	secretsPath := filepath.Join(filepath.Dir(cfg.Path()), "secrets.json")
	secretStore := config.NewFallbackSecretStore(config.KeychainStore{}, config.NewFileSecretStore(secretsPath))
	profile, _ := cfg.CurrentProfile()
	var tokenProvider client.TokenProvider
	if profile.SecretService != "" && profile.SecretAccount != "" {
		tokenProvider = tokenProviderFunc(func(ctx context.Context) (string, error) {
			return secretStore.Get(profile.SecretService, profile.SecretAccount)
		})
	}
	api := client.NewAPIClient(profile.ServerURL, profile.ProjectID, profile.UserID, profile.UserName, profile.Role, tokenProvider, &http.Client{})
	return Dependencies{
		Config:  cfg,
		Secrets: secretStore,
		Service: client.NewOfflineService(api, client.NewCache(cacheDir), client.NewQueue(queuePath)),
		Runner:  agent.NewRunner(),
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
	}
}

type tokenProviderFunc func(ctx context.Context) (string, error)

func (f tokenProviderFunc) Token(ctx context.Context) (string, error) { return f(ctx) }

func NewRootCommand(deps Dependencies) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ko",
		Short: "CLI for task coordination and agent execution",
	}
	cmd.AddCommand(
		newInitCommand(deps),
		newCloneCommand(deps),
		newIngestCommand(deps),
		newTasksCommand(deps),
		newPickCommand(deps),
		newStatusCommand(deps),
		newTopologyCommand(deps),
		newDoneCommand(deps),
		newConfigCommand(deps),
		newAgentCommand(deps),
		newRunCommand(deps),
		newAutopilotCommand(deps),
		newBoardCommand(deps),
	)
	return cmd
}

func newInitCommand(deps Dependencies) *cobra.Command {
	var (
		profile   string
		serverURL string
		workspace string
		token     string
		userID    string
		userName  string
		role      string
	)
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Initialize local CLI config",
		RunE: func(cmd *cobra.Command, args []string) error {
			if profile == "" {
				profile = "default"
			}
			if workspace == "" {
				workspace = "."
			}
			secretService := "ko"
			secretAccount := profile + "@token"
			if err := deps.Config.UpsertProfile(config.Profile{
				Name:          profile,
				ServerURL:     serverURL,
				Workspace:     workspace,
				UserID:        userID,
				UserName:      userName,
				Role:          role,
				SecretService: secretService,
				SecretAccount: secretAccount,
			}, true); err != nil {
				return err
			}
			if token != "" {
				if err := deps.Secrets.Set(secretService, secretAccount, token); err != nil {
					return err
				}
			}
			_, _ = fmt.Fprintf(deps.Stdout, "initialized profile %s\n", profile)
			return nil
		},
	}
	cmd.Flags().StringVar(&profile, "profile", "default", "profile name")
	cmd.Flags().StringVar(&serverURL, "server", "http://127.0.0.1:8080", "server URL")
	cmd.Flags().StringVar(&workspace, "workspace", ".", "workspace path")
	cmd.Flags().StringVar(&userID, "user", "sam-dev", "viewer identity for API requests")
	cmd.Flags().StringVar(&userName, "name", "Sam", "display name for API requests")
	cmd.Flags().StringVar(&role, "role", shared.RoleDeveloper, "API role for requests")
	cmd.Flags().StringVar(&token, "token", "", "API token")
	return cmd
}

func newCloneCommand(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "clone <project-id>",
		Short: "Clone project metadata from the server",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			project, err := deps.Service.CloneProject(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if err := deps.Config.UpdateCurrent(func(profile *config.Profile) error {
				profile.ProjectID = project.ID
				return nil
			}); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(deps.Stdout, "project %s linked\n", project.ID)
			return nil
		},
	}
}

func newIngestCommand(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "ingest <source>",
		Short: "Queue or submit an ingest request",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := deps.Service.Ingest(cmd.Context(), args[0]); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(deps.Stdout, "ingest queued: %s\n", args[0])
			return nil
		},
	}
}

func newTasksCommand(deps Dependencies) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "tasks",
		Short: "List tasks",
		RunE: func(cmd *cobra.Command, args []string) error {
			tasks, err := deps.Service.Tasks(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				return json.NewEncoder(deps.Stdout).Encode(tasks)
			}
			for _, task := range tasks {
				_, _ = fmt.Fprintf(deps.Stdout, "%s\t%s\t%s\n", task.ID, task.Status, task.Title)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output json")
	return cmd
}

func newPickCommand(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "pick",
		Short: "Pick the next task",
		RunE: func(cmd *cobra.Command, args []string) error {
			task, err := deps.Service.Pick(cmd.Context())
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(deps.Stdout, "%s\t%s\n", task.ID, task.Title)
			return nil
		},
	}
}

func newStatusCommand(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "status [task-id]",
		Short: "Show project or task status",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			taskID := ""
			if len(args) > 0 {
				taskID = args[0]
			}
			status, err := deps.Service.Status(cmd.Context(), taskID)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(deps.Stdout, "%s\t%d/%d done\tqueued=%d\n", status.Project.Name, status.DoneTasks, status.TotalTasks, status.QueuedOps)
			return nil
		},
	}
}

func newTopologyCommand(deps Dependencies) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "topology",
		Short: "Show the project agent and orchestrator topology",
		RunE: func(cmd *cobra.Command, args []string) error {
			topology, err := deps.Service.Topology(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				return json.NewEncoder(deps.Stdout).Encode(topology)
			}
			_, _ = fmt.Fprintf(deps.Stdout, "project=%s agents=%d pending_actions=%d unassigned=%d\n", topology.ProjectID, len(topology.Agents), len(topology.Orchestrator.PendingActions), len(topology.UnassignedIDs))
			for _, agentNode := range topology.Agents {
				_, _ = fmt.Fprintf(deps.Stdout, "agent %s\t%s\tonline=%t\ttasks=%d\tactive=%d\n", agentNode.ID, agentNode.Type, agentNode.Online, len(agentNode.TaskIDs), len(agentNode.ActiveTaskIDs))
				for _, sub := range agentNode.SubAgents {
					_, _ = fmt.Fprintf(deps.Stdout, "  sub-agent %s\t%s\t%s\n", sub.TaskID, sub.Status, sub.Title)
				}
			}
			for _, action := range topology.Orchestrator.PendingActions {
				_, _ = fmt.Fprintf(deps.Stdout, "orchestrator %s\t%s\n", action.Type, action.Description)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output json")
	return cmd
}

func newDoneCommand(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "done <task-id>",
		Short: "Mark a task done",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := deps.Service.Done(cmd.Context(), args[0]); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(deps.Stdout, "done %s\n", args[0])
			return nil
		},
	}
}

func newConfigCommand(deps Dependencies) *cobra.Command {
	cmd := &cobra.Command{Use: "config", Short: "Manage local config"}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "show",
			Short: "Show current profile",
			RunE: func(cmd *cobra.Command, args []string) error {
				profile, err := deps.Config.CurrentProfile()
				if err != nil {
					return err
				}
				return json.NewEncoder(deps.Stdout).Encode(profile)
			},
		},
		&cobra.Command{
			Use:   "set <key> <value>",
			Short: "Set a current-profile field",
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				key, value := args[0], args[1]
				return deps.Config.UpdateCurrent(func(profile *config.Profile) error {
					switch key {
					case "server_url":
						profile.ServerURL = value
					case "project_id":
						profile.ProjectID = value
					case "workspace":
						profile.Workspace = value
					case "default_runner":
						profile.DefaultRunner = value
					case "user_id":
						profile.UserID = value
					case "user_name":
						profile.UserName = value
					case "role":
						profile.Role = value
					default:
						return fmt.Errorf("unsupported key %q", key)
					}
					return nil
				})
			},
		},
		&cobra.Command{
			Use:   "token",
			Short: "Write a token into secret storage",
			RunE: func(cmd *cobra.Command, args []string) error {
				token := strings.TrimSpace(os.Getenv("KO_TOKEN"))
				if token == "" {
					return errors.New("KO_TOKEN is required")
				}
				profile, err := deps.Config.CurrentProfile()
				if err != nil {
					return err
				}
				return deps.Secrets.Set(profile.SecretService, profile.SecretAccount, token)
			},
		},
	)
	return cmd
}

func newAgentCommand(deps Dependencies) *cobra.Command {
	cmd := &cobra.Command{Use: "agent", Short: "Manage agents"}
	var agentType, command, template string
	add := &cobra.Command{
		Use:   "add <name>",
		Short: "Add an agent to the current local profile",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			agentCfg := config.AgentProfile{
				Name:     args[0],
				Type:     agentType,
				Command:  command,
				Template: template,
			}
			if err := deps.Config.UpdateCurrent(func(profile *config.Profile) error {
				profile.Agents = append(profile.Agents, agentCfg)
				return nil
			}); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(deps.Stdout, "agent %s added to local profile\n", agentCfg.Name)
			return nil
		},
	}
	add.Flags().StringVar(&agentType, "type", "custom", "agent type")
	add.Flags().StringVar(&command, "command", "", "command template")
	add.Flags().StringVar(&template, "template", "", "prompt template")
	_ = add.MarkFlagRequired("command")
	cmd.AddCommand(add)
	return cmd
}

func newRunCommand(deps Dependencies) *cobra.Command {
	var agentName string
	cmd := &cobra.Command{
		Use:   "run <task-id>",
		Short: "Run a configured agent against a task",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			profile, err := deps.Config.CurrentProfile()
			if err != nil {
				return err
			}
			taskID := args[0]
			tasks, err := deps.Service.Tasks(cmd.Context())
			if err != nil {
				return err
			}
			var task client.Task
			found := false
			for _, candidate := range tasks {
				if candidate.ID == taskID {
					task = candidate
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("task %s not found", taskID)
			}
			agentCfg, err := selectAgent(profile, agentName)
			if err != nil {
				return err
			}
			result, err := deps.Runner.Run(cmd.Context(), profile.Workspace, agentCfg, task, profile.ProjectID, func(event agent.Event) {
				_, _ = fmt.Fprintf(deps.Stdout, "%s: %s\n", event.Kind, event.Message)
			})
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(deps.Stdout, "exit=%d success=%t\n", result.ExitCode, result.Succeeded)
			return nil
		},
	}
	cmd.Flags().StringVar(&agentName, "agent", "", "agent name")
	return cmd
}

func newAutopilotCommand(deps Dependencies) *cobra.Command {
	var (
		agentName string
		maxTasks  int
	)
	cmd := &cobra.Command{
		Use:   "autopilot",
		Short: "Continuously pick, run, and complete ready tasks",
		RunE: func(cmd *cobra.Command, args []string) error {
			profile, err := deps.Config.CurrentProfile()
			if err != nil {
				return err
			}
			agentCfg, err := selectAgent(profile, agentName)
			if err != nil {
				return err
			}
			if deps.Runner == nil {
				return errors.New("runner is not configured")
			}
			return runAutopilot(cmd.Context(), deps, deps.Runner, profile, agentCfg, maxTasks)
		},
	}
	cmd.Flags().StringVar(&agentName, "agent", "", "agent name")
	cmd.Flags().IntVar(&maxTasks, "max-tasks", 0, "stop after processing this many tasks")
	return cmd
}

func runAutopilot(ctx context.Context, deps Dependencies, runner agentRunner, profile config.Profile, agentCfg config.AgentProfile, maxTasks int) error {
	processed := 0
	for {
		if maxTasks > 0 && processed >= maxTasks {
			_, _ = fmt.Fprintf(deps.Stdout, "autopilot limit reached: %d task(s)\n", processed)
			return nil
		}

		task, err := deps.Service.Pick(ctx)
		if err != nil {
			if isNoReadyTasksError(err) {
				_, _ = fmt.Fprintf(deps.Stdout, "autopilot complete: %d task(s) processed\n", processed)
				return nil
			}
			return err
		}

		_, _ = fmt.Fprintf(deps.Stdout, "autopilot picked %s\t%s\n", task.ID, task.Title)
		result, err := runner.Run(ctx, profile.Workspace, agentCfg, task, profile.ProjectID, func(event agent.Event) {
			_, _ = fmt.Fprintf(deps.Stdout, "%s: %s\n", event.Kind, event.Message)
		})
		if err != nil {
			return fmt.Errorf("autopilot run %s: %w", task.ID, err)
		}
		if !result.Succeeded {
			return fmt.Errorf("autopilot task %s failed with exit code %d", task.ID, result.ExitCode)
		}
		if err := deps.Service.Done(ctx, task.ID); err != nil {
			return fmt.Errorf("autopilot complete %s: %w", task.ID, err)
		}
		processed++
		_, _ = fmt.Fprintf(deps.Stdout, "autopilot done %s\n", task.ID)
	}
}

func isNoReadyTasksError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no ready tasks") ||
		strings.Contains(msg, "no actionable tasks") ||
		strings.Contains(msg, "no tasks available")
}

func newBoardCommand(deps Dependencies) *cobra.Command {
	return &cobra.Command{
		Use:   "board",
		Short: "Launch the Kanban TUI",
		RunE: func(cmd *cobra.Command, args []string) error {
			profile, err := deps.Config.CurrentProfile()
			if err != nil {
				return err
			}
			tasks, err := deps.Service.Tasks(cmd.Context())
			if err != nil {
				return err
			}
			program := tea.NewProgram(tui.NewModel(tasks))
			ctx, cancel := context.WithCancel(cmd.Context())
			defer cancel()

			go streamBoardEvents(ctx, deps, profile, program)

			_, err = program.Run()
			return err
		},
	}
}

func streamBoardEvents(ctx context.Context, deps Dependencies, profile config.Profile, program boardEventProgram) {
	token := ""
	if deps.Secrets != nil && profile.SecretService != "" && profile.SecretAccount != "" {
		if resolved, err := deps.Secrets.Get(profile.SecretService, profile.SecretAccount); err == nil {
			token = resolved
		}
	}

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		wsClient := newBoardEventConnector(profile.ServerURL, profile.ProjectID, token, profile.UserID, profile.Role)
		events, errs, closeFn, err := wsClient.Connect(ctx)
		if err != nil {
			program.Send(tui.ConnectionLostMsg{})
			if !sleepContext(ctx, 2*time.Second) {
				return
			}
			continue
		}

		program.Send(tui.ReconnectedMsg{})
		if tasks, err := deps.Service.Tasks(ctx); err == nil {
			program.Send(tui.TasksLoadedMsg(tasks))
		}

		active := true
		for active {
			select {
			case <-ctx.Done():
				_ = closeFn()
				return
			case event, ok := <-events:
				if !ok {
					active = false
					break
				}
				program.Send(tui.EventMsg(event))
			case _, ok := <-errs:
				if !ok {
					active = false
					break
				}
				program.Send(tui.ConnectionLostMsg{})
				active = false
			}
		}

		_ = closeFn()
		if !sleepContext(ctx, 2*time.Second) {
			return
		}
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func selectAgent(profile config.Profile, name string) (config.AgentProfile, error) {
	if len(profile.Agents) == 0 {
		return config.AgentProfile{}, errors.New("no agents configured")
	}
	if name == "" {
		if profile.DefaultRunner != "" {
			name = profile.DefaultRunner
		} else {
			return profile.Agents[0], nil
		}
	}
	for _, agentCfg := range profile.Agents {
		if agentCfg.Name == name {
			return agentCfg, nil
		}
	}
	return config.AgentProfile{}, fmt.Errorf("agent %s not found", name)
}
