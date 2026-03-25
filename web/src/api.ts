import type {
  AgentLogResponse,
  BoardResponse,
  ProjectListResponse,
  Role,
  Task,
  TaskResponse,
} from "./types";

export interface ViewerState {
  userId: string;
  name: string;
  role: Role;
}

function headers(viewer: ViewerState): HeadersInit {
  return {
    "Content-Type": "application/json",
    "X-GoPro-User": viewer.userId,
    "X-GoPro-Name": viewer.name,
    "X-GoPro-Role": viewer.role,
  };
}

async function parseJSON<T>(response: Response): Promise<T> {
  if (!response.ok) {
    const payload = (await response.json().catch(() => null)) as { error?: string } | null;
    throw new Error(payload?.error ?? `Request failed: ${response.status}`);
  }
  return response.json() as Promise<T>;
}

export async function fetchProjects(): Promise<ProjectListResponse> {
  return parseJSON<ProjectListResponse>(await fetch("/api/projects"));
}

export async function fetchBoard(projectId: string, viewer: ViewerState): Promise<BoardResponse> {
  return parseJSON<BoardResponse>(
    await fetch(`/api/projects/${projectId}/board`, { headers: headers(viewer) }),
  );
}

export async function fetchLogs(projectId: string): Promise<AgentLogResponse> {
  return parseJSON<AgentLogResponse>(await fetch(`/api/projects/${projectId}/agent-logs`));
}

export async function updateTask(
  projectId: string,
  taskId: string,
  task: Task,
  patch: Partial<Task>,
  viewer: ViewerState,
): Promise<TaskResponse> {
  return parseJSON<TaskResponse>(
    await fetch(`/api/projects/${projectId}/tasks/${taskId}`, {
      method: "PATCH",
      headers: headers(viewer),
      body: JSON.stringify({
        ...patch,
        expect_version: task.version,
      }),
    }),
  );
}

export async function createTask(
  projectId: string,
  payload: { title: string; description: string; status: string; priority: string },
  viewer: ViewerState,
): Promise<TaskResponse> {
  return parseJSON<TaskResponse>(
    await fetch(`/api/projects/${projectId}/tasks`, {
      method: "POST",
      headers: headers(viewer),
      body: JSON.stringify({
        project_id: projectId,
        ...payload,
      }),
    }),
  );
}

export function websocketURL(projectId: string, viewer: ViewerState): string {
  const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
  const params = new URLSearchParams({
    user: viewer.userId,
    name: viewer.name,
    role: viewer.role,
  });
  return `${protocol}//${window.location.host}/api/projects/${projectId}/ws?${params.toString()}`;
}
