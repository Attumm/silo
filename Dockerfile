FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod VERSION ./
COPY cmd ./cmd
COPY internal ./internal
COPY web ./web
ARG VERSION=""
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X github.com/Attumm/silo/internal/config.buildVersion=${VERSION}" -o silo ./cmd/silo

FROM alpine:3.21
LABEL org.opencontainers.image.source="https://github.com/Attumm/silo"
LABEL org.opencontainers.image.description="Zero-dependency Go storage & multi-protocol media server"
LABEL org.opencontainers.image.licenses="MIT"
RUN apk add --no-cache ca-certificates tzdata && adduser -S -D -H -h /app appuser
USER appuser
WORKDIR /app
COPY --from=builder /app/silo ./
ENTRYPOINT ["/app/silo"]
EXPOSE 8000
