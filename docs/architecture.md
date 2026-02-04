# Service Architecture (Go)

This document describes the **Go** architecture of the Smart Money Concept (SMC) trading system in this repository (`go-scalping/`).

The system is intentionally split into services that communicate through **Redis**, with optional **MongoDB** persistence for trade history (used by the UI).

---

## Design principles (as implemented in Go)

1. **Separation of concerns**
   - `internal/services/*`: orchestration (fetch, analyze, publish/execute)
   - `internal/core/*`: pure algorithms (swings, BOS, FVG, patterns)
   - `internal/exchange/*`: CoinDCX HTTP + signing + precision/rounding
   - `internal/repository/*`: Redis + MongoDB storage

2. **Config-driven behavior**
   - All runtime behavior is controlled via YAML configs under `configs/`.
   - **Deep-merge** behavior: `configs/shared.yaml` + `configs/service_*.yaml` are merged automatically by the config loader.

3. **Explicit logging / observability**
   - Services log cycle summaries, publishing steps, and pattern rejection reasons.
   - Logs are written to `logs/` with rotation.

4. **Reusing production code in “scripts”**
   - Go equivalents of Python `scripts/` live under `cmd/`.
   - Validators call the same core/service logic (no duplicated implementations).

## 🚀 Enhanced Architecture v2.0 

**NEW**: The system now includes adaptive market structure detection and dynamic zone management for improved responsiveness to market changes.

### Structure Change Detection (Service A Enhancement)

**Real-Time Structure Monitoring**: Tracks previous directions and monitors for significant structure breaks that indicate potential market character changes.

**Enhanced Direction Detection Flow**:
```
1. Structure Break Detection (Priority)
   └── Monitor swing levels for significant breaks (>0.3%)
   └── If break detected → Enter transition mode
   
2. Transition Mode (3 candles)  
   └── Direction: "transitioning"
   └── Confidence: Reduced by 40%
   └── Requires: 2+ cascade confirmations
   
3. Confirmation & Resolution
   └── Run cascade with stricter requirements
   └── Validate alignment with break direction
   └── Exit transition → Normal operation
```

### Adaptive Zone Management (Service B Enhancement)

**Zone Lifecycle Management**: Automatically invalidates outdated zones when market structure changes and generates new relevant zones.

**Enhanced Zone Generation**:
```
Direction Change Detection:
├── Compare current direction with stored direction
├── If changed → Invalidate previous zones
└── Generate new structure-appropriate zones

New Zone Types:
├── breakout_support/resistance: Where structure broke
├── swing_low/high_zones: Recent respected levels
├── fib_retracement_zones: Based on new structure moves
└── normal_zones: Fallback to existing logic
```

**Benefits**:
- ✅ **Adaptive Market Response**: Real-time structure break detection
- ✅ **Improved Zone Relevance**: Automatic invalidation of outdated zones  
- ✅ **Higher Success Rate**: Focus on current market structure zones
- ✅ **Enhanced Observability**: Structure change event logging

---

## High-level pipeline

```
CoinDCX Market Data (candles/ticker)
          |
          v
Service A: Direction (trend) + Structure Change Detection
  -> monitors for real-time structure breaks
  -> publishes direction payload with transition context to Redis
          |
          v
Service B: Liquidation / POI zones + Structure-Aware Zone Management  
  -> detects direction changes and invalidates previous zones
  -> generates new zones based on current market structure
  -> publishes liquidation zones payload to Redis
          |
          v
Service C: Execution
  -> detects patterns in zones and places orders
  -> saves execution payload to Redis
  -> optionally saves trade record to MongoDB (for UI history)

Service D: Order Manager
  -> periodically polls CoinDCX open futures orders
  -> cancels orders that are still open beyond a configured max age
```

---

## Service A: Direction

- **Entry point**: `cmd/service_a/main.go`
- **Service**: `internal/services/direction/service.go`
- **Core algorithms**:
  - Swings + subsequences: `internal/core/swing_analysis.go`
  - Candle utilities: `internal/core/candle.go`
  - ATR / manipulation filter: `internal/core/atr.go`
- **External integration**:
  - Candles API: `internal/exchange/coindcx.go`
  - Redis: `internal/repository/redis.go`

### Responsibilities

- Fetch N candles for each symbol (analysis timeframe).
- Detect swing highs/lows.
- Run subsequence (LIS/LDS) market structure classification.
- Run **cascade detection** (multiple windows) to get a stable direction.
- Publish to Redis with TTL so downstream services can consume.

---

## Service B: Liquidation / POI zones

- **Entry point**: `cmd/service_b/main.go`
- **Service**: `internal/services/liquidation/service.go`
- **Core algorithms**:
  - Fibonacci retracement POIs (trending): `internal/services/liquidation/service.go`
  - FVG analysis: `internal/core/fvg_analysis.go`
  - POI zone building: `internal/core/poi_zones.go`
  - Swings: `internal/core/swing_analysis.go`
- **External integration**:
  - Candles API: `internal/exchange/coindcx.go`
  - Redis: `internal/repository/redis.go`

