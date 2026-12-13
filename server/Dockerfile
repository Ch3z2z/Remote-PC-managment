FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /rmm ./cmd/server
RUN CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -mod=readonly -trimpath -ldflags="-H=windowsgui" -o /agent-binaries/station-agent.exe ./cmd/agent \
    && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -mod=readonly -trimpath -o /agent-binaries/station-agent ./cmd/agent
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/*
RUN install -d -m 0700 -o 65532 -g 65532 /var/lib/station/agent-pki \
    && touch /var/lib/station/agent-pki/.keep
COPY --from=build /rmm /usr/local/bin/rmm
COPY --from=build /agent-binaries /usr/local/share/station/agents
ENV AGENT_BINARIES_DIR=/usr/local/share/station/agents
USER 65532:65532
EXPOSE 8080 9091
ENTRYPOINT ["/usr/local/bin/rmm"]
