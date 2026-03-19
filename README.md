# Quant Trading System

A Go-based **Pure Smart Money Concept (SMC)** trading engine for cryptocurrency futures, featuring CHOCH confirmation, Fair Value Gap analysis, and HTF liquidity-based take profit targeting. Supports multiple exchanges with a modular multi-exchange architecture.

## 🚀 Pure SMC Strategy Overview

**Higher Timeframe Analysis (4H) + Lower Timeframe Execution (5M)**

```
Direction Service (4H) → Liquidation Service (4H) → Execution Service (5M)
        ↓                           ↓                              ↓
   Market Structure            POI Zones                    Pattern Detection
   (Bullish/Bearish)          (OB/FVG Zones)               (CHOCH/FVG)
        ↓                           ↓                              ↓
   HTF CHOCH Detection        Liquidity Targets            HTF Liquidity TP
                              (Swing Highs/Lows)           (Min R:R 3.0)
```

### Core SMC Components

- **Direction Service**: 4H market direction using swing structure analysis + HTF CHOCH detection
- **Liquidation Service**: 4H liquidity zone identification (Order Blocks, FVGs) + Liquidity targets for TP
- **Execution Service**: 5M SMC pattern execution with precise entries:
  - **CHOCH (Change of Character)**: Two detection algorithms - Liquidity Sweep (priority) and Structure Break
  - **Fair Value Gaps**: Gap-based entries (60% mitigation)
  - **Order Blocks**: 3-candle institutional formations (50% mitigation) [Optional]
- **Order Manager Service**: Manages stale orders + Trailing Stop Loss

---

## Trading Profiles

The system supports three trading profiles optimized for different trading styles:

| Profile | HTF | LTF | Hold Time | Use Case |
|---------|-----|-----|-----------|----------|
| **scalping** | 5m | 1m | Minutes | Quick trades, tight stops |
| **intraday** | 30m | 5m | Hours | Day trading |
| **swing** | 4h | 15m | Days | Position trading (default) |

```bash
# Set profile via environment variable
export TRADING_PROFILE=scalping   # or intraday, swing

# Or in .env file
TRADING_PROFILE=swing
```

See [Trading Profiles Documentation](docs/guides/trading-profiles.md) for detailed configuration.

---

## Quick Start

### Option 1: Docker (Recommended)

The easiest way to run all services:

```bash
# Clone and setup
git clone <repo-url>
cd quant-trading

# Create .env file with your API credentials
cat > .env << EOF
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret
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
make direction      # Direction Service
make liquidation    # Liquidation Service
make execution      # Execution Service
make order-manager  # Order Manager Service
```

### Quick Shortcuts

```bash
make dir   # Direction Service
make liq   # Liquidation Service
make exec  # Execution Service
make om    # Order Manager
```

---

## Architecture

```
Direction Service (4H) ──→ Liquidation Service (4H) ──→ Execution Service (5M)
         │                              │                           │
   Swing Structure                Fib Retracements             CHOCH + OB + FVG
   Analysis (50 candles)          POI Zone Creation            Pattern Detection
         │                              │                           │
         └──────────────────────────────┼───────────────────────────┘
                                        │
                                      Redis
                                        │
                        Execution Service ──→ Exchange API (Order Execution)

Optional: Order Manager Service ──→ Exchange (Cleanup stale orders)
```

### Data Flow

1. **Direction Service**: Analyzes 4H swings → Publishes market direction to Redis
2. **Liquidation Service**: Creates 4H liquidity zones → Publishes POI zones to Redis
3. **Execution Service**: Monitors zones + detects 5M SMC patterns → Executes trades

---

## Key Features

### ✅ **Multi-Exchange Support**

- Modular architecture supporting multiple exchanges in parallel
- Currently supports CoinDCX with easy extension for Binance, etc.
- Exchange-specific Redis key isolation
- See [Multi-Exchange Documentation](docs/multi-exchange.md)

### ✅ **Pure SMC Implementation**

