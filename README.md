# Smart Money Concept Trading System (Go)

A Go implementation of the Smart Money Concept (SMC) trading system for CoinDCX futures, implemented as a multi-service pipeline and a Next.js UI.

## Overview

This project is organized as services that communicate via Redis:

- **Service A (Direction)**: analyzes market structure (swings + subsequences) to classify market direction (`bullish` / `bearish` / `ranged`)
- **Service B (Liquidation / POI Zones)**: publishes Points of Interest (POI) zones:
  - **Trending markets**: Fibonacci retracement zones (configurable band, default 0.618–0.786) built from swing-to-swing moves
  - **Ranged markets**: swing-based wick zones (support/resistance)
  - Optional: FVG zones (config-driven)
- **Service C (Execution)**: monitors POI zones and executes trades when configured patterns form inside them (swing point / breakout candle / displacement)
- **Service D (Order Manager)**: periodically cancels stale **open** futures orders (safety/cleanup for limit orders)

The UI reads the same Redis + MongoDB data to show directions, zones and executed trades.

## Architecture

```
Service A (Direction)  ->  Service B (Liquidation/POI)  ->  Service C (Execution)
         |                          |                            |
         +--------------------------+----------------------------+
                                    |
                                  Redis

Service C (optional)
  -> MongoDB (trade persistence for UI + history)

Service D (Order Manager)
  -> polls CoinDCX open orders and cancels stale ones (config-driven)
```

## Key features

- **Split YAML configuration** (`configs/shared.yaml` + `configs/service_{a,b,c,d}.yaml`) with deep-merge
- **Timestamp correctness**: CoinDCX candle timestamps are handled as milliseconds when needed
- **Detailed logs**: services and validators print explicit “why skipped / why invalidated” messages
- **Validation CLI tools**: Go equivalents of the Python `scripts/` folder live under `cmd/`
- **Next.js UI** included under `src/ui`
- **Dockerfiles** for backend services and frontend UI

## Repo layout

```
go-scalping/
├── configs/
│   ├── shared.yaml
│   ├── service_a.yaml
│   ├── service_b.yaml
│   └── service_c.yaml
│   └── service_d.yaml
├── cmd/                      # CLI tools (Go “scripts”) + service entrypoints
│   ├── service_a/
│   ├── service_b/
│   ├── service_c/
│   ├── service_d/
│   ├── validate_step1_direction/
│   ├── validate_step2_liquidation/
│   ├── validate_step3_execution/
│   ├── monitor_services/
│   ├── parity_check/
│   └── ... more tools ...
├── internal/
│   ├── config/               # config loading + deep merge
│   ├── core/                 # candles, swings, BOS, FVG, POI, patterns
│   ├── exchange/             # CoinDCX API + precision/rounding + markets_details
│   ├── repository/           # Redis + MongoDB
│   └── services/             # A/B/C/D implementations
├── src/ui/                   # Next.js UI (App Router)
├── static/markets_details.json
├── Dockerfile.backend
├── Dockerfile.frontend
├── nginx.conf
├── README.md
└── CONTRIBUTING.md
```

## Prerequisites

- **Go**: `go 1.24.4` (see `go.mod`)
- **Redis**: required
- **MongoDB**: optional (used by Service C to persist trades for history)
- **Node.js**: for UI development (recommended Node 18+)

## Environment variables

### Backend services (A/B/C)

Create a `.env` file in the repo root (there is a `.env.example` template in this repo):

```bash
COINDCX_API_KEY=...
COINDCX_API_SECRET=...
```

Optional (only if your setup needs it / config references it):

```bash
REDIS_PASSWORD=...
```

### UI (Next.js)

For local UI dev, create `src/ui/.env.local` (there is a `src/ui/.env.example` template in this repo). The UI needs Redis + Mongo settings and the correct Redis key prefix so it can find Go keys.

## Configuration

Configuration lives in `configs/` and is split into service files:

- `configs/shared.yaml`: shared settings (redis, mongodb, exchange, logging, market symbols, risk/trading defaults)
- `configs/service_a.yaml`: Service A overrides
- `configs/service_b.yaml`: Service B overrides
- `configs/service_c.yaml`: Service C overrides
- `configs/service_d.yaml`: Service D overrides (order manager)

### Config merging behavior

When you run a service with a service-specific YAML (example: `configs/service_a.yaml`), the loader deep-merges:

`configs/shared.yaml` + `configs/service_a.yaml`

This matches the Python repo behavior after the split-config refactor.

### Redis key prefix

Both services and UI must use the same `redis.key_prefix` (example: `smc_go`).

If prefixes don’t match, the UI will look “empty” even though the services are running.

## Quick start (local dev)

Start dependencies:

```bash
redis-cli ping
# optional:
mongosh --eval 'db.runCommand({ ping: 1 })'
```

Run services in order (A -> B -> C):

```bash
go run ./cmd/service_a --config ./configs/service_a.yaml
go run ./cmd/service_b --config ./configs/service_b.yaml
go run ./cmd/service_c --config ./configs/service_c.yaml
```

Service C runs in an interval (config + optional flag), and can place real orders depending on config.

## Running the UI

From `go-scalping/src/ui`:

