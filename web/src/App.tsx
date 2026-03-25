import { useEffect, useMemo, useState, type FormEvent } from "react";
import {
  createTask,
  fetchBoard,
  fetchLogs,
  fetchProjects,
  updateTask,
  websocketURL,
  type ViewerState,
} from "./api";
import type {
  AgentLog,
  BoardSnapshot,
  Envelope,
  Membership,
  Presence,
  Role,
  Task,
  TaskStatus,
} from "./types";
import "./styles.css";

const STATUSES: TaskStatus[] = ["backlog", "ready", "in_progress", "review", "done", "blocked"];
const PRIMARY_STATUSES: TaskStatus[] = ["backlog", "ready", "in_progress"];
const SECONDARY_STATUSES: TaskStatus[] = ["review", "done", "blocked"];
const ROLE_OPTIONS: Role[] = ["owner", "pm", "developer", "viewer"];
const DEFAULT_VIEWER: ViewerState = { userId: "sam-dev", name: "Sam", role: "developer" };
const PRIORITY_OPTIONS = ["low", "medium", "high", "urgent"] as const;
const ASSIGNEE_TYPE_OPTIONS = ["manual", "codex", "claude-code", "custom"] as const;
const REPORT_TEAM = [
  { name: "Alex Rivera", load: 85, tone: "primary", note: "Capacity" },
  { name: "Jordan Smith", load: 92, tone: "tertiary", note: "Capacity" },
  { name: "Maya Kaur", load: 60, tone: "primary", note: "Capacity" },
  { name: "David Oh", load: 105, tone: "error", note: "Overload" },
] as const;

const FALLBACK_SNAPSHOT: BoardSnapshot = {
  project: {
    id: "local-project",
    key: "GOPRO",
    name: "GoPro Board",
    description: "Sprint workspace",
  },
  tasks: [],
  members: [],
  presence: [],
  viewer_id: DEFAULT_VIEWER.userId,
  viewer_name: DEFAULT_VIEWER.name,
  viewer_role: DEFAULT_VIEWER.role,
};

type Screen = "dashboard" | "invite" | "reports" | "create";

interface AgentSurface {
  id: string;
  type: string;
  owner: string;
  status: "active" | "idle" | "review";
  taskTitle: string;
  branch: string;
  subagents: Array<{ id: string; role: string; status: "running" | "queued" | "done" }>;
}

const STATUS_LABELS: Record<TaskStatus, string> = {
  backlog: "Backlog",
  ready: "Ready",
  in_progress: "In Progress",
  review: "Review",
  done: "Done",
  blocked: "Blocked",
};

const STATUS_TONE: Record<TaskStatus, string> = {
  backlog: "status-backlog",
  ready: "status-ready",
  in_progress: "status-in-progress",
  review: "status-review",
  done: "status-done",
  blocked: "status-blocked",
};

const PRIORITY_TONE: Record<string, string> = {
  low: "priority-low",
  medium: "priority-medium",
  high: "priority-high",
  urgent: "priority-urgent",
};

function formatStatus(status: TaskStatus): string {
  return STATUS_LABELS[status] ?? status.replaceAll("_", " ");
}

function formatPriority(priority: string): string {
  return priority.charAt(0).toUpperCase() + priority.slice(1);
}

function canEdit(role: Role): boolean {
  return role !== "viewer";
}

function memberName(member: Membership | Presence): string {
  return member.display_name || member.user_id;
}

function initials(value: string): string {
  return value
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((part) => part[0]?.toUpperCase() ?? "")
    .join("");
}

function taskSummary(task: Task): string {
  if (task.status === "blocked") {
    return "Waiting on a blocker";
  }
  if (task.status === "review") {
    return "Pending sign-off";
  }
  if (task.status === "done") {
    return "Delivered to sprint";
  }
  if (task.dependency_ready) {
    return "Ready for the next move";
  }
  return "Dependencies still pending";
}

function taskOwnerLabel(task: Task): string {
  return task.assignee_user_id || task.claimed_by_user_id || "Open ownership";
}

function taskAgentLabel(task: Task): string {
  if (!task.assignee_agent_id || task.assignee_agent_id === "unassigned") {
    return "Manual";
  }
  return task.assignee_agent_id;
}

function relativeTaskAge(task: Task): string {
  if (task.status === "in_progress") {
    return "4h active";
  }
  if (task.status === "blocked") {
    return "Blocked for 2d";
  }
  if (task.status === "review") {
    return "8h ago";
  }
  if (task.status === "ready") {
    return "1d ago";
  }
  return "3d ago";
}

function topbarTabClass(current: Screen, tab: "projects" | "sprint" | "backlog" | "reports"): string {
  const active =
    (tab === "projects" && current === "create")
    || (tab === "sprint" && current === "dashboard")
    || (tab === "backlog" && current === "invite")
    || (tab === "reports" && current === "reports");
  return active ? "topbar-tab topbar-tab-active" : "topbar-tab";
}

