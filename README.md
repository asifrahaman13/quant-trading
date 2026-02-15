# Pure SMC Trading System v3.0

A Go-based **Pure Smart Money Concept (SMC)** trading system for cryptocurrency futures, featuring CHOCH confirmation, Order Block detection, Fair Value Gap analysis, and precise 50% mitigation entries. Supports multiple exchanges with a modular multi-exchange architecture.

## 🚀 Pure SMC Strategy Overview

**Higher Timeframe Analysis (4H) + Lower Timeframe Execution (5M)**

```
Direction Service (4H) → Liquidation Service (4H) → Execution Service (5M)
        ↓                           ↓                              ↓
   Market Structure            POI Zones                    Pattern Detection
   (Bullish/Bearish)          (Support/Resistance)         (CHOCH/OB/FVG)
```

### Core SMC Components

- **Direction Service**: 4H market direction using swing structure analysis
- **Liquidation Service**: 4H liquidity zone identification (Fibonacci-based POIs) 
- **Execution Service**: 5M SMC pattern execution with precise entries:
  - **CHOCH (Change of Character)**: Structure change confirmation
  - **Order Blocks**: 3-candle institutional formations (50% mitigation)
  - **Fair Value Gaps**: Gap-based entries (50% mitigation)
- **Order Manager Service**: Manages and cleans up stale orders
- **API Server**: Provides chart data and API endpoints
- **Next.js UI**: Real-time monitoring of directions, zones, patterns, and trades

---

## Quick Start

### Option 1: Docker (Recommended)

The easiest way to run all services:

```bash
# Clone and setup
git clone <repo-url>
cd go-scalping

# Create .env file with your API credentials
cat > .env << EOF
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret
EOF

# Start all services
docker compose up -d

# View logs
docker compose logs -f

# Access the UI
open http://localhost:3000
```

### Option 2: Manual Setup

```bash
# Start Redis & MongoDB
docker run -d --name redis -p 6379:6379 redis:alpine
docker run -d --name mongo -p 27017:27017 mongo:latest

# Run services (in separate terminals)
make direction      # Direction Service
make liquidation    # Liquidation Service
make execution      # Execution Service
make server         # API Server
make ui             # Next.js UI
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
Execution Service ──→ MongoDB (Signals & Trades) ──→ Next.js UI (Real-time Monitoring)
         │
         └──→ Exchange API (Order Execution)

Optional: Order Manager Service ──→ Exchange (Cleanup stale orders)
```

### Data Flow
1. **Direction Service**: Analyzes 4H swings → Publishes market direction to Redis
2. **Liquidation Service**: Creates 4H liquidity zones → Publishes POI zones to Redis  
3. **Execution Service**: Monitors zones + detects 5M SMC patterns → Executes trades → Stores in MongoDB
4. **UI**: Reads Redis + MongoDB → Displays real-time directions, zones, patterns, trades

---

## Key Features

### ✅ **Multi-Exchange Support**
- Modular architecture supporting multiple exchanges in parallel
- Currently supports CoinDCX with easy extension for Binance, etc.
- Exchange-specific Redis key isolation
- See [Multi-Exchange Documentation](docs/multi-exchange.md)

### ✅ **Pure SMC Implementation**
- **4H Context**: Higher timeframe bias and institutional liquidity zones
- **5M Precision**: Lower timeframe structure changes and precise entries  
- **50% Mitigation**: True SMC entries at Order Block and FVG midpoints
- **Adaptive TP**: Risk-adjusted take profits (4.0x R:R default)

### ✅ **Advanced Pattern Detection**
- **CHOCH Confirmation**: Structure change alignment with higher timeframe
- **Order Block Recognition**: 3+ candle formations with displacement validation
- **Fair Value Gap Analysis**: 3-candle gap structures with ATR validation
- **Zone Overlap Validation**: Patterns must intersect with 4H liquidity zones

### ✅ **Docker Support**
- Full Docker Compose setup for all services
- Development mode with hot-reload
- Easy deployment and scaling

---

## Repository Structure