```bash
npm install
npm run dev
```

Then open `http://localhost:3000`.

## Building

```bash
go build ./...
```

Optional: build service binaries:

```bash
mkdir -p bin
go build -o bin/service_a ./cmd/service_a
go build -o bin/service_b ./cmd/service_b
go build -o bin/service_c ./cmd/service_c
```

## Logging

Logs are written to `go-scalping/logs/` (created automatically):

- `logs/service_a_direction.log`
- `logs/service_b_liquidation.log`
- `logs/service_c_execution.log`

Validators also print verbose output by default (most have `--quiet` to reduce noise).

### Notable Service C log markers

- Breakout candle detected: `🟢 🔔 BREAKOUT CANDLE detected`
- Breakout trade about to be placed (all checks passed): `🚀🚀🚀 BREAKOUT conditions satisfied`
- Displacement troubleshooting: `Displacement breakout scan summary` (shows scanned candles + rejection counts)

## Validation & CLI tools (Go “scripts”)

This repo ports the Python `scripts/` folder into Go CLI commands under `cmd/`.

Examples:

```bash
# Step 1: direction (Service A validation)
go run ./cmd/validate_step1_direction --symbol BTCUSDT --config ./configs/service_a.yaml

# Step 2: liquidation/POI zones (Service B validation)
go run ./cmd/validate_step2_liquidation --symbol BTCUSDT --config ./configs/service_b.yaml

# Step 3: execution validation (safe: does NOT place orders)
go run ./cmd/validate_step3_execution --config ./configs/service_c.yaml

# Monitor redis keys / services
go run ./cmd/monitor_services --config ./configs/shared.yaml

# Compare Python vs Go Redis payloads (raw JSON comparison with ignores/normalization)
go run ./cmd/parity_check --config ./configs/shared.yaml
```

For a full list and more details, see `CONTRIBUTING.md`.

## Algorithm overview (high level)

### Service A: Direction (market structure)

- Detect swing highs/lows
- Apply manipulation-wick filter (ATR-based) to reduce stop-hunt noise
- Build LIS/LDS subsequences from swings to classify direction
- Cascade over multiple window sizes to improve robustness
- Publish direction payload to Redis (TTL-controlled)

### Service B: POI zones

- Consume direction payload from Redis
- Create POI zones (support/resistance):
  - Trending: Fibonacci retracement band between `fib_retracement_low` and `fib_retracement_high`
  - Ranged: swing-wick zones
  - Optional: FVG zones (if enabled)
- Publish zones to Redis (TTL-controlled)

### Service C: Execution patterns

- Read POI zones from Redis
- Fetch execution-timeframe candles
- Detect patterns (swing point / breakout candle / displacement entry) inside each zone
- Compute entry/SL/TP (market or limit entry depending on config)
- Place order via CoinDCX futures API and store:
  - execution payload in Redis
  - trade record in MongoDB (if enabled) for UI history

## Exchange constraints (important)

- **LIMIT order quantity cap**: CoinDCX rejects limit orders with `quantity >= 9500`. The Go service has guardrails to avoid sending invalid limit orders.
- **SL vs entry rule**:
  - For **long/buy**: SL must be **below** entry
  - For **short/sell**: SL must be **above** entry
    The Go service includes a guardrail check before calling the exchange.


# GitHub Automation

This folder contains GitHub Actions workflows and automation config for the Go scalping project.

## Workflows

- `workflows/ci.yml`: Go build/vet/test + UI lint/build + Docker image build checks
- `workflows/security.yml`: Trivy filesystem scan (uploads SARIF)

## Automation

- `dependabot.yml`: automated dependency updates (Go modules, npm UI, Docker, actions)
- `labeler.yml`: PR labels based on changed files




## Docker

This repo includes:

- `Dockerfile.backend`: builds the Go services
- `Dockerfile.frontend`: builds the Next.js UI
- `nginx.conf`: optional reverse proxy configuration

Build examples:

```bash
docker build -f Dockerfile.backend -t go-scalping-backend .
docker build -f Dockerfile.frontend -t go-scalping-frontend .
```

Run example (Service D):

```bash
docker run --rm \
  -e COINDCX_API_KEY -e COINDCX_API_SECRET \
  go-scalping-backend service_d --config /app/configs/service_d.yaml
```

## Troubleshooting

### “no symbols / nothing happens”

- Make sure `configs/shared.yaml` has symbols configured (or empty means “all”, depending on config)
- Make sure your `redis.key_prefix` is consistent across A/B/C and UI

### UI APIs not working / empty pages

- Ensure you created `src/ui/.env.local` and set the Redis/Mongo values the UI uses
- Ensure `REDIS_KEY_PREFIX` (or your equivalent UI config variable) matches `redis.key_prefix` in `configs/shared.yaml`

### Parity / timestamp mismatches

- CoinDCX candle timestamps may be milliseconds; the Go exchange client handles ms/seconds detection.
- Use `cmd/parity_check` to compare Python vs Go payloads with timestamp normalization and ignore lists.

## Contributing

See `CONTRIBUTING.md`.

## Disclaimer

This software is for educational and research purposes only. Trading cryptocurrencies involves substantial risk. Use at your own risk and start with small sizes / paper testing.