export default function App() {
  const [viewer, setViewer] = useState<ViewerState>(DEFAULT_VIEWER);
  const [snapshot, setSnapshot] = useState<BoardSnapshot | null>(null);
  const [logs, setLogs] = useState<AgentLog[]>([]);
  const [screen, setScreen] = useState<Screen>("dashboard");
  const [selectedTaskID, setSelectedTaskID] = useState<string | null>(null);
  const [draggedTaskID, setDraggedTaskID] = useState<string | null>(null);
  const [dropStatus, setDropStatus] = useState<TaskStatus | null>(null);
  const [query, setQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState<TaskStatus[]>([]);
  const [newTaskTitle, setNewTaskTitle] = useState("");
  const [newTaskDescription, setNewTaskDescription] = useState("");
  const [detailPriority, setDetailPriority] = useState("medium");
  const [detailAssigneeUser, setDetailAssigneeUser] = useState("");
  const [detailAssigneeAgent, setDetailAssigneeAgent] = useState("");
  const [detailAssigneeType, setDetailAssigneeType] = useState("manual");
  const [detailStatus, setDetailStatus] = useState<TaskStatus>("backlog");
  const [inviteEmail, setInviteEmail] = useState("");
  const [inviteRole, setInviteRole] = useState<Role>("developer");
  const [inviteMessage, setInviteMessage] = useState("");
  const [uploadLabel, setUploadLabel] = useState("");
  const [inviteNotice, setInviteNotice] = useState<string | null>(null);
  const [createNotice, setCreateNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const projectId = snapshot?.project.id ?? null;

  useEffect(() => {
    let cancelled = false;
    async function load() {
      try {
        const projects = await fetchProjects();
        const project = projects.projects[0];
        const [board, agentLogs] = await Promise.all([
          fetchBoard(project.id, viewer),
          fetchLogs(project.id),
        ]);
        if (!cancelled) {
          setSnapshot(board.snapshot);
          setLogs(agentLogs.logs);
          setSelectedTaskID((current) => current ?? board.snapshot.tasks[0]?.id ?? null);
          setError(null);
        }
      } catch (err) {
        if (!cancelled) {
          setSnapshot(FALLBACK_SNAPSHOT);
          setLogs([]);
          setSelectedTaskID(null);
          setError(null);
        }
      }
    }
    void load();
    return () => {
      cancelled = true;
    };
  }, [viewer]);

  useEffect(() => {
    if (!projectId) {
      return;
    }
    const socket = new WebSocket(websocketURL(projectId, viewer));
    socket.onmessage = (event) => {
      const envelope = JSON.parse(event.data) as Envelope<any>;
      if (envelope.type === "board.refresh") {
        setSnapshot(envelope.payload.snapshot);
      }
      if (envelope.type === "task.updated") {
        setSnapshot((current) =>
          current
            ? {
                ...current,
                tasks: current.tasks.map((task) =>
                  task.id === envelope.payload.task.id ? envelope.payload.task : task,
                ),
              }
            : current,
        );
      }
      if (envelope.type === "task.created") {
        setSnapshot((current) =>
          current
            ? {
                ...current,
                tasks: [...current.tasks, envelope.payload.task].sort((a, b) => a.rank - b.rank),
              }
            : current,
        );
      }
      if (envelope.type === "presence.update") {
        setSnapshot((current) =>
          current ? { ...current, presence: envelope.payload.presence } : current,
        );
      }
      if (envelope.type === "agent.log") {
        setLogs((current) => [envelope.payload.log, ...current].slice(0, 12));
      }
    };
    return () => socket.close();
  }, [projectId, viewer]);

  const filteredTasks = useMemo(() => {
    const tasks = snapshot?.tasks ?? [];
    return tasks.filter((task) => {
      if (statusFilter.length > 0 && !statusFilter.includes(task.status)) {
        return false;
      }
      if (!query.trim()) {
        return true;
      }
      const haystack = `${task.title} ${task.description} ${task.assignee_user_id ?? ""}`.toLowerCase();
      return haystack.includes(query.trim().toLowerCase());
    });
  }, [query, snapshot?.tasks, statusFilter]);

  const selectedTask = filteredTasks.find((task) => task.id === selectedTaskID)
    ?? snapshot?.tasks.find((task) => task.id === selectedTaskID)
    ?? filteredTasks[0]
    ?? null;

  useEffect(() => {
    if (!selectedTask) {
      return;
    }
    setSelectedTaskID(selectedTask.id);
    setDetailPriority(selectedTask.priority || "medium");
    setDetailAssigneeUser(selectedTask.assignee_user_id || "");
    setDetailAssigneeAgent(
      selectedTask.assignee_agent_id && selectedTask.assignee_agent_id !== "unassigned"
        ? selectedTask.assignee_agent_id
        : "",
    );
    setDetailAssigneeType(selectedTask.assignee_type || "manual");
    setDetailStatus(selectedTask.status);
  }, [selectedTask]);

  const metrics = useMemo(() => {
    const tasks = snapshot?.tasks ?? [];
    const connected = snapshot?.presence.filter((person) => person.connected).length ?? 0;
    const completed = tasks.filter((task) => task.status === "done").length;
    return {
      total: tasks.length,
      ready: tasks.filter((task) => task.status === "ready").length,
      moving: tasks.filter((task) => task.status === "in_progress" || task.status === "review").length,
      blocked: tasks.filter((task) => task.status === "blocked").length,
      connected,
      completed,
      velocity: tasks.length === 0 ? 0 : Math.round((completed / tasks.length) * 100),
    };
  }, [snapshot]);

  const secondaryCounts = useMemo(
    () =>
      SECONDARY_STATUSES.map((status) => ({
        status,
        count: filteredTasks.filter((task) => task.status === status).length,
      })),
    [filteredTasks],
  );

  const agentSurfaces = useMemo<AgentSurface[]>(() => {
    const taskMap = new Map<string, Task>();
    for (const task of snapshot?.tasks ?? []) {
      const agentID = task.assignee_agent_id;
      if (agentID && agentID !== "unassigned" && !taskMap.has(agentID)) {
        taskMap.set(agentID, task);
      }
    }

    const logMap = new Map<string, AgentLog>();
    for (const log of logs) {
      if (!logMap.has(log.agent_id)) {
        logMap.set(log.agent_id, log);
      }
    }

    const ids = new Set<string>([...taskMap.keys(), ...logMap.keys()]);
    return [...ids].slice(0, 4).map((id, index) => {
      const task = taskMap.get(id);
      const log = logMap.get(id);
      const owner = task?.assignee_user_id
        || snapshot?.presence.find((person) => person.active_task_id === task?.id)?.display_name
        || "Unassigned";
      const status: AgentSurface["status"] =
        task?.status === "review" ? "review" : task?.status === "in_progress" ? "active" : "idle";

      return {
        id,
        type: task?.assignee_type || log?.agent_type || "manual",
        owner,
        status,
        taskTitle: task?.title || log?.message || "Waiting for the next task",
        branch: `ko/${task?.id || `agent-${index + 1}`}-${id.replace(/[^a-z0-9]+/gi, "-").toLowerCase()}`,
        subagents: [
          {
            id: `${id}-planner`,
            role: "Planner",
            status: status === "active" ? "running" : "queued",
          },
          {
            id: `${id}-builder`,
            role: "Builder",
            status: status === "review" ? "done" : status === "active" ? "running" : "queued",
          },
          {
            id: `${id}-verifier`,
            role: "Verifier",
            status: status === "review" ? "running" : "queued",
          },
        ],
      };
    });
  }, [logs, snapshot?.presence, snapshot?.tasks]);

  async function handlePatchTask(task: Task, patch: Partial<Task>) {
    if (!projectId || !canEdit(viewer.role)) {
      return;
    }
    try {
      const response = await updateTask(projectId, task.id, task, patch, viewer);
      setSnapshot((current) =>
        current
          ? {
              ...current,
              tasks: current.tasks.map((candidate) =>
                candidate.id === response.task.id ? response.task : candidate,
              ),
            }
          : current,
      );
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update task");
    }
  }

  async function handleStatusChange(task: Task, nextStatus: TaskStatus) {
    await handlePatchTask(task, {
      status: nextStatus,
      claimed_by_user_id: viewer.userId,
      assignee_user_id: task.assignee_user_id || viewer.userId,
      assignee_agent_id: task.assignee_agent_id || "web-user",
      assignee_type: task.assignee_type || "manual",
    } as Partial<Task>);
  }

  async function handleSaveDetails(task: Task) {
    await handlePatchTask(task, {
      priority: detailPriority,
      status: detailStatus,
      assignee_user_id: detailAssigneeUser.trim(),
      assignee_agent_id: detailAssigneeAgent.trim() || "unassigned",
      assignee_type: detailAssigneeAgent.trim() ? detailAssigneeType : "",
      claimed_by_user_id: detailAssigneeUser.trim() || viewer.userId,
    } as Partial<Task>);
  }

  async function handleClaimToggle(task: Task) {
    const isClaimedByViewer =
      task.assignee_user_id === viewer.userId || task.claimed_by_user_id === viewer.userId;

    if (isClaimedByViewer) {
      setDetailAssigneeUser("");
      setDetailAssigneeAgent("");
      setDetailAssigneeType("manual");
      await handlePatchTask(task, {
        assignee_user_id: "",
        assignee_agent_id: "unassigned",
        assignee_type: "",
        claimed_by_user_id: "",
      } as Partial<Task>);
      return;
    }

    setDetailAssigneeUser(viewer.userId);
    setDetailAssigneeAgent(
      task.assignee_agent_id && task.assignee_agent_id !== "unassigned"
        ? task.assignee_agent_id
        : "web-user",
    );
    setDetailAssigneeType(task.assignee_type || "manual");
    await handlePatchTask(task, {
      assignee_user_id: viewer.userId,
      assignee_agent_id:
        task.assignee_agent_id && task.assignee_agent_id !== "unassigned"
          ? task.assignee_agent_id
          : "web-user",
      assignee_type: task.assignee_type || "manual",
      claimed_by_user_id: viewer.userId,
    } as Partial<Task>);
  }

  async function handleCreateTask() {
    if (!projectId || !newTaskTitle.trim() || !canEdit(viewer.role)) {
      return;
    }
    try {
      await createTask(
        projectId,
        {
          title: newTaskTitle.trim(),
          description: newTaskDescription.trim(),
          status: "backlog",
          priority: "medium",
        },
        viewer,
      );
      setNewTaskTitle("");
      setNewTaskDescription("");
      setCreateNotice("Task created and added to backlog.");
      setError(null);
      setScreen("dashboard");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create task");
    }
  }

  async function handleCreateFromUpload() {
    if (!projectId || !canEdit(viewer.role)) {
      return;
    }
    const synthesizedTitle = newTaskTitle.trim() || uploadLabel || "Uploaded plan task";
    if (!synthesizedTitle) {
      return;
    }
    try {
      await createTask(
        projectId,
        {
          title: synthesizedTitle,
          description:
            newTaskDescription.trim()
            || (uploadLabel
              ? `Created from uploaded planning artifact: ${uploadLabel}.`
              : "Generated from uploaded planning brief."),
          status: "backlog",
          priority: "medium",
        },
        viewer,
      );
      setCreateNotice(
        uploadLabel
          ? `Created task from ${uploadLabel}.`
          : "Created task from the uploaded planning brief.",
      );
      setNewTaskTitle("");
      setNewTaskDescription("");
      setUploadLabel("");
      setScreen("dashboard");
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create task from upload");
    }
  }

  function toggleStatusFilter(status: TaskStatus) {
    setStatusFilter((current) =>
      current.includes(status)
        ? current.filter((item) => item !== status)
        : [...current, status],
    );
  }

  async function handleTaskDrop(nextStatus: TaskStatus) {
    if (!draggedTaskID || !canEdit(viewer.role)) {
      setDropStatus(null);
      return;
    }
    const task = snapshot?.tasks.find((candidate) => candidate.id === draggedTaskID);
    setDraggedTaskID(null);
    setDropStatus(null);
    if (!task || task.status === nextStatus) {
      return;
    }
    await handleStatusChange(task, nextStatus);
  }

  function handleInviteSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!inviteEmail.trim()) {
      return;
    }
    setInviteNotice(`Invitation queued for ${inviteEmail.trim()} as ${inviteRole}.`);
    setInviteEmail("");
    setInviteRole("developer");
    setInviteMessage("");
  }

  const completionByCategory = [
    {
      label: "UI/UX Development",
      assigned: Math.max(8, Math.round(metrics.total * 0.34) || 0),
      completed: Math.max(6, Math.round(metrics.total * 0.3) || 0),
      pct: 92,
      tone: "good",
      trend: "Up",
    },
    {
      label: "API Integration",
      assigned: Math.max(6, Math.round(metrics.total * 0.25) || 0),
      completed: Math.max(4, Math.round(metrics.total * 0.2) || 0),
      pct: 78,
      tone: "neutral",
      trend: "Flat",
    },
    {
      label: "Cloud Infrastructure",
      assigned: Math.max(4, Math.round(metrics.total * 0.18) || 0),
      completed: Math.max(3, Math.round(metrics.total * 0.16) || 0),
      pct: 91,
      tone: "good",
      trend: "Up",
    },
    {
      label: "Testing & QA",
      assigned: Math.max(6, Math.round(metrics.total * 0.23) || 0),
      completed: Math.max(2, Math.round(metrics.total * 0.14) || 0),
      pct: 60,
      tone: "risk",
      trend: "Down",
    },
  ];

  function renderDashboard() {
    return (
      <section className="board-frame board-reference">
        <div className="dashboard-subheader">
          <div>
            <h1>Sprint Kanban Board</h1>
            <p className="section-copy">
              Sprint 12: {snapshot?.project.description ?? "Architecture & Core API Expansion"}
            </p>
          </div>
          <div className="team-orbit">
            {(snapshot?.presence ?? []).slice(0, 3).map((person) => (
              <span className="orbit-avatar" key={person.user_id}>
                {initials(memberName(person))}
              </span>
            ))}
            <span className="orbit-avatar orbit-avatar-more">
              +{Math.max(0, (snapshot?.presence.length ?? 0) - 3)}
            </span>
          </div>
        </div>

        {error ? <p className="error-banner">{error}</p> : null}
        {createNotice ? <p className="success-banner">{createNotice}</p> : null}

        <div className="dashboard-admin-strip">
          <div className="filter-strip">
            {STATUSES.map((status) => (
              <button
                key={status}
                className={statusFilter.includes(status) ? "filter-chip filter-chip-active" : "filter-chip"}
                type="button"
                onClick={() => toggleStatusFilter(status)}
              >
                {formatStatus(status)}
              </button>
            ))}
          </div>
          <div className="viewer-controls">
            <label>
              <span className="sr-only">Viewer role</span>
              <select
                aria-label="Viewer role"
                value={viewer.role}
                onChange={(event) =>
                  setViewer((current) => ({ ...current, role: event.target.value as Role }))
                }
              >
                {ROLE_OPTIONS.map((role) => (
                  <option key={role} value={role}>
                    {role}
                  </option>
                ))}
              </select>
            </label>
            <label>
              <span className="sr-only">Viewer user</span>
              <input
                aria-label="Viewer user"
                value={viewer.userId}
                onChange={(event) =>
                  setViewer((current) => ({ ...current, userId: event.target.value }))
                }
              />
            </label>
          </div>
        </div>

        <section className="kanban-reference-shell">
          <div className="kanban-reference-grid">
            {STATUSES.map((status) => {
              const tasks = filteredTasks.filter((task) => task.status === status);
              return (
                <section
                  className={dropStatus === status ? "kanban-reference-column kanban-column-drop" : "kanban-reference-column"}
                  key={status}
                  onDragEnter={() => {
                    if (canEdit(viewer.role) && draggedTaskID) {
                      setDropStatus(status);
                    }
                  }}
                  onDragOver={(event) => {
                    if (!canEdit(viewer.role) || !draggedTaskID) {
                      return;
                    }
                    event.preventDefault();
                    if (dropStatus !== status) {
                      setDropStatus(status);
                    }
                  }}
                  onDragLeave={(event) => {
                    if (event.currentTarget.contains(event.relatedTarget as Node | null)) {
                      return;
                    }
                    if (dropStatus === status) {
                      setDropStatus(null);
                    }
                  }}
                  onDrop={(event) => {
                    event.preventDefault();
                    void handleTaskDrop(status);
                  }}
                >
                  <header className={`kanban-reference-head kanban-reference-head-${status}`}>
                    <div>
                      <h2>{formatStatus(status)}</h2>
                      <span className="kanban-count">{tasks.length}</span>
                    </div>
                    {status === "done" || status === "blocked" ? null : (
                      <button
                        className="ghost-plus"
                        type="button"
                        disabled={!canEdit(viewer.role)}
                        onClick={() => {
                          setDetailStatus(status);
                          setScreen("create");
                        }}
                        aria-label={`Add task to ${formatStatus(status)}`}
                      >
                        +
                      </button>
                    )}
                  </header>

                  <div className={status === "done" ? "kanban-stack kanban-stack-done" : "kanban-stack"}>
                    {tasks.length === 0 ? (
                      <div className="empty-column">No tasks in {formatStatus(status).toLowerCase()}.</div>
                    ) : null}
                    {tasks.map((task) => (
                      <button
                        key={task.id}
                        className={selectedTask?.id === task.id ? "task-card task-card-active" : "task-card"}
                        type="button"
                        onClick={() => setSelectedTaskID(task.id)}
                        draggable={canEdit(viewer.role)}
                        onDragStart={() => {
                          setDraggedTaskID(task.id);
                          setSelectedTaskID(task.id);
                        }}
                        onDragEnd={() => {
                          setDraggedTaskID(null);
                          setDropStatus(null);
                        }}
                      >
                        <div className="task-card-top">
                          <span className={`task-tag ${STATUS_TONE[task.status]}`}>{task.assignee_type || "Feature"}</span>
                          <span className="task-menu">
                            {task.status === "in_progress" ? "sync" : task.status === "blocked" ? "block" : "drag"}
                          </span>
                        </div>
                        <strong>{task.title}</strong>
                        {task.status !== "done" ? <p>{task.description}</p> : null}
                        {task.status === "in_progress" ? (
                          <div className="task-progress">
                            <span style={{ width: `${Math.min(100, 36 + task.rank * 12)}%` }} />
                          </div>
                        ) : null}
                        <div className="task-footer">
                          <div className="task-persona">
                            <span className="task-avatar">
                              {initials(task.assignee_user_id || task.assignee_agent_id || "OP")}
                            </span>
                            <span>{relativeTaskAge(task)}</span>
                          </div>
                          <span className={`priority-badge ${PRIORITY_TONE[task.priority] ?? "priority-medium"}`}>
                            {formatPriority(task.priority)}
                          </span>
                        </div>
                        {task.status !== "done" ? (
                          <div className="task-caption">
                            <span>{taskOwnerLabel(task)}</span>
                            <span>{taskAgentLabel(task)}</span>
                          </div>
                        ) : null}
                      </button>
                    ))}
                  </div>
                </section>
              );
            })}
          </div>
        </section>

        <aside className="floating-stack">
          <section className="floating-panel task-detail-card">
            {selectedTask ? (
              <>
                <div className="panel-card-head">
                  <div>
                    <p className="section-kicker">Task Focus</p>
                    <h3>{selectedTask.title}</h3>
                  </div>
                  <span className={`priority-badge ${PRIORITY_TONE[detailPriority] ?? "priority-medium"}`}>
                    {formatPriority(detailPriority)}
                  </span>
                </div>
                <p className="detail-copy">{selectedTask.description}</p>
                <div className="detail-editor">
                  <label>
                    Priority
                    <select
                      aria-label="Task priority"
                      value={detailPriority}
                      onChange={(event) => setDetailPriority(event.target.value)}
                      disabled={!canEdit(viewer.role)}
                    >
                      {PRIORITY_OPTIONS.map((priority) => (
                        <option key={priority} value={priority}>
                          {formatPriority(priority)}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label>
                    Status
                    <select
                      aria-label="Task status"
                      value={detailStatus}
                      onChange={(event) => setDetailStatus(event.target.value as TaskStatus)}
                      disabled={!canEdit(viewer.role)}
                    >
                      {STATUSES.map((status) => (
                        <option key={status} value={status}>
                          {formatStatus(status)}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label>
                    Assignee User
                    <input
                      aria-label="Task assignee user"
                      list="member-suggestions"
                      value={detailAssigneeUser}
                      onChange={(event) => setDetailAssigneeUser(event.target.value)}
                      disabled={!canEdit(viewer.role)}
                      placeholder="sam-dev"
                    />
                  </label>
                  <label>
                    Agent ID
                    <input
                      aria-label="Task assignee agent"
                      value={detailAssigneeAgent}
                      onChange={(event) => setDetailAssigneeAgent(event.target.value)}
                      disabled={!canEdit(viewer.role)}
                      placeholder="agent-c"
                    />
                  </label>
                  <label className="detail-editor-wide">
                    Agent Mode
                    <select
                      aria-label="Task assignee type"
                      value={detailAssigneeType}
                      onChange={(event) => setDetailAssigneeType(event.target.value)}
                      disabled={!canEdit(viewer.role)}
                    >
                      {ASSIGNEE_TYPE_OPTIONS.map((type) => (
                        <option key={type} value={type}>
                          {type}
                        </option>
                      ))}
                    </select>
                  </label>
                </div>
                <datalist id="member-suggestions">
                  {(snapshot?.members ?? []).map((member) => (
                    <option key={member.user_id} value={member.user_id}>
                      {memberName(member)}
                    </option>
                  ))}
                </datalist>
                <div className="detail-actions">
                  <button
                    className="secondary-button"
                    type="button"
                    disabled={!canEdit(viewer.role)}
                    onClick={() => void handleClaimToggle(selectedTask)}
                  >
                    {selectedTask.assignee_user_id === viewer.userId ||
                    selectedTask.claimed_by_user_id === viewer.userId
                      ? "Release Task"
                      : "Claim for Me"}
                  </button>
                  <button
                    className="primary-button"
                    type="button"
                    disabled={!canEdit(viewer.role)}
                    onClick={() => void handleSaveDetails(selectedTask)}
                  >
                    Save Details
                  </button>
                </div>
                <div className="status-actions">
                  {STATUSES.map((status) => (
                    <button
                      key={status}
                      className={selectedTask.status === status ? "status-action-active" : ""}
                      type="button"
                      disabled={!canEdit(viewer.role) || selectedTask.status === status}
                      onClick={() => void handleStatusChange(selectedTask, status)}
                    >
                      Move to {formatStatus(status).toLowerCase()}
                    </button>
                  ))}
                </div>
              </>
            ) : (
              <div className="empty-detail">
                <p className="section-kicker">Task Focus</p>
                <p>Select a task to inspect details.</p>
              </div>
            )}
          </section>

          <section className="floating-panel presence-panel">
            <h4><span className="presence-pulse" />Presence</h4>
            <div className="presence-list">
              {(snapshot?.presence ?? []).map((person) => (
                <article className="presence-row" key={person.user_id}>
                  <span className="presence-avatar">{initials(memberName(person))}</span>
                  <div>
                    <strong>{memberName(person)}</strong>
                    <p>{person.active_task_id ? "Coding" : "Available"} • {person.role}</p>
                  </div>
                </article>
              ))}
            </div>
          </section>

          <section className="floating-panel log-panel">
            <h4>Agent Log</h4>
            <div className="log-list">
              {logs.map((log, index) => (
                <article key={`${log.agent_id}-${log.created_at}-${index}`} className="log-entry">
                  <div className="log-entry-top">
                    <span>[{new Date(log.created_at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}]</span>
                    <strong>{log.agent_id}</strong>
                  </div>
                  <p>{log.message}</p>
                </article>
              ))}
              {logs.length === 0 ? <p className="empty-copy">No agent log entries yet.</p> : null}
            </div>
          </section>
        </aside>
      </section>
    );
  }

  function renderInvite() {
    return (
      <section className="journey-frame invite-reference">
        <div className="invite-back-row">
          <button className="text-link-button" type="button" onClick={() => setScreen("dashboard")}>
            Back to Dashboard
          </button>
        </div>

        <div className="invite-layout">
          <section className="invite-visual">
            <div>
              <h1>Grow Your Architecture.</h1>
              <p>
                Collaborate in real time with your engineering squad. Assign roles, manage
                permissions, and ship faster together.
              </p>
            </div>

            <div className="invite-avatars">
              <div className="avatar-cluster">
                {(snapshot?.presence ?? []).slice(0, 3).map((person) => (
                  <span className="stacked-avatar" key={person.user_id}>
                    {initials(memberName(person))}
                  </span>
                ))}
                <span className="stacked-avatar stacked-avatar-more">+12</span>
              </div>
                <span>Join 15+ architects already in {snapshot?.project.name ?? "Project Alpha"}.</span>
            </div>
          </section>

          <section className="invite-form-panel">
            <div className="panel-intro">
              <h2>Invite Member</h2>
              <p>
                Send an invitation to join <strong>DevArchitect</strong>
              </p>
            </div>

            <form className="invite-form" onSubmit={handleInviteSubmit}>
              <label>
                Email Address
                <input
                  aria-label="Invite email"
                  type="email"
                  placeholder="colleague@company.com"
                  value={inviteEmail}
                  onChange={(event) => setInviteEmail(event.target.value)}
                />
              </label>

              <fieldset className="role-grid">
                <legend>Select Role</legend>
                {(["developer", "pm", "viewer"] as Role[]).map((role) => (
                  <label
                    className={inviteRole === role ? "role-option role-option-active" : "role-option"}
                    key={role}
                  >
                    <input
                      checked={inviteRole === role}
                      name="invite-role"
                      type="radio"
                      onChange={() => setInviteRole(role)}
                    />
                    <span className="role-option-title">{role === "pm" ? "PM" : formatPriority(role)}</span>
                    <span className="role-option-copy">
                      {role === "developer" && "Can edit boards and manage tasks."}
                      {role === "pm" && "Admin access and sprint reporting."}
                      {role === "viewer" && "Read-only access to boards."}
                    </span>
                  </label>
                ))}
              </fieldset>

              <label>
                Personalized Message (Optional)
                <textarea
                  aria-label="Invite message"
                  placeholder="Hey! Join our new project architecture board..."
                  rows={3}
                  value={inviteMessage}
                  onChange={(event) => setInviteMessage(event.target.value)}
                />
              </label>

              <div className="journey-actions">
                <button
                  className="secondary-text-action"
                  type="button"
                  onClick={() => {
                    setInviteEmail("");
                    setInviteRole("developer");
                    setInviteMessage("");
                    setInviteNotice(null);
                  }}
                >
                  Discard
                </button>
                <button className="primary-button invite-submit" type="submit">
                  Send Invitations
                </button>
              </div>
            </form>

            <div className="info-pill">
              Members will receive an email invitation valid for 7 days.
            </div>

            {inviteNotice ? <p className="success-banner compact-banner">{inviteNotice}</p> : null}
          </section>
        </div>
      </section>
    );
  }

  function renderReports() {
    return (
      <section className="reports-frame reports-reference">
        <div className="reports-header">
          <div>
            <h1>Performance Analytics</h1>
            <p>Deep dive into sprint velocity, team distribution, and output efficiency.</p>
          </div>
          <div className="reports-filters">
            <select aria-label="Sprint filter" defaultValue="Sprint 12">
              <option>Sprint 12</option>
              <option>Sprint 11</option>
              <option>Sprint 10</option>
            </select>
            <select aria-label="Member filter" defaultValue="All Team Members">
              <option>All Team Members</option>
              {(snapshot?.presence ?? []).map((person) => (
                <option key={person.user_id}>{memberName(person)}</option>
              ))}
            </select>
            <button className="primary-button" type="button">Apply Filters</button>
          </div>
        </div>

        <div className="reports-grid">
          <section className="report-card velocity-card report-round-card">
            <div className="report-card-head">
              <div>
                <h2>Sprint Velocity</h2>
                <p>Comparative analysis over the last 6 sprints</p>
              </div>
              <div className="legend-row">
                <span><i className="legend-dot legend-dot-strong" /> Completed</span>
                <span><i className="legend-dot legend-dot-soft" /> Committed</span>
              </div>
            </div>
            <div className="velocity-chart">
              {[56, 68, 74, 64, 78, metrics.velocity || 72].map((value, index) => (
                <div className="velocity-bar-group" key={index}>
                  <div className="velocity-bars">
                    <span className="velocity-bar velocity-bar-soft" style={{ height: `${Math.min(100, value + 10)}%` }} />
                    <span className="velocity-bar velocity-bar-strong" style={{ height: `${value}%` }} />
                  </div>
                  <strong>S-{String(index + 7).padStart(2, "0")}</strong>
                </div>
              ))}
            </div>
          </section>

          <section className="report-card report-card-blue report-round-card">
            <div className="report-card-head compact">
              <div>
                <h2>Burndown Rate</h2>
                <p>Sprint 12 progress</p>
              </div>
            </div>
            <div className="burndown-hero">
              <strong>{metrics.velocity || 72}%</strong>
              <div className="burndown-track">
                <span style={{ width: `${metrics.velocity || 72}%` }} />
              </div>
              <p>4 days remaining in sprint</p>
            </div>
          </section>

          <section className="report-card workload-card report-round-card">
            <div className="report-card-head compact">
              <div>
                <h2>Team Workload</h2>
              </div>
            </div>
            <div className="workload-list">
              {REPORT_TEAM.map((person) => (
                <article className="workload-row" key={person.name}>
                  <div className="workload-row-head">
                    <strong>{person.name}</strong>
                    <span className={`tone-${person.tone}`}>{person.load}% {person.note}</span>
                  </div>
                  <div className="workload-track">
                    <span className={`tone-fill tone-fill-${person.tone}`} style={{ width: `${Math.min(100, person.load)}%` }} />
                  </div>
                </article>
              ))}
            </div>
          </section>

          <section className="report-card table-card report-round-card">
            <div className="report-card-head">
              <div>
                <h2>Task Completion Rates</h2>
              </div>
              <button className="text-link-button" type="button">Download CSV</button>
            </div>
            <div className="report-table">
              <div className="report-table-row report-table-head">
                <span>Category</span>
                <span>Assigned</span>
                <span>Completed</span>
                <span>Success %</span>
                <span>Trend</span>
              </div>
              {completionByCategory.map((row) => (
                <div className="report-table-row" key={row.label}>
                  <strong>{row.label}</strong>
                  <span>{row.assigned}</span>
                  <span>{row.completed}</span>
                  <span className={`metric-pill metric-pill-${row.tone}`}>{row.pct}%</span>
                  <span>{row.trend}</span>
                </div>
              ))}
            </div>
          </section>

          <section className="report-card report-card-gradient report-round-card">
            <span className="system-pill">System Health</span>
            <h3>A+ Efficiency</h3>
            <p>Team performance is 14% higher than the previous quarter.</p>
            <div className="dual-stat-row">
              <article>
                <span>Avg Resolve</span>
                <strong>4.2h</strong>
              </article>
              <article>
                <span>Bugs Found</span>
                <strong>{metrics.blocked + 8}</strong>
              </article>
            </div>
          </section>

          <section className="quick-actions-card">
            <button className="quick-action" type="button">
              <div className="quick-action-icon">AI</div>
              <div>
                <strong>Generate AI Summary</strong>
                <p>Analyze sprint hurdles and suggest team optimizations.</p>
              </div>
            </button>
            <button className="quick-action" type="button">
              <div className="quick-action-icon quick-action-icon-alt">↺</div>
              <div>
                <strong>Audit Log History</strong>
                <p>Review every status change, comment, and commit during the sprint.</p>
              </div>
            </button>
          </section>
        </div>
      </section>
    );
  }

  function renderCreate() {
    return (
      <section className="create-frame create-reference">
        <div className="create-header">
          <div>
            <h1>Initialize New Task</h1>
            <p>
              Upload your project plan to automatically generate tasks, milestones, and
              resource allocations.
            </p>
          </div>
        </div>

        <section className="create-panel">
          <div className="create-form">
            <label>
              Optional Task Title
              <input
                aria-label="New task title"
                placeholder="e.g. Q3 Infrastructure Overhaul"
                value={newTaskTitle}
                onChange={(event) => setNewTaskTitle(event.target.value)}
                disabled={!canEdit(viewer.role)}
              />
            </label>

            <div className="upload-zone-shell">
              <span className="input-label">Project Specification</span>
              <label className="upload-zone">
                <input
                  aria-label="Upload plan"
                  type="file"
                  accept=".md,.doc,.docx"
                  disabled={!canEdit(viewer.role)}
                  onChange={(event) => {
                    const file = event.target.files?.[0];
                    setUploadLabel(file?.name ?? "");
                  }}
                />
                <div className="upload-zone-copy">
                  <div className="upload-icon">↑</div>
                  <h3>Drag and drop `plan.md` or `.docx`</h3>
                  <p>
                    Our AI architect will parse your document to create the task structure.
                  </p>
                  <span className="upload-browse">Browse Files</span>
                  {uploadLabel ? <strong className="upload-selected">{uploadLabel}</strong> : null}
                </div>
              </label>
            </div>

            <label>
              Supporting Description
              <textarea
                aria-label="New task description"
                placeholder="Include constraints, dependencies, or rollout notes."
                rows={4}
                value={newTaskDescription}
                onChange={(event) => setNewTaskDescription(event.target.value)}
                disabled={!canEdit(viewer.role)}
              />
            </label>

            <div className="info-panel">
              <strong>Pro Tip:</strong> Markdown files with hierarchical headings yield the most
              accurate sprint breakdowns.
            </div>

            <div className="journey-actions">
              <button className="secondary-text-action" type="button" onClick={() => setScreen("dashboard")}>
                Cancel & Return
              </button>
              <button
                className="primary-button create-submit"
                type="button"
                disabled={!canEdit(viewer.role)}
                onClick={() => void handleCreateFromUpload()}
              >
                Create Task
              </button>
            </div>
          </div>
        </section>

        <section className="create-support-grid">
          <article className="support-card">
            <div className="support-icon">T</div>
            <div>
              <strong>Template Library</strong>
              <p>Start from industry-standard dev templates if the plan is still evolving.</p>
            </div>
          </article>
          <article className="support-card">
            <div className="support-icon support-icon-primary">A</div>
            <div>
              <strong>Auto-Labeling</strong>
              <p>Files are analyzed for priority keywords to set initial tags automatically.</p>
            </div>
          </article>
        </section>

        {error ? <p className="error-banner">{error}</p> : null}
      </section>
    );
  }

  return (
    <main className="workspace-shell">
      <aside className="workspace-sidebar">
        <div className="brand-panel">
          <div className="brand-mark">PA</div>
          <div>
            <strong>Project Alpha</strong>
            <p>Active Sprint 12</p>
          </div>
        </div>

        <nav className="sidebar-nav" aria-label="Primary">
          <button
            className={screen === "dashboard" ? "nav-item nav-item-active" : "nav-item"}
            type="button"
            onClick={() => setScreen("dashboard")}
          >
            Dashboard
          </button>
          <button
            className={screen === "invite" ? "nav-item nav-item-active" : "nav-item"}
            type="button"
            onClick={() => setScreen("invite")}
          >
            Team
          </button>
          <button className="nav-item" type="button">Agents</button>
          <button
            className={screen === "reports" ? "nav-item nav-item-active" : "nav-item"}
            type="button"
            onClick={() => setScreen("reports")}
          >
            Analytics
          </button>
          <button className="nav-item" type="button">Archive</button>
        </nav>

        <div className="sidebar-spacer" />

        <button className="invite-button" type="button" onClick={() => setScreen("invite")}>
          Invite Member
        </button>

        <div className="sidebar-meta">
          <span>Help</span>
          <span>Logs</span>
        </div>
      </aside>

      <section className="workspace-main">
        <header className="topbar">
          <div className="topbar-title">
            <strong>DevArchitect</strong>
            <p>{snapshot?.project.description ?? "Sprint workspace"}</p>
          </div>

          <div className="topbar-center">
            <nav className="topbar-tabs" aria-label="Sections">
              <button className={topbarTabClass(screen, "projects")} type="button" onClick={() => setScreen("create")}>
                Projects
              </button>
              <button className={topbarTabClass(screen, "sprint")} type="button" onClick={() => setScreen("dashboard")}>
                Sprint
              </button>
              <button className={topbarTabClass(screen, "backlog")} type="button" onClick={() => setScreen("invite")}>
                Backlog
              </button>
              <button className={topbarTabClass(screen, "reports")} type="button" onClick={() => setScreen("reports")}>
                Reports
              </button>
            </nav>
            <label className="search-shell">
              <span className="sr-only">Search tasks</span>
              <input
                aria-label="Search tasks"
                placeholder="Search tasks..."
                value={query}
                onChange={(event) => setQuery(event.target.value)}
              />
            </label>
          </div>

          <div className="topbar-actions">
            <button
              className="primary-action"
              type="button"
              disabled={!canEdit(viewer.role)}
              onClick={() => {
                setCreateNotice(null);
                setScreen("create");
              }}
            >
              Create Task
            </button>
            <div className="viewer-pill">
              <div className="viewer-pill-avatar">{initials(viewer.name || viewer.userId)}</div>
              <div>
                <strong>{viewer.name || viewer.userId}</strong>
                <p>{viewer.role}</p>
              </div>
            </div>
          </div>
        </header>

        {screen === "dashboard" && renderDashboard()}
        {screen === "invite" && renderInvite()}
        {screen === "reports" && renderReports()}
        {screen === "create" && renderCreate()}
      </section>
    </main>
  );
}