- **4H Context**: Higher timeframe bias, HTF CHOCH detection, and institutional liquidity zones
- **5M Precision**: Lower timeframe structure changes and precise entries
- **60% FVG Mitigation**: True SMC entries at Fair Value Gap optimal levels
- **HTF Liquidity TP**: Take profit at previous swing highs/lows (liquidity targets)
- **Minimum R:R Enforcement**: Trades skipped if R:R < 3.0 (configurable)

### ✅ **Advanced Pattern Detection**

- **CHOCH Confirmation**: Two algorithms in priority order:
  - **Liquidity Sweep (Priority)**: Detects when price sweeps above/below BOS with wick rejection
  - **Structure Break (Fallback)**: External level break between same-type swing points
- **Fair Value Gap Analysis**: 3-candle gap structures with ATR validation (70% ATR minimum)
- **Order Block Recognition**: 3+ candle formations with displacement validation [Optional]
- **Zone Overlap Validation**: Configurable pattern-zone intersection requirements

### ✅ **Docker Support**

- Full Docker Compose setup for all services
- Development mode with hot-reload
- Easy deployment and scaling

---

## Repository Structure

```
quant-trading/
├── configs/                         # Split YAML configuration
│   ├── shared.yaml                  # Common settings & TP multipliers
│   ├── service_direction.yaml       # Direction analysis config  
│   ├── service_liquidation.yaml     # Liquidation zone config
│   ├── service_execution.yaml       # Execution config
│   └── service_order_manager.yaml   # Order management config
├── cmd/                             # Service entrypoints & CLI tools
│   ├── service_direction/           # Direction Service
│   ├── service_liquidation/         # Liquidation Service  
│   ├── service_execution/           # Execution Service
│   ├── service_order_manager/       # Order Manager Service
│   ├── validate_step1_direction/    # Direction validation tool
│   ├── validate_step2_liquidation/  # Zone validation tool
│   └── validate_step3_execution/    # Pattern validation tool
├── internal/                        # Core business logic
│   ├── config/                      # Configuration loading & merging
│   ├── core/                        # SMC algorithms (CHOCH, OB, FVG, swings)
│   ├── exchange/                    # Exchange API integrations
│   ├── interfaces/                  # Centralized interfaces
│   ├── multiexchange/               # Multi-exchange orchestration
│   ├── repository/                  # Redis data access
│   └── services/                    # Service implementations
│       ├── direction/               # Direction Service implementation
│       ├── liquidation/             # Liquidation Service implementation  
│       ├── execution/               # Execution Service implementation
│       └── order_manager/           # Order Manager implementation
├── docker/                          # Docker configuration files
├── docs/                            # Documentation
│   ├── multi-exchange.md            # Multi-exchange architecture guide
│   └── pure-smc-algorithm.md        # Algorithm documentation
├── compose.yml                      # Docker Compose (production)
├── compose.dev.yml                  # Docker Compose (development)
├── Makefile                         # Development commands
└── CONTRIBUTING.md                  # Development guide
```

---

## Docker Commands

### Production

```bash
# Start all services (production)
docker compose up -d

# Build and start
docker compose up -d --build

# View logs
docker compose logs -f

# Stop all services
docker compose down
```

### Development (Hot Reload)

```bash
# Start development environment
docker compose -f compose.dev.yml up -d

# Build and start
docker compose -f compose.dev.yml up -d --build

# View logs
docker compose -f compose.dev.yml logs -f

# Stop development services
docker compose -f compose.dev.yml down
```

### Makefile Shortcuts

```bash
make docker-up       # Start production
make docker-dev      # Start development
make docker-down     # Stop production
make docker-dev-down # Stop development
make docker-logs     # Production logs
make docker-dev-logs # Development logs
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for complete Docker documentation.

---

## Makefile Commands

```bash
# Services
make direction      # Run Direction Service
make liquidation    # Run Liquidation Service
make execution      # Run Execution Service
make order-manager  # Run Order Manager

# Development
make build          # Build all services
make test           # Run tests
make fmt            # Format code
make deps           # Install dependencies

