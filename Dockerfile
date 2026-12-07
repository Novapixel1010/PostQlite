# syntax=docker/dockerfile:1

# 1) Build the TypeScript frontend into web/dist.
FROM node:22-alpine AS web
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN mkdir -p ../web/dist && npm run build

# 2) Build a static Go binary with the frontend embedded.
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY internal ./internal
COPY web/embed.go ./web/
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/postqlite . \
 && mkdir -p /out/data

# 3) Minimal runtime: just the binary (plus CA certs and tzdata).
FROM gcr.io/distroless/static-debian12
COPY --from=build /out/postqlite /usr/local/bin/postqlite
COPY --from=build /out/data /data
ENV POSTQLITE_DATA_DIR=/data \
    POSTQLITE_ADDR=:8080
VOLUME ["/data"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD ["/usr/local/bin/postqlite", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/postqlite"]
