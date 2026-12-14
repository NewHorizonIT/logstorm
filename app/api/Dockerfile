# Build stage
FROM golang:1.26-alpine AS builder
WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags "-X github.com/logstorm/api/internal/config.Version=${VERSION}" \
    -o logstorm ./cmd/server

# Runtime stage
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app
COPY --from=builder /build/logstorm .
COPY configs/ configs/

EXPOSE 8080
CMD ["./logstorm"]
