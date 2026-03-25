# GoPro

GoPro is a local-first delivery board for coordinated task execution. This repo now includes:

- A Go server with project, board, task, ingest, orchestrator, and websocket surfaces
- A React board in `web/` with live columns, filters, task detail, role-aware actions, and presence
- Embedded frontend assets served directly by the server binary from `internal/serverui/dist`

## Local Development

Install frontend dependencies:

```bash
make web-install
```

Run the verification suite:

```bash
make test
```

Build the embedded frontend and the Go binaries:

```bash
make build
```

Run the server:

```bash
go run ./cmd/server
```

The server listens on `http://127.0.0.1:8080` by default. The browser app is served from `/`, and the board API lives under `/api/projects/:id/...`.

## Web Board

The React app lives in `web/` and builds straight into `internal/serverui/dist`:

```bash
cd web
npm install
npm test
npm run build
```

The board uses:

- `GET /api/projects`
- `GET /api/projects/:id/board`
- `GET /api/projects/:id/tasks/:taskID`
- `PATCH /api/projects/:id/tasks/:taskID`
- `POST /api/projects/:id/tasks`
- `GET /api/projects/:id/presence`
- `GET /api/projects/:id/agent-logs`
- `GET /api/projects/:id/ws`

## Docker

Build the image:

```bash
docker build -t gopro .
```

Run it:

```bash
docker run --rm -p 8080:8080 gopro
```

The Docker build compiles the React app in a Node stage first, then copies the generated embedded assets into the Go build stage before producing the final binaries.
