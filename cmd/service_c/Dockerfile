# Service C: Execution Service
# ==============================

# ---- Production Build ----
FROM golang:1.24-alpine AS builder

RUN apk add --no-cache git make gcc musl-dev

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/service_c ./cmd/service_c

# ---- Production Image ----
FROM alpine:3.19 AS production

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

COPY --from=builder /bin/service_c /app/service_c
COPY configs/ /app/configs/

ENV TZ=UTC

ENTRYPOINT ["/app/service_c"]
CMD ["--config", "/app/configs/service_c.yaml"]

# ---- Development Image ----
FROM golang:1.24-alpine AS development

RUN apk add --no-cache git make gcc musl-dev

# Install air for hot reload
RUN go install github.com/air-verse/air@latest

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

# Source code will be mounted as volume
COPY docker/.air.service_c.toml /app/.air.toml

CMD ["air", "-c", ".air.toml"]
