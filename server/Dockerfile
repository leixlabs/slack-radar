# Build stage
FROM golang:1.22-alpine AS builder

WORKDIR /app

# Install build dependencies for SQLite
RUN apk add --no-cache gcc musl-dev

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=1 GOOS=linux go build -o server .

# Runtime stage
FROM alpine:latest

RUN apk add --no-cache ca-certificates

WORKDIR /app

# Copy the binary from builder
COPY --from=builder /app/server .

# Create data directory for SQLite database
RUN mkdir -p /data

# Expose the default port
EXPOSE 9901

# Run the server
# Note: host is set to 0.0.0.0 to allow external access inside Docker
ENTRYPOINT ["./server"]
CMD ["-host", "0.0.0.0", "-port", "9901", "-data-dir", "/data"]
