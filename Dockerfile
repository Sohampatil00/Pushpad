FROM aquasec/trivy:0.69.3 AS scanner
FROM golang:1.27-alpine AS builder

WORKDIR /src
RUN apk add --no-cache git
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/api ./cmd/api \
  && CGO_ENABLED=0 go build -o /out/worker ./cmd/worker \
  && CGO_ENABLED=0 go build -o /out/rotate ./cmd/rotate \
  && CGO_ENABLED=0 go build -o /out/monitor ./cmd/monitor

FROM alpine:3.22 AS base
RUN apk add --no-cache ca-certificates git docker-cli docker-cli-buildx
WORKDIR /app
COPY --from=builder /out/rotate /app/rotate
COPY --from=builder /out/api /app/api
COPY --from=builder /out/worker /app/worker
COPY --from=builder /out/monitor /app/monitor
COPY migrations /app/migrations
COPY web /app/web
COPY deploy /app/deploy
EXPOSE 8080

FROM base AS scanned
COPY --from=scanner /usr/local/bin/trivy /usr/local/bin/trivy

FROM base AS default-runtime
