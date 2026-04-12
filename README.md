# Quant Trading System

A high-performance **quantitative trading engine** built in Go for cryptocurrency futures trading. The system implements institutional order flow analysis with multi-timeframe confirmation, volume profile integration, and automated trade execution.

## Table of Contents

- [Overview](#overview)
- [Core Philosophy](#core-philosophy)
- [System Architecture](#system-architecture)
- [Services](#services)
- [Trading Strategy](#trading-strategy)
- [Pattern Detection](#pattern-detection)
- [Risk Management](#risk-management)
- [Configuration](#configuration)
- [Quick Start](#quick-start)
- [Web Dashboard](#web-dashboard)
- [Repository Structure](#repository-structure)
- [Documentation](#documentation)
- [License](#license)

---

## Overview

This trading system is designed around the principle that **institutional traders leave footprints** in the market through their order flow. By detecting these footprints through market structure analysis, volume profiling, and price action patterns, the system identifies high-probability trade setups.

### Key Capabilities

- **Multi-Timeframe Analysis**: Combines HTF (Higher Timeframe) context with LTF (Lower Timeframe) precision
- **Market Structure Detection**: Implements BOS (Break of Structure), CHOCH (Change of Character), and swing analysis
- **Volume Profile Integration**: Uses institutional volume data for stop loss placement and pattern confirmation
- **Pattern Recognition**: Detects FVGs (Fair Value Gaps), Order Blocks, Volume Rejection, and Liquidity Sweeps
- **Automated Execution**: Fully automated trade entry, management, and exit
- **Real-Time Visualization**: Interactive charts with pattern overlays
- **Multiple Trading Profiles**: Scalping, Intraday, and Swing configurations

---

## Core Philosophy

### Institutional Order Flow Analysis

The system focuses on **price action** and **market structure** to identify where institutional traders are likely to enter and exit positions, rather than relying on lagging indicators.

The system operates on these principles:

1. **Liquidity pools attract price**: Price tends to move toward areas where stop losses cluster
2. **Structure breaks reveal intent**: When price breaks market structure, it signals institutional direction
3. **Imbalances get filled**: Price gaps represent unfilled orders that price tends to revisit
4. **Volume concentration matters**: High volume areas act as support/resistance levels

### Multi-Timeframe Confluence

The system requires **confluence across timeframes** before entering a trade:

```
Higher Timeframe (4H)     →  Establishes market direction and key levels
  ↓
Mid Timeframe (1H)        →  Detects structure changes and entry zones
  ↓
Lower Timeframe (5M)      →  Confirms entry with LTF structure break
  ↓
Execution                 →  Places order with Volume Profile-based stop loss
```

This multi-timeframe approach filters out noise and ensures trades align with the dominant market structure.

---

## System Architecture

The system is built as a **microservices architecture** where each service has a single responsibility and communicates via Redis.

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                              TRADING PIPELINE                                │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                              │
│  ┌─────────────────┐     ┌─────────────────┐     ┌─────────────────┐       │
│  │ Direction (HTF) │────▶│ Liquidation(HTF)│────▶│ Watchlist (MTF) │       │
│  │ Market Structure│     │ Liquidity Zones │     │ Pattern Detect  │       │
│  │                 │     │ TP Targets      │     │ Entry Zones     │       │
│  └─────────────────┘     └─────────────────┘     └─────────────────┘       │
│           │                       │                       │                 │
│           ▼                       ▼                       ▼                 │
│  ┌─────────────────────────────────────────────────────────────────┐       │
│  │                         REDIS (Data Store)                       │       │
│  │  - Direction data (bullish/bearish/ranged)                      │       │
│  │  - Liquidation zones (support/resistance)                       │       │
│  │  - Watchlist entries (patterns and entry zones)                 │       │
│  │  - Trade data (entry, SL, TP, position info)                    │       │
│  │  - Execution VP data (Volume Profile for SL)                    │       │
│  └─────────────────────────────────────────────────────────────────┘       │
│                                    │                                        │
│                                    ▼                                        │
│  ┌─────────────────┐     ┌─────────────────┐     ┌─────────────────┐       │
│  │  Order Manager  │◀────│ Execution (LTF) │◀────│   Web Server    │       │
│  │ Position Mgmt   │     │ Order Execution │     │   Dashboard     │       │
│  │ Trailing SL     │     │ VP-based SL     │     │   Charts        │       │
│  │ Partial Profits │     │ Risk Management │     │   API           │       │
│  └─────────────────┘     └─────────────────┘     └─────────────────┘       │
│           │                       │                                         │
│           └───────────┬───────────┘                                         │
│                       ▼                                                     │
│              ┌─────────────────┐                                            │
│              │  Exchange API   │                                            │
│              │  (CoinDCX, etc) │                                            │
│              └─────────────────┘                                            │
│                                                                              │
└─────────────────────────────────────────────────────────────────────────────┘
```

### Why Microservices?

1. **Independent Scaling**: Each service can be scaled based on its workload
2. **Fault Isolation**: If one service fails, others continue operating
3. **Easy Testing**: Services can be tested in isolation
4. **Flexible Deployment**: Run all services locally or distribute across machines
5. **Clear Boundaries**: Each service has a well-defined responsibility

### Data Flow

1. **Direction Service** analyzes HTF candles → Publishes market direction (bullish/bearish/ranged)
2. **Liquidation Service** identifies HTF swing points → Publishes liquidity zones (support/resistance)
3. **Watchlist Service** detects MTF patterns → Publishes trade setups with entry zones
4. **Execution Service** confirms LTF entry → Executes trades with VP-based stop loss
5. **Order Manager** monitors positions → Manages trailing SL, partial profits, structure-based exits

---

## Services

### Direction Service

**Purpose**: Determine the overall market direction using swing point analysis.

**How it works**:
- Fetches HTF candles (e.g., 4H for swing trading)
- Identifies swing highs and swing lows using configurable lookback
- Analyzes the sequence of swings to determine trend
- Publishes direction (bullish, bearish, or ranged) to Redis

**Key Algorithm**:
```
Bullish: Higher Highs (HH) + Higher Lows (HL)
Bearish: Lower Highs (LH) + Lower Lows (LL)
Ranged: No clear sequence
```

### Liquidation Service

**Purpose**: Identify key support/resistance levels where liquidity pools exist.

**How it works**:
- Analyzes HTF swing points for significant levels
- Detects Order Blocks (last opposing candle before impulsive move)
- Identifies Fair Value Gaps (price imbalances)
- Creates liquidity zones that serve as TP targets

**Zone Types**:
- **Swing Zones**: Based on swing high/low points
- **Order Block Zones**: Areas where large orders were placed
- **FVG Zones**: Price imbalances to be filled

### Watchlist Service

**Purpose**: Detect trade setups using multiple pattern types.

**Pattern Types** (by priority):
1. **Volume Rejection** (Priority 1): High-volume rejection at key levels
2. **FVG** (Priority 2): Fair Value Gap entries
3. **Structure Break** (Priority 3): Market structure change detection
4. **Liquidity Sweep** (Priority 4): Price sweeps liquidity then reverses
5. **Volume Profile** (Priority 5): Structure change based on HVN breakout

**Entry Types**:
- `direct_entry`: Enter immediately (FVG, Volume Rejection, Liquidity Sweep)
- `entry_on_choch`: Wait for LTF confirmation (Structure Break, Volume Profile)

### Execution Service

**Purpose**: Execute trades with precise entry and risk management.

**How it works**:
1. Reads watchlist entries from Redis
2. For `entry_on_choch` patterns: Waits for LTF structure confirmation
3. Calculates Volume Profile-based Stop Loss
4. Validates risk parameters (R:R ratio, SL distance, position limits)
5. Executes market order with calculated SL and TP

**Volume Profile-Based SL**:
- Builds Volume Profile from latest structure break to current candle
- Identifies High Volume Nodes (HVNs) - areas of concentrated volume
- Places SL beyond the nearest HVN (not arbitrary pattern edges)
- Ensures SL is at a meaningful volume-based level

### Order Manager Service

**Purpose**: Manage open positions for optimal exits.

**Features**:
- **Trailing Stop Loss**: Moves SL to lock in profits as price moves favorably
- **Partial Profit Taking**: Closes portions of position at predefined R:R levels
- **Structure-Based Exits**: Exits when market structure changes against the position
- **Max TP Payout**: Closes full position at maximum profit threshold
- **Stale Order Cancellation**: Cancels unfilled orders after timeout

---

## Trading Strategy

### The Complete Trade Lifecycle

```
1. SETUP DETECTION (Watchlist Service)
   ├── HTF direction is bearish (looking for shorts)
   ├── Price reaches resistance zone (liquidity pool)
   ├── Structure change detected with valid entry zone
   └── Entry zone created for execution

2. ENTRY CONFIRMATION (Execution Service)
   ├── Wait for LTF structure confirmation (if required)
   ├── Build Volume Profile from structure break to current
   ├── Find HVN above entry for SL placement
   └── Validate R:R meets minimum (e.g., 2.5:1)

3. ORDER EXECUTION
   ├── Place market order at current price
   ├── Set SL at HVN boundary + buffer
   ├── Set TP at liquidity target (HTF swing)
   └── Store trade data in Redis

4. POSITION MANAGEMENT (Order Manager)
   ├── Monitor price movement
   ├── Trail SL when profit threshold reached
   ├── Take partial profits at R:R milestones
   └── Exit on structure change or max TP payout

5. EXIT
   ├── SL hit: Position closed at loss
   ├── TP hit: Position closed at profit
   ├── Structure exit: Market changed, exit early
   └── Partial profits: Locked in gains along the way
```

### Entry Types Explained

**Direct Entry** (`direct_entry`):
- Used for high-confidence patterns (FVG, Volume Rejection)
- Enters immediately when pattern is detected
- Faster execution but requires strong pattern quality

**Confirmation Entry** (`entry_on_choch`):
- Used for structure-based patterns
- Waits for LTF confirmation before entering
- More conservative but higher win rate

---

## Pattern Detection

### BOS Chain Algorithm

The Break of Structure (BOS) chain is the foundation of structure change detection:

```
Bearish Structure Change Detection (in bearish HTF):

1. Find the HIGHEST point in the analysis window (extreme swing high)
2. Build BOS chain tracking HIGHER HIGHS (retracement into resistance)
3. For each BOS:
   - Candle must CLOSE above previous swing high (not just wick)
   - Must be a valid swing point (confirmed by lookback candles)
4. Calculate INTERNAL levels (lowest point between consecutive BOS)
5. Validate internals:
   - Must retrace at least 50% into previous BOS range
   - Later internals breaking earlier ones invalidate the earlier
6. Structure change confirmed when candle CLOSES below the last valid internal

Visual:
                    B3 (highest)
                   /
              B2  /
             /   /
        B1  /   /
       /   /   /
      /   I2  /
     /       /
    I1      /
           /
    ──────X────── Structure Change (close below I2)
```

### Volume Profile Pattern Detection

Alternative pattern detection using volume analysis:

1. Build Volume Profile from BOS structure
2. Identify High Volume Nodes (HVNs) - clusters of concentrated volume
3. Structure change confirmed when price breaks above/below the most recent HVN
4. More reliable in ranging markets where traditional detection may fail

### Fair Value Gap (FVG)

Detects price imbalances that tend to get filled:

```
Bullish FVG:
  Candle 1 High < Candle 3 Low = Gap (imbalance)
  
  │     │
  │  3  │
  └──┬──┘
     │ ← Gap (FVG zone)
  ┌──┴──┐
  │  1  │
  │     │
```

### Order Block

Identifies the last opposing candle before an impulsive move:

```
Bearish Order Block:
  Last BULLISH candle before strong bearish move
  
  ┌─────┐
  │ OB  │ ← Order Block (bullish candle)
  └──┬──┘
     │
     │ Impulsive bearish move
     │
     ▼
```

### Volume Rejection

Detects high-volume rejection patterns at key levels:

```
Bearish Volume Rejection:
  - Rejection candle: High volume (2x+ average) with significant upper wick (30%+)
  - Confirmation candle: Follow-through with strong bearish body (65%+)
  - Indicates institutional selling at resistance
```

---

## Risk Management

### Position Sizing

The system uses **risk-based position sizing** that scales with stop loss distance:

```
Formula:
  Scale Factor = min(1, MAX_RISK_PCT / SL_DISTANCE_PCT)
  Position Size = Account Equity × Scale Factor × max_position_pct

Example (1% max risk, $10,000 account):
  - SL 0.5%: Scale = 1.0, Position = $9,500 (95% of equity)
  - SL 1.0%: Scale = 1.0, Position = $9,500
  - SL 2.0%: Scale = 0.5, Position = $4,750
  - SL 5.0%: Scale = 0.2, Position = $1,900

Result: Maximum loss is always capped at ~1% of equity
```

### Volume Profile-Based Stop Loss

Instead of placing SL at arbitrary pattern edges, the system uses Volume Profile:

1. **Build VP** from latest structure break timestamp to current candle
2. **Identify HVNs** - areas where significant volume accumulated
3. **Place SL** beyond the nearest HVN in the correct direction
4. **Rationale**: HVNs represent areas of high trading activity; price is more likely to respect these levels

### Take Profit Capping

TP is capped to prevent unrealistic targets:

```
Max TP Distance = max(max_tp_multiplier × SL, max_tp_raw_pct % of entry)

Example:
  Entry: $100, SL: $99 (1% distance)
  max_tp_multiplier: 5.5, max_tp_raw_pct: 5.5%
  
  Max TP from multiplier: 5.5 × $1 = $5.50
  Max TP from raw %: 5.5% × $100 = $5.50
  Max TP distance = $5.50
  
  If liquidity target is at $110 (10% away):
  → TP capped to $105.50
```

### Trade Validation

Before executing, trades must pass these checks:

| Check | Condition | Action |
|-------|-----------|--------|
| Valid HVN | HVN found for SL | Reject if not found |
| Min R:R | R:R >= 2.5 (configurable) | Skip if below |
| Min SL | SL >= 0.2% | Skip if too tight |
| Max SL | SL <= 7% | Skip if too wide |
| Position Limit | < MAX_OPEN_POSITIONS | Skip if at limit |

---

## Configuration

### Trading Profiles

Three pre-configured profiles for different trading styles:

| Profile | HTF | MTF | LTF | Hold Time | Use Case |
|---------|-----|-----|-----|-----------|----------|
| **scalping** | 5m | 1m | 1m | Minutes | Quick scalps, high frequency |
| **intraday** | 30m | 5m | 5m | Hours | Day trading |
| **swing** | 4h | 1h | 5m | Days | Position trading (default) |

```bash
# Set profile via environment variable
export TRADING_PROFILE=swing
```

### Redis TTL Strategy

All services use **TTL = 2× cycle interval** to ensure data freshness:

| Service | Scalping | Intraday | Swing |
|---------|----------|----------|-------|
| **Direction** | 120s | 600s | 1200s |
| **Liquidation** | 120s | 600s | 1200s |
| **Watchlist** | 120s | 60s | 360s |
| **Execution VP** | Dynamic (2× watcher interval) |

### Key Configuration Files

```
configs/
├── scalping/
│   ├── service_direction.yaml
│   ├── service_liquidation.yaml
│   ├── service_watchlist.yaml
│   ├── service_execution.yaml
│   └── service_order_manager.yaml
├── intraday/
│   └── ... (same structure)
└── swing/
    └── ... (same structure)
```

### Risk Management Settings

```yaml
# configs/*/service_execution.yaml
risk_management:
  max_risk_pct: 1.0           # Max 1% risk per trade
  max_position_pct: 0.95      # Max 95% of account per position
  min_risk_reward_ratio: 2.5  # Minimum R:R required
  max_sl_distance_pct: 7.0    # Maximum SL distance
  min_sl_distance_pct: 0.2    # Minimum SL distance
  max_tp_multiplier: 5.5      # Max TP = 5.5× SL distance
  max_tp_raw_pct: 5.5         # Max TP = 5.5% (whichever is higher)
  
  # Volume Profile SL
  vp_sl_enabled: true
  vp_sl_num_levels: 500
  vp_sl_hvn_min_volume_pct: 0.015
  vp_sl_buffer_pct: 0.001
```

---

## Quick Start

### Option 1: Docker (Recommended)

```bash
# Clone repository
git clone <repo-url>
cd quant-trading

# Create environment file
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
make direction      # Direction Service
make liquidation    # Liquidation Service
make watchlist      # Watchlist Service
make execution      # Execution Service
make order-manager  # Order Manager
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

| Route | Description |
|-------|-------------|
| `/liquidation` | Market structure overview, pattern filter, zone visualization |
| `/chart?symbol=BTCUSDT` | Interactive chart with BOS levels, entry zones, Volume Profile |
| `/trades` | Trade history and performance metrics |
| `/docs` | API documentation (Swagger UI) |

### Chart Features

- **BOS Levels**: Marked with B1, B2, B3... labels
- **Internal Levels**: Marked with I1, I2... labels (valid in pink, invalid in gray)
- **Entry Zones**: Highlighted areas for potential entries
- **Volume Profile**: Histogram showing volume distribution
- **HVN Markers**: High Volume Nodes highlighted in blue
- **Execution VP**: Toggle to show VP used for SL calculation

---

## Repository Structure

```
quant-trading/
├── cmd/                             # Service entrypoints
│   ├── service_direction/           # Direction Service main
│   ├── service_liquidation/         # Liquidation Service main
│   ├── service_watchlist/           # Watchlist Service main
│   ├── service_execution/           # Execution Service main
│   └── service_order_manager/       # Order Manager main
│
├── internal/                        # Core business logic
│   ├── core/                        # Trading algorithms
│   │   ├── bos_detection.go         # BOS chain building
│   │   ├── choch_detection.go       # Structure change detection
│   │   ├── fvg_detection.go         # Fair Value Gap detection
│   │   ├── pattern_detection.go     # Pattern detection entry point
│   │   ├── swing.go                 # Swing point detection
│   │   ├── volumeprofile.go         # Volume Profile calculation
│   │   └── volume_rejection_detection.go
│   │
│   ├── services/                    # Service implementations
│   │   ├── direction/               # Direction Service
│   │   ├── liquidation/             # Liquidation Service
│   │   ├── watchlist/               # Watchlist Service
│   │   ├── execution/               # Execution Service
│   │   │   ├── service.go           # Main service logic
│   │   │   ├── symbol_processor.go  # Symbol processing
│   │   │   ├── trade_sl_tp.go       # SL/TP calculation
│   │   │   └── trade_order.go       # Order execution
│   │   └── order_manager/           # Order Manager
│   │
│   ├── exchange/                    # Exchange API integrations
│   │   ├── coindcx.go               # CoinDCX implementation
│   │   ├── groww.go                 # Groww implementation
│   │   └── kite.go                  # Zerodha Kite implementation
│   │
│   ├── models/                      # Data structures
│   ├── config/                      # Configuration loading
│   ├── repository/                  # Redis data access
│   └── interfaces/                  # Interface definitions
│
├── server/                          # Web server
│   ├── handlers/                    # API handlers
│   ├── static/                      # Frontend assets
│   │   ├── js/chart/                # Chart components
│   │   │   ├── overlays/            # Chart overlays (BOS, FVG, VP, etc.)
│   │   │   ├── manager.js           # Chart manager
│   │   │   └── state.js             # State management
│   │   └── pages/                   # HTML pages
│   └── routes/                      # API routes
│
├── configs/                         # Profile-based configuration
│   ├── scalping/                    # Scalping profile
│   ├── intraday/                    # Intraday profile
│   └── swing/                       # Swing profile (default)
│
├── docs/                            # Documentation
│   ├── algorithms/                  # Algorithm documentation
│   ├── services/                    # Service documentation
│   ├── trading/                     # Trading documentation
│   └── guides/                      # Setup guides
│
├── tests/                           # Test files
├── docker/                          # Docker configuration
├── compose.yml                      # Docker Compose
├── Makefile                         # Development commands
└── .env.example                     # Environment template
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
make lint           # Run linter

# Docker
make docker-up      # Start production services
make docker-dev     # Start development (hot-reload)
make docker-down    # Stop services
make docker-logs    # View logs

# Utilities
make analyze-symbol SYMBOL=BTCUSDT  # Full analysis for symbol
make help           # Show all commands
```

---

## Environment Variables

```bash
# Required - Exchange API
COINDCX_API_KEY=your_api_key
COINDCX_API_SECRET=your_api_secret

# Trading Profile
TRADING_PROFILE=swing   # scalping, intraday, or swing

# Position Limits
MAX_OPEN_POSITIONS=1    # Maximum concurrent positions

# Optional
REDIS_URL=localhost:6379
LOG_LEVEL=info

# Telegram Notifications (optional)
TELEGRAM_BOT_TOKEN=your_bot_token
TELEGRAM_CHAT_ID=your_chat_id
```

---

## Prerequisites

- **Go**: 1.21+
- **Docker**: For containerized deployment
- **Redis**: For service communication
- **Exchange Account**: With futures trading enabled

---

## Documentation

| Document | Description |
|----------|-------------|
| [Contributing Guide](CONTRIBUTING.md) | Development setup and guidelines |
| [Architecture](docs/guides/architecture.md) | System design and data flow |
| [Trading Profiles](docs/guides/trading-profiles.md) | Profile configurations |
| [Structure Detection](docs/algorithms/choch.md) | BOS/CHOCH detection details |
| [Volume Profile SL](docs/algorithms/volume-profile-sl.md) | VP-based stop loss |
| [Risk Management](docs/trading/risk-management.md) | Position sizing and risk |
| [API Documentation](http://localhost:3000/docs) | Swagger UI (when running) |

---

## License

**PROPRIETARY SOFTWARE** - All Rights Reserved.

This software is the exclusive property of Asif R. Unauthorized copying, distribution, modification, or use of this software is strictly prohibited. See [LICENSE](LICENSE) for details.
