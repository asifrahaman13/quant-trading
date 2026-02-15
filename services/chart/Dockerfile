# Chart Server Service
# =====================

# ---- Production Build ----
FROM golang:1.24-alpine AS builder

RUN apk add --no-cache git make gcc musl-dev

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/chart_server ./services/chart

# ---- Production Image ----
FROM alpine:3.19 AS production

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

COPY --from=builder /bin/chart_server /app/chart_server
COPY configs/ /app/configs/

ENV TZ=UTC

EXPOSE 4000

ENTRYPOINT ["/app/chart_server"]
CMD ["--config", "/app/configs/shared.yaml", "--exchange", "coindcx"]

# ---- Development Image ----
FROM golang:1.24-alpine AS development

RUN apk add --no-cache git make gcc musl-dev

# Install air for hot reload
RUN go install github.com/air-verse/air@latest

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

# Source code will be mounted as volume
COPY docker/.air.chart_server.toml /app/.air.toml

EXPOSE 4000

CMD ["air", "-c", ".air.toml"]
