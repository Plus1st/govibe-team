export type TaskStatus =
  | "backlog"
  | "ready"
  | "in_progress"
  | "review"
  | "done"
  | "blocked";

export type Role = "owner" | "pm" | "developer" | "viewer";

export interface Project {
  id: string;
  key: string;
  name: string;
  description: string;
}

export interface Membership {
  project_id: string;
  user_id: string;
  display_name?: string;
  role: string;
}

export interface Presence {
  project_id: string;
  user_id: string;
  display_name: string;
  role: string;
  connected: boolean;
  active_task_id?: string;
}

export interface Task {
  id: string;
  project_id: string;
  title: string;
  description: string;
  status: TaskStatus;
  priority: string;
  assignee_user_id?: string;
  assignee_agent_id?: string;
  assignee_type?: string;
  claimed_by_user_id?: string;
  dependency_ready: boolean;
  rank: number;
  version: number;
}

export interface AgentLog {
  project_id: string;
  task_id?: string;
  agent_id: string;
  agent_type: string;
  message: string;
  created_at: string;
}

export interface BoardSnapshot {
  project: Project;
  tasks: Task[];
  members: Membership[];
  presence: Presence[];
  viewer_id: string;
  viewer_name: string;
  viewer_role: Role;
}

export interface ProjectListResponse {
  projects: Project[];
}

export interface BoardResponse {
  snapshot: BoardSnapshot;
}

export interface TaskResponse {
  task: Task;
}

export interface AgentLogResponse {
  logs: AgentLog[];
}

export interface Envelope<T = unknown> {
  type: string;
  timestamp: string;
  payload: T;
}
