# syntax=docker/dockerfile:1.7

FROM golang:1.23-alpine AS builder

WORKDIR /app

# Copy only main.go first
COPY main.go ./

# === AUTOMATED QUICK FIX (no manual commands needed) ===
RUN go mod init proton-qbit-sync && \
    go get github.com/jackpal/go-nat-pmp && \
    go mod tidy

# Build the static binary
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -ldflags="-s -w" \
    -o /proton-qbit-sync .

# ==================== Final scratch image ====================
FROM scratch

COPY --from=builder /proton-qbit-sync /proton-qbit-sync

USER 1000:1000
ENTRYPOINT ["/proton-qbit-sync"]
