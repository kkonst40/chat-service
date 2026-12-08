FROM golang:1.27-alpine3.23 AS builder

RUN apk add --no-cache git ca-certificates tzdata

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -a -ldflags "-X github.com/kkonst40/chat-service/internal/observability/logger.Version=${VERSION}" -o server ./cmd/server/main.go && \
    CGO_ENABLED=0 GOOS=linux go build -a -ldflags "-X github.com/kkonst40/chat-service/internal/observability/logger.Version=${VERSION}" -o migrate ./cmd/migrate/main.go

FROM alpine:3.23

RUN apk --no-cache add ca-certificates

WORKDIR /app
COPY --from=builder /app/server .
COPY --from=builder /app/migrate .
CMD ["./server"]