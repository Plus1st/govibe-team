package api

import (
	"context"
	"sort"

	"github.com/google/uuid"

	"github.com/0xtonytr/gopro/internal/server/orchestrator"
	"github.com/0xtonytr/gopro/internal/shared"
)

func (a *App) buildTopology(ctx context.Context, projectID uuid.UUID) (shared.SystemTopologyResponse, error) {
	board, err := a.store.GetBoard(ctx, projectID)
	if err != nil {
		return shared.SystemTopologyResponse{}, err
	}
	deps, err := a.store.ListTaskDependencies(ctx, projectID)
	if err != nil {
		return shared.SystemTopologyResponse{}, err
	}
	logs, err := a.store.ListAgentLogs(ctx, projectID, 32)
	if err != nil {
		return shared.SystemTopologyResponse{}, err
	}

	actions := a.orchestrator.Evaluate(board, deps)
	response := shared.SystemTopologyResponse{
		ProjectID:    projectID,
		GeneratedAt:  board.GeneratedAt.Unix(),
		Orchestrator: buildOrchestratorTopology(actions),
	}

	memberByUserID := make(map[string]shared.Membership, len(board.Members))
	for _, member := range board.Members {
		memberByUserID[member.UserID] = member
	}

	presenceByUserID := make(map[string]shared.Presence, len(board.Presence))
	for _, presence := range board.Presence {
		presenceByUserID[presence.UserID] = presence
	}

	agents := map[string]*shared.AgentTopology{}
	ensureAgent := func(agentID, agentType, userID string) *shared.AgentTopology {
		if agentID == "" || agentID == shared.AgentIdentifierUnassigned {
			return nil
		}
		if node, ok := agents[agentID]; ok {
			if node.Type == "" {
				node.Type = agentType
			}
			if node.UserID == "" {
				node.UserID = userID
			}
			enrichAgent(node, memberByUserID, presenceByUserID)
			return node
		}

		node := &shared.AgentTopology{
			ID:     agentID,
			Type:   firstNonEmpty(agentType, shared.AgentTypeCustom),
			UserID: userID,
		}
		enrichAgent(node, memberByUserID, presenceByUserID)
		agents[agentID] = node
		return node
	}

	for _, task := range board.Tasks {
		if task.AssigneeAgentID == "" || task.AssigneeAgentID == shared.AgentIdentifierUnassigned {
			response.UnassignedIDs = append(response.UnassignedIDs, task.ID)
			continue
		}
		node := ensureAgent(task.AssigneeAgentID, task.AssigneeType, task.AssigneeUserID)
		if node == nil {
			continue
		}
		node.TaskIDs = append(node.TaskIDs, task.ID)
		if task.Status == shared.StatusInProgress || task.Status == shared.StatusReview {
			node.ActiveTaskIDs = append(node.ActiveTaskIDs, task.ID)
		}
		node.SubAgents = append(node.SubAgents, shared.SubAgentTopology{
			ID:              task.ID.String(),
			ParentAgentID:   node.ID,
			TaskID:          task.ID,
			StoryID:         task.StoryID,
			Title:           task.Title,
			Status:          task.Status,
			Priority:        task.Priority,
			DependencyReady: task.DependencyReady,
		})
	}

	for _, log := range logs {
		node := ensureAgent(log.AgentID, log.AgentType, "")
		if node == nil {
			continue
		}
		if len(node.RecentLogs) < 3 {
			node.RecentLogs = append(node.RecentLogs, log)
		}
	}

	response.Agents = make([]shared.AgentTopology, 0, len(agents))
	for _, node := range agents {
		sort.Slice(node.TaskIDs, func(i, j int) bool { return node.TaskIDs[i].String() < node.TaskIDs[j].String() })
		sort.Slice(node.ActiveTaskIDs, func(i, j int) bool { return node.ActiveTaskIDs[i].String() < node.ActiveTaskIDs[j].String() })
		sort.Slice(node.SubAgents, func(i, j int) bool {
			left := node.SubAgents[i]
			right := node.SubAgents[j]
			if left.Status != right.Status {
				return left.Status < right.Status
			}
			return left.Title < right.Title
		})
		response.Agents = append(response.Agents, *node)
	}
	sort.Slice(response.Agents, func(i, j int) bool { return response.Agents[i].ID < response.Agents[j].ID })
	sort.Slice(response.UnassignedIDs, func(i, j int) bool { return response.UnassignedIDs[i].String() < response.UnassignedIDs[j].String() })

	return response, nil
}

func buildOrchestratorTopology(actions []orchestrator.Action) shared.OrchestratorTopology {
	out := shared.OrchestratorTopology{
		PendingActions: make([]shared.OrchestratorAction, 0, len(actions)),
	}
	for _, action := range actions {
		item := shared.OrchestratorAction{
			Type:        action.Type,
			Description: action.Description,
		}
		if action.TaskID != "" {
			if taskID, err := uuid.Parse(action.TaskID); err == nil {
				item.TaskID = taskID
			}
		}
		out.PendingActions = append(out.PendingActions, item)
		switch action.Type {
		case "auto_ready":
			out.AutoReadyCount++
		case "overdue_alert":
			out.OverdueCount++
		default:
			out.EscalationCount++
		}
	}
	return out
}

func enrichAgent(node *shared.AgentTopology, members map[string]shared.Membership, presence map[string]shared.Presence) {
	if node == nil {
		return
	}
	if member, ok := members[node.UserID]; ok {
		node.DisplayName = member.DisplayName
		node.Role = member.Role
	}
	if live, ok := presence[node.UserID]; ok {
		node.Online = live.Connected
		if node.DisplayName == "" {
			node.DisplayName = live.DisplayName
		}
		if node.Role == "" {
			node.Role = live.Role
		}
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
