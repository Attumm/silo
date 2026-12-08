FROM golang:1.24-alpine AS builder
WORKDIR /app
COPY go.mod ./
COPY index.html ./
COPY *.go ./
COPY web ./web
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o silo .

FROM alpine:3.21
RUN adduser -S -D -H -h /app appuser
USER appuser
WORKDIR /app
COPY --from=builder /app/silo ./
ENTRYPOINT ["/app/silo"]
EXPOSE 8000
