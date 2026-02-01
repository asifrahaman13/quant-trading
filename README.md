# Go Scalping - Smart Money Concept Trading Bot

A Go implementation of the Smart Money Concept (SMC) trading algorithm for cryptocurrency futures trading on CoinDCX.

## Architecture

This is a microservices-based trading system consisting of three services:

- **Service A (Direction)**: Analyzes market structure to determine trend direction (bullish/bearish/ranged)
- **Service B (Liquidation)**: Identifies Points of Interest (POI) and Fair Value Gaps (FVG) - *Coming soon*
- **Service C (Execution)**: Executes trades based on pattern detection - *Coming soon*

## Project Structure

```
go-scalping/
├── cmd/
│   └── service_a/          # Service A entry point
│       └── main.go
├── internal/
│   ├── config/             # Configuration loading
│   │   └── config.go
│   ├── core/               # Core trading algorithms
│   │   ├── atr.go          # ATR calculation
│   │   ├── candle.go       # Candle data structures
│   │   └── swing_analysis.go # Swing detection & LIS/LDS algorithms
│   ├── exchange/           # Exchange API clients
│   │   └── coindcx.go      # CoinDCX API integration
│   ├── repository/         # Data storage
│   │   └── redis.go        # Redis repository
│   └── services/
│       └── direction/      # Service A implementation
│           └── service.go
├── pkg/
│   └── logger/             # Logging package
│       └── logger.go
├── config.yaml             # Configuration (symlinked from Python project)
├── go.mod
└── go.sum
```

## Prerequisites

- Go 1.21+
- Redis server running
- CoinDCX API credentials

## Configuration

The bot uses `config.yaml` for configuration. Key settings for Service A:

```yaml
redis:
  host: "localhost"
  port: 6379
  analysis_timeframe: "4h"           # Timeframe for analysis
  analysis_interval_seconds: 600     # Run every 10 minutes
  direction_ttl: 30000               # Direction data TTL in Redis
  direction_detection_cascade:       # Cascade configurations
    - [120, 5]                       # 120 candles, lookback 5
    - [70, 3]                        # 70 candles, lookback 3
    - [30, 3]                        # 30 candles, lookback 3
  min_swings_required: 3
  subsequence_threshold_pct: 50.0
  manipulation_filter_enabled: true

market:
  symbols:
    - BTCUSDT
    - ETHUSDT
    # ... more symbols
```

## Environment Variables

Create a `.env` file with your CoinDCX API credentials:

```
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret
```

## Building

```bash
# Build all packages
go build ./...

# Build Service A specifically
go build -o bin/service_a ./cmd/service_a
```

## Running

```bash
# Run Service A
go run ./cmd/service_a

# Or with custom config path
go run ./cmd/service_a -config /path/to/config.yaml
```

## Algorithm Overview

### Service A: Direction Determination

The direction service uses the **Swing Subsequence Algorithm** to classify market direction:

1. **Swing Point Detection**: Identifies swing highs and lows in the price data
2. **LIS/LDS Analysis**: Finds Longest Increasing/Decreasing Subsequences
3. **Direction Classification**:
   - **BULLISH**: LIS(highs) ≥ threshold AND LIS(lows) ≥ threshold
   - **BEARISH**: LDS(highs) ≥ threshold AND LDS(lows) ≥ threshold
   - **RANGED**: Otherwise

4. **Cascade Detection**: Tries multiple timeframe windows to find clear trends
5. **Manipulation Filter**: Ignores extreme wicks from stop hunts

### Key Features

- **Cascade Detection**: Tries multiple lookback windows (120→70→30 candles)
- **Manipulation Candle Filter**: Uses body instead of wicks for abnormal candles
- **Tiebreaker Logic**: Uses first-to-last delta when both bullish/bearish patterns match
- **Swing Filtering**: Applies direction-specific criteria to filter swing points

## License

Private - All rights reserved
