# Quant Trading System

A Go-based **quantitative trading engine** for cryptocurrency futures, featuring multi-timeframe analysis, CHOCH confirmation, BOS chain detection, and dynamic trade management. Supports multiple exchanges with a modular architecture.

## Strategy Overview

**Higher Timeframe Analysis → Mid Timeframe Pattern Detection → Lower Timeframe Execution**

```
Direction Service (HTF) → Liquidation Service (HTF) → Watchlist Service (MTF) → Execution Service (LTF)
        ↓                           ↓                           ↓                         ↓
   Market Structure            Liquidity Zones            CHOCH Detection           LTF Confirmation
   (Bullish/Bearish)          (Support/Resistance)       (BOS Chain + Internal)     + Order Execution
        ↓                           ↓                           ↓                         ↓
   Swing Analysis              Liquidity Targets          POI Zone Creation         Market Orders
                              (TP Targets)               (Entry Zones)
```

### Core Services

| Service | Timeframe | Purpose |
|---------|-----------|---------|
| **Direction** | HTF (4H) | Market structure analysis, swing detection, trend direction |
| **Liquidation** | HTF (4H) | Liquidity zone identification, support/resistance levels |
| **Watchlist** | MTF (1H) | CHOCH detection with BOS chain, internal levels, POI zones |
| **Execution** | LTF (5M) | LTF CHOCH confirmation, order execution |
| **Order Manager** | - | Position management, CHOCH-based exits, partial profits |
| **Web Server** | - | Dashboard, charts, API endpoints |

---

## Market Structure Algorithm

### CHOCH Detection (Change of Character)

The system uses a **BOS (Break of Structure) chain** algorithm:

1. **Find Starting Point**: Highest high (bearish) or lowest low (bullish) in the analysis window
2. **Build BOS Chain**: Track structure breaks where candle **CLOSES** beyond previous BOS level
3. **Calculate Internal Levels**: Find the extreme point between consecutive BOS (retracement)
4. **Validate Internal Levels**: Check 50% retracement requirement between BOS pairs
5. **Detect CHOCH**: When price **CLOSES** beyond the internal level

```
Bearish Market (Looking for Short):
  - BOS chain tracks HIGHER HIGHS (bullish retracement)
  - Internal levels are LOWS between BOS
  - CHOCH = price closes BELOW internal low

Bullish Market (Looking for Long):
  - BOS chain tracks LOWER LOWS (bearish retracement)
  - Internal levels are HIGHS between BOS
  - CHOCH = price closes ABOVE internal high
```

### Zone Touch Validation

CHOCH is only valid when the extreme swing (B1) touches the HTF liquidation zone:
- For bearish: highest point must reach resistance zone
- For bullish: lowest point must reach support zone

---

## Trading Profiles

| Profile | HTF | MTF | LTF | Hold Time |
|---------|-----|-----|-----|-----------|
| **scalping** | 5m | 1m | 1m | Minutes |
| **intraday** | 30m | 5m | 5m | Hours |
| **swing** | 4h | 1h | 5m | Days (default) |

```bash
# Set profile via environment variable
export TRADING_PROFILE=swing   # or scalping, intraday
```

---

## Quick Start

### Option 1: Docker (Recommended)

```bash
# Clone and setup
git clone <repo-url>
cd quant-trading

# Create .env file
cat > .env << EOF
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret
TRADING_PROFILE=swing
EOF

# Start all services
docker compose up -d

# View logs
docker compose logs -f
```

### Option 2: Manual Setup

```bash
# Start Redis
docker run -d --name redis -p 6379:6379 redis:alpine

# Run services (in separate terminals)
make direction      # Direction Service (HTF analysis)
make liquidation    # Liquidation Service (zone detection)
make watchlist      # Watchlist Service (CHOCH detection)
make execution      # Execution Service (order execution)
make order-manager  # Order Manager (position management)
make server         # Web Server (http://localhost:3000)
```

### Quick Shortcuts

```bash
make dir   # Direction Service
make liq   # Liquidation Service
make wl    # Watchlist Service
make exec  # Execution Service
make om    # Order Manager
```

---

## Web Dashboard

Access the web interface at `http://localhost:3000`:

- **`/liquidation`** - Market structure overview, CHOCH filter, zone visualization
- **`/chart?symbol=BTCUSDT`** - Interactive chart with BOS/internal levels, POI zones
- **`/trades`** - Trade history and performance
- **`/docs`** - API documentation (Swagger)

