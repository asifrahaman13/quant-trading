# Smart Money Concept (SMC) Algorithm (Go)

This document explains the **Go** implementation of the Smart Money Concept (SMC) pipeline in this repository (`go-scalping/`).

It mirrors the Python system’s intent (A → B → C via Redis), but all paths, code references, and runtime commands here are **Go-specific**.

---

## Table of contents

1. [Pipeline overview](#pipeline-overview)
2. [Shared data model and precision](#shared-data-model-and-precision)
3. [Service A: Direction](#service-a-direction)
4. [Service B: Liquidation / POI zones](#service-b-liquidation--poi-zones)
5. [Service C: Execution](#service-c-execution)
6. [Redis payloads](#redis-payloads)
7. [Configuration reference](#configuration-reference)
8. [Validation and tooling](#validation-and-tooling)
9. [Exchange constraints and guardrails](#exchange-constraints-and-guardrails)

---

## Pipeline overview

The system is three services communicating through Redis:

```
Service A (Direction) -> Redis -> Service B (Zones) -> Redis -> Service C (Execution)
                                                        |
                                                        +-> MongoDB (optional, for trade history)
```

- Service A and B usually run on an “analysis timeframe” (often 4h).
- Service C runs on an “execution timeframe” (often 15m) and checks POI zones for entry patterns.

---

## Shared data model and precision

### Candle model (Go)

- Candle structs live in `internal/core/candle.go` and are used across all services.
- Candle timestamps are handled as Go `time.Time`.

### CoinDCX timestamps

CoinDCX candlestick APIs may return timestamps in **milliseconds**. The Go exchange client (`internal/exchange/coindcx.go`) contains logic to interpret milliseconds vs seconds so you do not get “year 58000” style bugs.

### Price/quantity rounding

CoinDCX futures markets have symbol-specific increments:

- quantity increment (step size)
- price increment (tick size)

This repo stores a cached copy in:

- `static/markets_details.json`

and uses it during order placement to round price/qty safely:

- `internal/exchange/markets_details.go`
- `internal/exchange/rounding.go`

---

## Service A: Direction

- **Entry point**: `cmd/service_a/main.go`
- **Service**: `internal/services/direction/service.go`
- **Core**: `internal/core/swing_analysis.go`

### Goal

Classify each symbol into one of:

- `bullish`
- `bearish`
- `ranged`

### Step 1: swing detection

The swing detector identifies local extrema with a configurable lookback \(L\):

- swing high at index \(i\) if its high is greater than all highs in \([i-L, i+L]\) excluding itself
- swing low at index \(i\) if its low is lower than all lows in \([i-L, i+L]\) excluding itself

In Go:

- implementation is in `internal/core/swing_analysis.go`
- the lookback comes from the cascade config (see below)

### Step 2: manipulation candle filter (optional)

If enabled, extreme-wick candles (stop-hunts) are adjusted so swing logic uses “effective” prices.

This is controlled by config fields in `configs/service_a.yaml` (merged with `configs/shared.yaml`).

### Step 3: subsequence (LIS/LDS) trend classification

From swing highs and swing lows, we compute:

- LIS length (increasing subsequence) → “higher highs / higher lows”
- LDS length (decreasing subsequence) → “lower highs / lower lows”

Decision (conceptual):

- bullish if highs+ lows have strong LIS
- bearish if highs + lows have strong LDS
- else ranged

### Step 4: cascade detection

Instead of a single window size, Service A tries a **cascade** of windows to avoid false signals.

Example concept:

```
[[120 candles, lookback 5], [70 candles, lookback 3], [30 candles, lookback 3]]
```

The first cascade step that produces sufficient swings + a clear direction is used as the output direction payload.

### Output

Service A publishes direction data to Redis (TTL controlled).

---

## Service B: Liquidation / POI zones

- **Entry point**: `cmd/service_b/main.go`
- **Service**: `internal/services/liquidation/service.go`
- **Core**:
  - `internal/core/bos_detection.go`
  - `internal/core/fvg_analysis.go`
  - `internal/core/poi_zones.go`

### Goal

Create a list of “POI zones” (support/resistance) where Service C should look for entries.

### Inputs

- direction payload from Service A (Redis)
- analysis timeframe candles (CoinDCX)

### BOS detection (Break Of Structure)

Conceptually:

- bullish BOS: price breaks above a prior swing high
- bearish BOS: price breaks below a prior swing low

The BOS event contributes to building resistance/support zones.

### FVG detection (Fair Value Gap) (optional)

A 3-candle “gap” pattern:

- bullish FVG: candle1.low > candle3.high
- bearish FVG: candle1.high < candle3.low

FVG can be enabled/disabled in config, and zones can be filtered based on market direction.

### Output

Service B publishes liquidation/POI zones to Redis (TTL controlled), including origin candle timestamps and zone type (`support`, `resistance`, etc.).

---

## Service C: Execution

- **Entry point**: `cmd/service_c/main.go`
- **Service**: `internal/services/execution/service.go`
- **Core**: `internal/core/pattern_detection.go`

### Goal

For symbols that have POI zones:

- fetch execution-timeframe candles
- detect entry patterns inside each zone
- compute entry/SL/TP
- place orders (if enabled) and persist data

### Pattern detection order

Service C tries patterns in a configured order. In the Go implementation this is typically:

1. breakout candle
2. swing point reversal
3. displacement entry

Only the first matching pattern per zone is used.

---

### Pattern 1: Swing point reversal

**Intent**: identify a “Candle A” swing point candidate and validate “respect” rules before and after.

Key config knobs (in `configs/service_c.yaml`):

- `wick_respect_ratio` (respect level for candles **before** Candle A)
- `wick_respect_ratio_after` (respect level for candles **after** Candle A, including forming candle)
- `swing_point_confirmation_candles` (P): among next P candles, require at least one close beyond Candle A extreme

This logic is implemented in Go in `internal/core/pattern_detection.go` (swing point helpers).

Output includes:

- `PatternCandle` (signal candle)
- `SwingCandle` (candidate Candle A)
- `PatternSLPrice` for `behind_candle` SL mode

---

### Pattern 2: Breakout candle

**Intent**: detect a strong breakout candle in/near a zone and ensure its “unvisited body” isn’t invalidated by later candles.

Key config knob:

- `breakout_body_invalidation_pct`

Go implementation uses a helper in `internal/core/pattern_detection.go` to compute the “unvisited” part of the breakout candle body (after removing the part covered by the *next* candle), then checks later closed candles for invalidation.

Important behavioral note:

- the **next candle** is used only to *cut* the unvisited zone
- invalidation is checked by **later** candles (the current candle must not be the invalidator)

---

### Pattern 3: Displacement entry (current behavior)

**Intent**: detect displacement/breakout context and use the candle **before** the breakout as the “execution zone”. Entry signal comes from the **developing candle** (the most recent candle, index `-1`).

High-level steps (as implemented in Go):

1. Scan recent closed candles for displacement breakout candidates.
2. For each candidate breakout candle at index `i`, define the **execution zone** as candle `i-1`:
   - `zone_high = candle[i-1].High`
   - `zone_low = candle[i-1].Low`
3. The **signal candle** is the developing candle (`candles[len(candles)-1]`).
4. Required conditions:
   - signal overlaps the execution zone (range intersects)
   - signal has a strong wick (config-controlled)
   - bearish: signal closes below zone top
   - bullish: signal closes above zone low
5. If `sl_type=behind_candle`, SL is set behind the signal wick candle:
   - bearish: `PatternSLPrice = signal.High`
   - bullish: `PatternSLPrice = signal.Low`

This logic lives in `internal/core/pattern_detection.go` under displacement detection helpers.

---

## Redis payloads

Redis keys are namespaced using a configured prefix (example `smc_go`).

Conceptually:

- Direction (Service A): `prefix:direction:{SYMBOL}`
- Liquidation zones (Service B): `prefix:liquidation:{SYMBOL}`
- Execution (Service C): `prefix:execution:{SYMBOL}`

The exact key format is implemented in `internal/repository/redis.go`.

---

## Configuration reference

All configs are under `configs/`:

- `shared.yaml`: redis connection, exchange base URL, market symbols, logging, mongodb, risk defaults
- `service_a.yaml`: Service A overrides (timeframe, cascade, swing settings)
- `service_b.yaml`: Service B overrides (BOS/FVG settings, ranged zone settings)
- `service_c.yaml`: Service C overrides (execution timeframe, pattern settings, order settings)

The loader deep-merges `shared.yaml` with the chosen service YAML (see `internal/config/config.go`).

---

## Validation and tooling

Go equivalents of Python “scripts” live under `cmd/`.

Common usage:

```bash
go run ./cmd/validate_step1_direction --symbol BTCUSDT --config ./configs/service_a.yaml
go run ./cmd/validate_step2_liquidation --symbol BTCUSDT --config ./configs/service_b.yaml
go run ./cmd/validate_step3_execution --config ./configs/service_c.yaml
```

Other useful tools:

```bash
go run ./cmd/monitor_services --config ./configs/shared.yaml
go run ./cmd/parity_check --config ./configs/shared.yaml
go run ./cmd/market_precision --config ./configs/shared.yaml --out static/markets_details.json
```

See `CONTRIBUTING.md` for details and flags.

---

## Exchange constraints and guardrails

CoinDCX has constraints that impact execution correctness:

1. **Limit order quantity cap**
   - CoinDCX rejects limit orders when `quantity >= 9500`.
   - The Go API client enforces this in `internal/exchange/coindcx.go`.

2. **Stop loss must be on the correct side**
   - buy/long: SL must be **below** entry
   - sell/short: SL must be **above** entry

Service C includes validation/guardrails to avoid sending obviously invalid order parameters (and can fall back to market entry in some cases).

