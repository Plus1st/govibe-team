import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import type { Task } from "./types";

class FakeWebSocket {
  static instances: FakeWebSocket[] = [];
  onmessage: ((event: MessageEvent<string>) => void) | null = null;
  url: string;

  constructor(url: string) {
    this.url = url;
    FakeWebSocket.instances.push(this);
  }

  emit(payload: unknown) {
    this.onmessage?.({ data: JSON.stringify(payload) } as MessageEvent<string>);
  }

  close() {}
}

const boardResponse = {
  snapshot: {
    project: {
      id: "11111111-1111-1111-1111-111111111111",
      key: "GOPRO",
      name: "GoPro Delivery Board",
      description: "Board surface",
    },
    tasks: [
      {
        id: "task-1",
        project_id: "11111111-1111-1111-1111-111111111111",
        title: "React web board",
        description: "Build the board shell",
        status: "review",
        priority: "high",
        dependency_ready: true,
        rank: 1,
        version: 2,
      },
      {
        id: "task-2",
        project_id: "11111111-1111-1111-1111-111111111111",
        title: "Lifecycle validation",
        description: "Verify live transitions",
        status: "blocked",
        priority: "medium",
        dependency_ready: false,
        rank: 2,
        version: 1,
      },
    ],
    members: [],
    presence: [
      {
        project_id: "11111111-1111-1111-1111-111111111111",
        user_id: "sam-dev",
        display_name: "Sam",
        role: "developer",
        connected: true,
      },
    ],
    viewer_id: "sam-dev",
    viewer_name: "Sam",
    viewer_role: "developer",
  },
};

beforeEach(() => {
  vi.stubGlobal("WebSocket", FakeWebSocket);
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith("/api/projects")) {
        return new Response(
          JSON.stringify({
            projects: [
              {
                id: "11111111-1111-1111-1111-111111111111",
                key: "GOPRO",
                name: "GoPro Delivery Board",
                description: "Board surface",
              },
            ],
          }),
        );
      }
      if (url.includes("/agent-logs")) {
        return new Response(JSON.stringify({ logs: [] }));
      }
      if (url.includes("/board")) {
        return new Response(JSON.stringify(boardResponse));
      }
      if (init?.method === "PATCH") {
        const payload = JSON.parse(String(init.body ?? "{}")) as Partial<Task> & {
          expect_version?: number;
        };
        return new Response(
          JSON.stringify({
            task: {
              ...boardResponse.snapshot.tasks[0],
              ...payload,
              version: (payload.expect_version ?? boardResponse.snapshot.tasks[0].version) + 1,
            },
          }),
        );
      }
      return new Response(JSON.stringify({}));
    }),
  );
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  FakeWebSocket.instances = [];
});

describe("App", () => {
  it("filters tasks and opens detail view", async () => {
    const user = userEvent.setup();
    render(<App />);

    await screen.findByRole("heading", { name: "Delivery command board" });
    await user.type(screen.getByLabelText("Search tasks"), "Lifecycle");

    expect(screen.getAllByText("Lifecycle validation").length).toBeGreaterThan(0);

    await user.clear(screen.getByLabelText("Search tasks"));
    await user.click(screen.getAllByText("React web board")[0]);

    expect((await screen.findAllByText("Build the board shell")).length).toBeGreaterThan(0);
  });

  it("disables task mutation for viewer role and accepts websocket updates", async () => {
    const user = userEvent.setup();
    render(<App />);

    await screen.findByRole("heading", { name: "Delivery command board" });
    await user.selectOptions(screen.getAllByLabelText("Viewer role")[0], "viewer");
    await waitFor(() =>
      expect(screen.getAllByRole("button", { name: "Move to done" })[0]).toBeDisabled(),
    );

    FakeWebSocket.instances.at(-1)?.emit({
      type: "task.updated",
      payload: {
        task: {
          ...boardResponse.snapshot.tasks[0],
          status: "done",
          version: 3,
        },
      },
    });

    await user.click(screen.getAllByText("React web board")[0]);
    expect((await screen.findAllByText(/done/i)).length).toBeGreaterThan(0);
  });

  it("saves inline task details from the sidebar", async () => {
    const user = userEvent.setup();
    render(<App />);

    await screen.findByRole("heading", { name: "Delivery command board" });
    await user.click(screen.getAllByText("React web board")[0]);

    await user.selectOptions(screen.getByLabelText("Task priority"), "urgent");
    await user.selectOptions(screen.getByLabelText("Task status"), "blocked");
    await user.clear(screen.getByLabelText("Task assignee user"));
    await user.type(screen.getByLabelText("Task assignee user"), "agent-c");
    await user.clear(screen.getByLabelText("Task assignee agent"));
    await user.type(screen.getByLabelText("Task assignee agent"), "claude-review");
    await user.selectOptions(screen.getByLabelText("Task assignee type"), "claude-code");
    await user.click(screen.getByRole("button", { name: "Save Details" }));

    await waitFor(() => {
      expect(screen.getAllByText("Urgent").length).toBeGreaterThan(0);
      expect(screen.getAllByText("agent-c").length).toBeGreaterThan(0);
      expect(screen.getAllByText("claude-review").length).toBeGreaterThan(0);
      expect(screen.getAllByText("claude-code").length).toBeGreaterThan(0);
      expect(screen.getAllByText("Blocked").length).toBeGreaterThan(0);
    });
  });

  it("claims and releases a task from the detail sidebar", async () => {
    const user = userEvent.setup();
    render(<App />);

    await screen.findByRole("heading", { name: "Delivery command board" });
    await user.click(screen.getAllByText("React web board")[0]);
    await user.click(screen.getByRole("button", { name: "Claim for Me" }));

    await waitFor(() => {
      expect(screen.getAllByText("sam-dev").length).toBeGreaterThan(0);
      expect(screen.getAllByDisplayValue("sam-dev").length).toBeGreaterThan(0);
      expect(screen.getAllByText("web-user").length).toBeGreaterThan(0);
    });

    await user.click(screen.getByRole("button", { name: "Release Task" }));

    await waitFor(() => {
      expect(screen.getByLabelText("Task assignee user")).toHaveValue("");
      expect(screen.getAllByText("Open").length).toBeGreaterThan(0);
      expect(screen.getByRole("button", { name: "Claim for Me" })).toBeInTheDocument();
    });
  });
});