### Responsibilities

- Read direction data from Redis (Service A output).
- Fetch candles for the same analysis timeframe.
- Build POI zones (support/resistance) with origin candle metadata:
  - **Ranged**: swing-based wick zones via `internal/core/poi_zones.go`
  - **Trending**: Fibonacci retracement band between `fib_retracement_low` and `fib_retracement_high` using swing-to-swing moves
  - Optional: FVG zones (config-driven)
- Publish liquidation zones to Redis with TTL.

---

## Service C: Execution

- **Entry point**: `cmd/service_c/main.go`
- **Service**: `internal/services/execution/service.go`
- **Core algorithms**:
  - Pattern detection: `internal/core/pattern_detection.go`
  - Candle / ATR utilities: `internal/core/candle.go`, `internal/core/atr.go`
- **External integration**:
  - Candles + ticker + order placement: `internal/exchange/coindcx.go`
  - Redis: `internal/repository/redis.go`
  - MongoDB: `internal/repository/mongodb.go` (optional)

### Responsibilities

- Read liquidation zones from Redis (Service B output).
- Fetch execution-timeframe candles.
- For each zone, try patterns (in configured order):
  - Breakout candle
  - Swing point
  - Displacement entry
- When a pattern matches:
  - compute entry (market or limit based on config)
  - compute SL/TP based on config + pattern
  - place order (CoinDCX futures API)
  - save execution payload to Redis
  - optionally save trade record to MongoDB for the UI

#### Displacement entry (recent updates)

The displacement pattern implementation supports additional filters (all config-driven), including:

- **Minimum age** of the breakout candle: `displacement_min_candles_away`
- **Minimum penetration** of the signal candle wick into the execution-zone candle: `displacement_zone_penetration_pct`
- **Optional invalidation** if the execution-zone candle body is already retraced after breakout: `displacement_rejection_enabled` + `displacement_rejection_pct`
- **Optional liquidation-zone enforcement** requiring BOTH breakout and signal candle **bodies** to overlap the liquidation zone: `displacement_require_liquidation_zone_touch`

### Guardrails

Service C includes practical guardrails for exchange constraints, such as:

- **Limit order quantity cap** (CoinDCX rejects limit orders with quantity ≥ 9500).
- **SL vs entry validation**:
  - long/buy: SL must be **below** entry
  - short/sell: SL must be **above** entry

If a limit order would be rejected due to these constraints, the service can fall back to market entry (depending on current implementation/config).

---

## Service D: Order Manager (cancel stale open orders)

- **Entry point**: `cmd/service_d/main.go`
- **Service**: `internal/services/order_manager/service.go`
- **External integration**:
  - CoinDCX authenticated orders API: `internal/exchange/coindcx.go`

### Responsibilities

- On a configurable interval (default 5 minutes):
  - fetch **open** futures orders (both buy and sell)
  - cancel any order still `open` whose `created_at` is older than `cancel_after_minutes` (default 90)

---

## Configuration loading and merging

- **Loader**: `internal/config/config.go`
- Behavior:
  - When you pass `--config configs/service_a.yaml`, the loader deep-merges:
    - `configs/shared.yaml` + `configs/service_a.yaml`
  - Same for `service_b.yaml` and `service_c.yaml`

This mirrors the split-config approach used in the Python repo.

---

## Go “scripts” (CLI tools)

All operational “scripts” live under `cmd/` and are intended to be runnable with `go run`.

Common ones:

- `cmd/validate_step1_direction`: validate Service A on a single symbol (verbose by default)
- `cmd/validate_step2_liquidation`: validate Service B zone generation on a single symbol (verbose by default)
- `cmd/validate_step3_execution`: safe Service C validator (does **not** place orders)
- `cmd/monitor_services`: check Redis keys and system status
- `cmd/parity_check`: compare Python vs Go Redis payloads
- `cmd/market_precision`: (re)generate `static/markets_details.json`

See `CONTRIBUTING.md` for full usage.

---

## UI (Next.js)

- **Location**: `src/ui`
- **API routes**: `src/ui/app/api/*`
- **Data sources**:
  - Redis (directions, liquidation zones, execution payloads)
  - MongoDB (trade history, comments/status, analytics)

### Pages

- `/analytics`: performance/balance
- `/directions`: market bias per symbol (Service A output)
- `/liquidation`: liquidation/POI zones per symbol (Service B output)
- `/trades`: trade history (MongoDB, plus derived fields for UI)

### Redis key prefix

UI and Go services must share the same Redis key prefix (see `configs/shared.yaml` → `redis.key_prefix`). If they differ, UI pages will appear empty.

The UI is designed to be run either locally (`npm run dev`) or via Docker.

---

## Docker

This repo includes:

- `Dockerfile.backend`: builds Go service binaries
- `Dockerfile.frontend`: builds the Next.js UI
- `nginx.conf`: optional proxy config

If you run the stack via Compose (if present in your environment), ensure the UI container receives the same Redis/Mongo environment variables as your services and uses the same Redis key prefix.