```
go-scalping/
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
├── server/                          # API Server (charts & data)
│   ├── handlers/                    # HTTP handlers
│   ├── repository/                  # Data access layer
│   ├── server/                      # Server setup
│   └── models/                      # Data models
├── internal/                        # Core business logic
│   ├── config/                      # Configuration loading & merging
│   ├── core/                        # SMC algorithms (CHOCH, OB, FVG, swings)
│   ├── exchange/                    # Exchange API integrations
│   ├── interfaces/                  # Centralized interfaces
│   ├── multiexchange/               # Multi-exchange orchestration
│   ├── repository/                  # Redis & MongoDB data access
│   └── services/                    # Service implementations
│       ├── direction/               # Direction Service implementation
│       ├── liquidation/             # Liquidation Service implementation  
│       ├── execution/               # Execution Service implementation
│       └── order_manager/           # Order Manager implementation
├── ui/                              # Next.js dashboard (App Router)
│   ├── app/
│   │   ├── directions/              # Market direction monitoring
│   │   ├── liquidation/             # Liquidity zone visualization
│   │   ├── signals/                 # SMC pattern signals
│   │   └── trades/                  # Trade execution monitoring
│   └── components/                  # Reusable UI components
├── docker/                          # Docker configuration files
├── docs/                            # Documentation
│   ├── multi-exchange.md            # Multi-exchange architecture guide
│   └── pure-smc-algorithm.md        # Algorithm documentation
├── compose.yml                      # Docker Compose configuration
├── Makefile                         # Development commands
└── CONTRIBUTING.md                  # Development guide
```

---

## Docker Commands

```bash
# Start all services
docker compose up -d

# Build and start
docker compose up -d --build

# View logs
docker compose logs -f
docker compose logs -f direction
docker compose logs -f execution

# Stop all services
docker compose down

# Individual services
docker compose up -d redis mongodb direction
docker compose up -d redis mongodb liquidation
docker compose up -d redis mongodb execution server ui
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
make server         # Run API Server
make ui             # Run Next.js UI

# Development
make build          # Build all services
make test           # Run tests
make fmt            # Format code
make deps           # Install dependencies

# Docker
make docker-up      # Start all Docker services
make docker-down    # Stop all Docker services
make docker-logs    # View Docker logs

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
    choch_as_direct_entry: false           # Use CHOCH for entry vs confirmation
    order_block_enabled: true              # Enable Order Block detection
    fvg_enabled: true                      # Enable Fair Value Gap detection
    
    # Execution
    execution_timeframe: "15m"             # SMC pattern timeframe
    order_type: "limit"                    # "limit" (precise) or "market" (fast)
    
    # Risk Management  
    sl_type: "liquidity_zone"              # "liquidity_zone" or "behind_candle"
    trade_amount_usdt: 10.0                # Fixed position size
    max_sl_distance_pct_cap: 7.0           # Risk cap
```

### TP Multipliers (`configs/shared.yaml`)

```yaml
risk_management:
  tp_multiplier_bullish: 4.0    # 4:1 R:R
  tp_multiplier_bearish: 4.0    # 4:1 R:R
  tp_multiplier_ranged: 4.0     # 4:1 R:R

  tp_multiplier_by_pattern:
    choch:
      enabled: true
      default_multiplier: 4.0
    order_block:
      enabled: true  
      default_multiplier: 4.0
    fvg:
      enabled: true
      default_multiplier: 4.0
```

---

## Prerequisites

- **Go**: `go 1.24+` (see `go.mod`)
- **Node.js**: `v18+` (for Next.js UI)  
- **Docker**: For containerized deployment
- **Redis**: For service communication
- **MongoDB**: For trade data persistence
- **Exchange Account**: With futures trading enabled

---

## Environment Variables

Create a `.env` file in the project root:

```bash
# Required
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret

# Optional: Additional exchanges
BINANCE_API_KEY=your_binance_key
BINANCE_API_SECRET=your_binance_secret
```

---

## Monitoring

Access the Next.js dashboard:

- **Directions**: http://localhost:3000/directions
- **Liquidity Zones**: http://localhost:3000/liquidation  
- **SMC Patterns**: http://localhost:3000/signals
- **Live Trades**: http://localhost:3000/trades
- **Analytics**: http://localhost:3000/analytics

API Server: http://localhost:4000

### API Documentation

The server exposes documentation at:

- **Documentation Index**: http://localhost:4000/api/docs
- **README**: http://localhost:4000/api/docs/readme
- **Contributing Guide**: http://localhost:4000/api/docs/contributing
- **Multi-Exchange Guide**: http://localhost:4000/api/docs/multi-exchange
- **JSON List**: http://localhost:4000/api/docs.json

Add `?format=raw` to get raw markdown instead of HTML.

---

## Documentation

- **📖 [Contributing Guide](CONTRIBUTING.md)**: Development setup, commands, and Docker usage
- **🔄 [Multi-Exchange Architecture](docs/multi-exchange.md)**: Adding new exchanges
- **📖 [Algorithm Documentation](docs/pure-smc-algorithm.md)**: Detailed SMC implementation
- **⚙️ [Configuration Reference](configs/)**: All configuration options

---

## Support

For questions about SMC concepts, algorithm implementation, or system configuration, please refer to the documentation or create an issue with specific details about your use case.