---

## Architecture

```
┌─────────────────┐     ┌─────────────────┐     ┌─────────────────┐
│ Direction (HTF) │────▶│ Liquidation(HTF)│────▶│ Watchlist (MTF) │
│ Market Structure│     │ Liquidity Zones │     │ CHOCH Detection │
└─────────────────┘     └─────────────────┘     └─────────────────┘
                                                         │
                                                         ▼
┌─────────────────┐     ┌─────────────────┐     ┌─────────────────┐
│  Order Manager  │◀────│ Execution (LTF) │◀────│     Redis       │
│ Position Mgmt   │     │ Order Execution │     │  (Data Store)   │
└─────────────────┘     └─────────────────┘     └─────────────────┘
         │                       │
         └───────────┬───────────┘
                     ▼
              ┌─────────────┐
              │  Exchange   │
              │    API      │
              └─────────────┘
```

### Data Flow

1. **Direction Service**: Analyzes HTF swings → Publishes market direction to Redis
2. **Liquidation Service**: Creates HTF liquidity zones → Publishes zones to Redis
3. **Watchlist Service**: Detects MTF CHOCH patterns → Publishes POI zones to Redis
4. **Execution Service**: Confirms LTF CHOCH → Executes market orders
5. **Order Manager**: Monitors positions → CHOCH-based exits, partial profits

---

## Key Features

### Multi-Timeframe Analysis

- **HTF Context**: Market direction, liquidity zones, swing structure
- **MTF Pattern Detection**: CHOCH with BOS chain, internal level validation
- **LTF Execution**: Precise entry confirmation, tight stop losses

### Advanced CHOCH Detection

- **BOS Chain Building**: Close-based structure breaks (not wick-based)
- **Internal Level Validation**: 50% retracement requirement
- **Zone Touch Validation**: CHOCH must touch HTF liquidity zone
- **Max Age Filter**: Reject stale CHOCH patterns

### Dynamic Trade Management

- **CHOCH-Based Exits**: Exit when favorable structure breaks
- **Tiered Activation**: Different thresholds based on SL distance
- **Dual Activation Conditions**:
  - R:R based: `activation_sl_multiple` (e.g., 1.5x SL profit)
  - Raw % based: `min_profit_pct` (e.g., 1.5% move)
- **Partial Profit Taking**: Lock in profits at configurable levels
- **Max TP Payout**: Close position at maximum profit threshold

### Real-Time Visualization

- **BOS Levels**: Marked on chart with direction indicators
- **Internal Levels**: Valid/invalid status with color coding
- **POI Zones**: Entry zones from CHOCH detection
- **Liquidity Targets**: HTF swing points for TP

---

## Configuration

### Order Manager Tiers (`configs/*/service_order_manager.yaml`)

```yaml
trailing_sl:
  sl_tiers:
    # Tier 1: Very tight SL (< 0.5%)
    - max_sl_distance_pct: 0.5
      activation_sl_multiple: 2.0   # Activate after 2× SL profit
      min_profit_pct: 1.0           # AND minimum 1% price move
      max_tp_payout: 4.0            # Close at 4% profit max

    # Tier 2: Tight SL (0.5% - 0.8%)
    - max_sl_distance_pct: 0.8
      activation_sl_multiple: 1.6
      min_profit_pct: 1.0
      max_tp_payout: 4.0

    # ... more tiers
```

### CHOCH Settings (`configs/*/service_watchlist.yaml`)

```yaml
strategy:
  strategy_execution:
    choch_timeframe: "1h"              # CHOCH detection timeframe
    choch_analysis_candles: 2000       # Candles to analyze
    choch_swing_lookback: 5            # Swing validation lookback
    choch_max_age_candles: 370         # Max age for valid CHOCH
    choch_require_liquidation_zone_touch: true  # Zone touch required
    choch_poi_zone_fib_level: 0.618    # POI zone fib level
```

### Risk Management (`configs/*/shared.yaml`)

```yaml
risk_management:
  min_risk_reward_ratio: 3.0    # Minimum R:R required
  max_sl_distance_pct: 7.0      # Maximum SL distance
  min_sl_distance_pct: 0.2      # Minimum SL distance
  max_tp_multiplier: 5.5        # Max TP = 5.5× SL distance
  max_tp_raw_pct: 5.5           # Max TP = 5.5% (whichever is higher)
```

