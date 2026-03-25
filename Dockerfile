FROM node:22-bookworm AS webbuild

WORKDIR /src
COPY web/package.json web/package-lock.json ./web/
COPY web/index.html web/tsconfig.json web/vite.config.ts ./web/
COPY web/src ./web/src
RUN cd web && npm ci && npm run build

FROM golang:1.26 AS build

WORKDIR /src
COPY go.mod go.sum ./
COPY . .
COPY --from=webbuild /src/internal/serverui/dist ./internal/serverui/dist
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -o /out/server ./cmd/server && \
    go build -o /out/cli ./cmd/cli

FROM debian:bookworm-slim

WORKDIR /app
COPY --from=build /out/server /usr/local/bin/gopro-server
COPY --from=build /out/cli /usr/local/bin/gopro-cli
ENTRYPOINT ["/usr/local/bin/gopro-server"]
