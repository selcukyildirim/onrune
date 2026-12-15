FROM node:24-bookworm-slim AS web
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.26.12-bookworm AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/onrune-server ./cmd/onrune-server

FROM debian:bookworm-slim
RUN apt-get update && apt-get install --no-install-recommends -y ca-certificates && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=go /out/onrune-server /usr/local/bin/onrune-server
COPY --from=web /src/web/dist /app/web
COPY examples /app/examples
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["onrune-server"]
CMD ["-listen","0.0.0.0:8080","-web","/app/web"]
