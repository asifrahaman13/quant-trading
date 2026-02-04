# Contributing to Go Scalping (Smart Money Concept)

This guide explains how to set up your environment, run the Go services (A/B/C), and run the Go “scripts” (CLI tools under `cmd/`), similar to the Python project.

## Prerequisites

- **Go 1.21+**
- **Redis** (required)
- **MongoDB** (optional; used for trade persistence by Service C when enabled)
- **CoinDCX API credentials** in a `.env` file (required for live API calls)

## Repo layout (Go)

- `configs/shared.yaml`: shared config (redis, exchange base url, logging, market symbols, risk, mongodb, etc.)
- `configs/service_a.yaml`: Service A overrides
- `configs/service_b.yaml`: Service B overrides
- `configs/service_c.yaml`: Service C overrides
- `cmd/service_a`: Go Service A binary entry
- `cmd/service_b`: Go Service B binary entry
- `cmd/service_c`: Go Service C binary entry
- `cmd/*`: Go CLI tools (the “scripts”)

### Config merging behavior

When you pass `--config configs/service_*.yaml`, the loader automatically deep-merges **`configs/shared.yaml` + that service file** (if `shared.yaml` exists next to it).

## Environment variables

Create a `.env` file (same keys as Python):

```bash
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret
```

Optional (if you use them in your config):

```bash
# If redis has password
REDIS_PASSWORD=...
```

Most commands accept:

- `--env /path/to/.env` (optional; default loader also tries common locations)
- `--config /path/to/config.yaml`

## Start dependencies

### Redis

```bash
redis-cli ping
```

### MongoDB (optional)

If enabled in `configs/shared.yaml`:

```bash
mongosh --eval 'db.runCommand({ ping: 1 })'
```

## Building

From `go-scalping/`:

```bash
go build ./...
```

To build binaries:

```bash
mkdir -p bin
go build -o bin/service_a ./cmd/service_a
go build -o bin/service_b ./cmd/service_b
go build -o bin/service_c ./cmd/service_c
go build -o bin/chart_server ./cmd/chart_server
```

## Running the Go services (A/B/C)

Run them in order (A → B → C), because B depends on A’s Redis output, and C depends on B’s Redis output.

### Service A (Direction)

```bash
go run ./cmd/service_a --config ./configs/service_a.yaml
```

### Service B (Liquidation / POI zones)

```bash
go run ./cmd/service_b --config ./configs/service_b.yaml
```

### Service C (Execution)

**Warning:** Service C can place orders if configured to do so.

```bash
go run ./cmd/service_c --config ./configs/service_c.yaml
```

Service C also supports:

```bash
go run ./cmd/service_c --config ./configs/service_c.yaml --interval 60
```

### Chart Server (Frontend API)

The chart server provides candle data API for the frontend chart interface:

```bash
go run ./cmd/chart_server
```

Or using the binary:

```bash
go build -o bin/chart_server ./cmd/chart_server
./bin/chart_server
```

The chart server runs on port `:8081` and provides:
- `GET /api/candles/{symbol}?limit=70&timeframe=4h` - Fetch candle data with optional liquidation zones
- `PUT /api/zones/{symbol}` - Save/update liquidation zones for interactive chart editing
- Supports timeframes: `1h`, `4h`, `1d`
- Configurable candle count (10-500)
- CORS enabled for frontend access
- Redis integration for zone persistence (24-hour TTL)

**Note:** The chart server is required for the frontend chart functionality in both the directions and liquidation pages.

## Logs

By default logs go into:

- `logs/service_a_direction.log`
- `logs/service_b_liquidation.log`
- `logs/service_c_execution.log`

## Go “scripts” (CLI tools under `cmd/`)

These commands are the Go equivalents of the Python `scripts/` folder.

### Config inspection

```bash
go run ./cmd/check_service_config --config ./configs/shared.yaml
```

### Direction utility

```bash
go run ./cmd/get_symbol_direction --symbol BTCUSDT --config ./configs/service_a.yaml
go run ./cmd/get_symbol_direction --symbol BTCUSDT --config ./configs/service_a.yaml --no-redis
```

### Show SL/TP levels (no orders)

```bash
go run ./cmd/show_sl_tp_levels --symbol BTCUSDT --direction long --config ./configs/service_c.yaml
```

### Monitor services (Redis keys/status)

```bash
go run ./cmd/monitor_services --config ./configs/shared.yaml
go run ./cmd/monitor_services --config ./configs/shared.yaml --continuous
go run ./cmd/monitor_services --config ./configs/shared.yaml --symbol BTCUSDT
```

### Validation tools (Step 1/2/3)

```bash
go run ./cmd/validate_step1_direction --symbol BTCUSDT --config ./configs/service_a.yaml
go run ./cmd/validate_step2_liquidation --symbol BTCUSDT --config ./configs/service_b.yaml
go run ./cmd/validate_step3_execution --config ./configs/service_c.yaml
```

`validate_step3_execution` is a **safe validator**: it reads zones from Redis and checks patterns, but **does not place orders**.

### Test direction across symbols

```bash
go run ./cmd/test_direction_poi_system --config ./configs/service_a.yaml --quick
```

### Market precision dump

Writes `markets_details.json` (useful for precision/rounding checks):

```bash
go run ./cmd/market_precision --config ./configs/shared.yaml --out markets_details.json
```

### Parity check (Python ↔ Go Redis payloads)

If you’re running both Python services and Go services against the same Redis:

```bash
go run ./cmd/parity_check --config ./configs/shared.yaml
```

### Backtest-style scanner (safe)

This tool reuses Service A/B logic and checks if a pattern is detectable on recent candles. It **does not place orders**.

```bash
go run ./cmd/backtest_simple --config ./configs/service_c.yaml --exec-tf 15m
```

## Code style / quality

### Code Formatting

Before committing code, always run the Go formatter to ensure consistent code style:

```bash
# Format all Go files in the project (recommended)
go fmt ./...

# Alternative: Use gofmt directly
gofmt -w .
```

### Check Formatting (Without Changing Files)

To see which files need formatting without modifying them:

```bash
gofmt -l .
```

### Quality Checks

Run these commands to ensure code quality (same as CI pipeline):

```bash
# Format code
go fmt ./...

# Check for potential issues
go vet ./...

# Run tests
go test ./...

# Verify build
go build ./...
```

### Pre-commit Checklist

Before pushing code, run:

```bash
# One-liner quality check
go fmt ./... && go vet ./... && go test ./... && go build ./...
```

### IDE Integration

Most Go IDEs can be configured to automatically run `go fmt` on file save. This is highly recommended to maintain consistent formatting.

## Troubleshooting

### “config not found”

Always run with an explicit config:

```bash
go run ./cmd/service_a --config ./configs/service_a.yaml
```

### “API credentials not found”

Make sure `.env` exists and has:

```bash
COINDCX_API_KEY=...
COINDCX_API_SECRET=...
```

### Redis data missing

Verify Redis is reachable and the key prefix matches your config:

```bash
redis-cli KEYS "smc:direction:*"
redis-cli KEYS "smc:liquidation:*"
redis-cli KEYS "smc:execution:*"
```