### Redis TTL Strategy

All services use **TTL = 2× cycle interval** to ensure data freshness:

| Service | Scalping | Intraday | Swing |
|---------|----------|----------|-------|
| **Direction** | 120s (2×60s) | 600s (2×300s) | 1200s (2×600s) |
| **Liquidation** | 120s (2×60s) | 600s (2×300s) | 1200s (2×600s) |
| **Watchlist** | 120s (2×60s) | 60s (2×30s) | 360s (2×180s) |
| **Execution VP** | Dynamic (2× watcher interval) | | |

---

## Repository Structure

```
quant-trading/
├── configs/                         # Profile-based configuration
│   ├── scalping/                    # Scalping profile configs
│   ├── intraday/                    # Intraday profile configs
│   └── swing/                       # Swing profile configs (default)
│       ├── shared.yaml              # Common settings
│       ├── service_direction.yaml   # Direction service config
│       ├── service_liquidation.yaml # Liquidation service config
│       ├── service_watchlist.yaml   # Watchlist service config
│       ├── service_execution.yaml   # Execution service config
│       └── service_order_manager.yaml # Order manager config
├── cmd/                             # Service entrypoints
│   ├── service_direction/           # Direction Service
│   ├── service_liquidation/         # Liquidation Service
│   ├── service_watchlist/           # Watchlist Service
│   ├── service_execution/           # Execution Service
│   └── service_order_manager/       # Order Manager Service
├── server/                          # Web server
│   ├── handlers/                    # API handlers
│   ├── static/                      # Frontend assets (HTML, JS, CSS)
│   └── routes/                      # API routes
├── internal/                        # Core business logic
│   ├── core/                        # Trading algorithms
│   │   ├── choch_detection.go       # CHOCH detection (BOS chain)
│   │   ├── pattern_detection.go     # Pattern detection entry point
│   │   └── swing.go                 # Swing point detection
│   ├── services/                    # Service implementations
│   │   ├── direction/               # Direction Service
│   │   ├── liquidation/             # Liquidation Service
│   │   ├── watchlist/               # Watchlist Service
│   │   ├── execution/               # Execution Service
│   │   └── order_manager/           # Order Manager
│   ├── exchange/                    # Exchange API integrations
│   └── repository/                  # Redis data access
├── docs/                            # Documentation
├── docker/                          # Docker configuration
├── compose.yml                      # Docker Compose (production)
└── Makefile                         # Development commands
```

---

## Makefile Commands

```bash
# Services
make direction      # Run Direction Service
make liquidation    # Run Liquidation Service
make watchlist      # Run Watchlist Service
make execution      # Run Execution Service
make order-manager  # Run Order Manager
make server         # Run Web Server

# Development
make build          # Build all services
make test           # Run tests
make fmt            # Format code
make vet            # Run go vet

# Docker
make docker-up      # Start production services
make docker-dev     # Start development (hot-reload)
make docker-down    # Stop services
make docker-logs    # View logs

# Analysis
make analyze-symbol SYMBOL=BTCUSDT  # Full analysis for symbol
```

Run `make help` for all available commands.

---

## Environment Variables

```bash
# Required
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret

# Trading Profile
TRADING_PROFILE=swing   # scalping, intraday, or swing

# Trade Amounts
TRADE_AMOUNT_USDT=90         # Fixed USDT amount (0 = use percentage)
TRADE_AMOUNT_PERCENT=98      # Percentage of available balance

# Optional
REDIS_URL=localhost:6379
LOG_LEVEL=info
```

---

## Prerequisites

- **Go**: 1.26+
- **Docker**: For containerized deployment
- **Redis**: For service communication
- **Exchange Account**: With futures trading enabled

---

## Documentation

- **[Contributing Guide](CONTRIBUTING.md)**: Development setup and guidelines
- **[Multi-Exchange Architecture](docs/guides/multi-exchange.md)**: Adding new exchanges
- **[Algorithm Documentation](docs/algorithms/)**: Implementation details
- **[Trading Profiles](docs/guides/trading-profiles.md)**: Profile configurations
- **[API Documentation](http://localhost:3000/docs)**: Swagger UI (when server running)

---

## License

**PROPRIETARY SOFTWARE** - All Rights Reserved.

This software is the exclusive property of Asif R. Unauthorized copying, distribution, modification, or use of this software is strictly prohibited. See [LICENSE](LICENSE) for details.