# Profiling
make profile        # Collect CPU, heap, goroutine profiles
make profile-cpu    # CPU profile (DURATION=30)
make profile-heap   # Memory/heap profile
make profile-view   # View profile in browser (TYPE=cpu|heap)

# Docker
make docker-up       # Start production services
make docker-dev      # Start development services (hot-reload)
make docker-down     # Stop production services
make docker-dev-down # Stop development services
make docker-logs     # View production logs

# Validation
make validate-direction SYMBOL=BTCUSDT
make validate-liquidation SYMBOL=BTCUSDT
make analyze-symbol SYMBOL=BTCUSDT
```

Run `make help` for all available commands.

---

## Configuration

### Core Settings (`configs/service_execution.yaml`)

```yaml
strategy:
  smart_money_execution:
    # Pattern Detection
    choch_enabled: true                    # Enable CHOCH confirmation  
    fvg_enabled: true                      # Enable Fair Value Gap detection
    order_block_enabled: false             # Order Block detection [disabled]
  
    # Execution
    execution_timeframe: "5m"              # SMC pattern timeframe
    order_type: "limit"                    # "limit" (precise) or "market" (fast)
  
    # Risk Management
    sl_type: "behind_candle"               # "behind_candle" or "liquidity_zone"
    sl_buffer_percent: 0.002               # 0.2% buffer beyond swing point
    # trade_amount_usdt & trade_amount_percent are set via env vars (TRADE_AMOUNT_USDT, TRADE_AMOUNT_PERCENT)
```

### Risk Management (`configs/shared.yaml`)

```yaml
risk_management:
  # HTF Liquidity-Based TP
  min_risk_reward_ratio: 3.0    # Minimum R:R required (skip if below)
  max_sl_distance_pct: 7.0      # Maximum SL distance (skip if exceeded)
  min_sl_distance_pct: 0.2      # Minimum SL distance (skip noise trades)
  max_tp_distance_pct: 20.0     # Maximum TP distance (skip if no target)
```

### FVG Settings (`configs/service_execution.yaml`)

```yaml
strategy:
  smart_money_execution:
    fvg_enabled: true
    fvg_entry_level_pct: 0.60              # 60% mitigation into FVG
    fvg_min_gap_atr_pct: 0.70              # Minimum gap size (70% of ATR)
    fvg_require_liquidation_zone_touch: false  # Zone overlap not required
```

**Note**: ALL valid FVGs are published to Redis. The execution service monitors all zones and enters when price reacts to any of them.

---

## Prerequisites

- **Go**: `go 1.26+` (see `go.mod`)
- **Docker**: For containerized deployment
- **Redis**: For service communication and trade data persistence
- **Exchange Account**: With futures trading enabled

---

## Environment Variables

Create a `.env` file in the project root:

```bash
# Required
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret

# Trade Amounts
TRADE_AMOUNT_USDT=90         # Fixed USDT amount (0 = use percentage)
TRADE_AMOUNT_PERCENT=98      # Percentage of available balance (0-100)

# Optional: Additional exchanges
BINANCE_API_KEY=your_binance_key
BINANCE_API_SECRET=your_binance_secret
```

---

## Documentation

- **📖 [Contributing Guide](CONTRIBUTING.md)**: Development setup, commands, and Docker usage
- **🔄 [Multi-Exchange Architecture](docs/multi-exchange.md)**: Adding new exchanges
- **📖 [Algorithm Documentation](docs/algorithm.md)**: Detailed SMC implementation with HTF liquidity TP
- **🏗️ [Architecture Overview](docs/architecture.md)**: System architecture and components
- **⚙️ [Configuration Reference](configs/)**: All configuration options
- **📊 [Performance Profiling](docs/guides/profiling.md)**: CPU, memory, and goroutine profiling
- **🎯 [Trading Profiles](docs/guides/trading-profiles.md)**: Scalping, intraday, and swing configurations

---

## Support

For questions about SMC concepts, algorithm implementation, or system configuration, please refer to the documentation or create an issue with specific details about your use case.
